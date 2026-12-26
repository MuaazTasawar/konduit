package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"

	"github.com/joho/godotenv"

	"github.com/MuaazTasawar/konduit/collector/ai"
	"github.com/MuaazTasawar/konduit/collector/analysis"
	"github.com/MuaazTasawar/konduit/collector/api"
	"github.com/MuaazTasawar/konduit/collector/config"
	"github.com/MuaazTasawar/konduit/collector/ingest"
	"github.com/MuaazTasawar/konduit/collector/store"
)

func main() {
	_ = godotenv.Load() // optional; real environment variables win
	run := serve
	if len(os.Args) > 1 && os.Args[1] == "healthcheck" {
		run = healthcheck
	}
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "konduit-collector:", err)
		os.Exit(1)
	}
}

func serve() error {
	cfg, err := config.Load()
	if err != nil {
		return fmt.Errorf("invalid configuration:\n%w", err)
	}
	if cfg.Production() {
		slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stdout, nil)))
	} else if cfg.IngestAPIKey == "" || cfg.ReadAPIKey == "" {
		slog.Warn("running without API keys: anyone who can reach this port can read or write telemetry")
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	openCtx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	db, err := store.Open(openCtx, cfg.ClickHouse)
	if err != nil {
		return err
	}
	defer db.Close()
	if err := db.Migrate(openCtx); err != nil {
		return err
	}

	if cfg.Gemini.APIKey == "" {
		slog.Warn("GEMINI_API_KEY is not set: anomalies get a rule-based summary instead of AI analysis")
	}
	engine := analysis.NewEngine(cfg.Anomaly, db, ai.NewClient(cfg.Gemini))
	pipeline := ingest.New(cfg.Batch, db, engine)
	handler, err := api.NewRouter(cfg, db, pipeline, engine.Dropped)
	if err != nil {
		return err
	}

	bgCtx, stopBackground := context.WithCancel(context.Background())
	defer stopBackground()
	var background sync.WaitGroup
	background.Go(func() { engine.Run(bgCtx) })
	background.Go(func() { pipeline.Run(bgCtx) })

	srv := &http.Server{
		Addr: ":" + cfg.Port, Handler: handler,
		ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 30 * time.Second,
		WriteTimeout: 30 * time.Second, IdleTimeout: 2 * time.Minute,
	}
	serveErr := make(chan error, 1)
	go func() { serveErr <- srv.ListenAndServe() }()
	slog.Info("collector listening", "port", cfg.Port, "env", cfg.Env)

	select {
	case err = <-serveErr:
	case <-ctx.Done():
	}
	stop() // a second Ctrl+C kills the process

	// Stop taking requests first, then write what is buffered.
	slog.Info("shutting down")
	downCtx, cancelDown := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancelDown()
	err = errors.Join(err, srv.Shutdown(downCtx))
	stopBackground()
	background.Wait()
	return errors.Join(err, pipeline.Close(downCtx))
}

// healthcheck lets the container image, which has no shell or curl, probe itself.
func healthcheck() error {
	port := os.Getenv("PORT")
	if port == "" {
		port = "4317"
	}
	client := http.Client{Timeout: 3 * time.Second}
	resp, err := client.Get("http://127.0.0.1:" + port + "/ready")
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("not ready: %s", resp.Status)
	}
	return nil
}
