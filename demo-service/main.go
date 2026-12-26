// The demo service simulates four microservices and sends their telemetry to
// the collector: traces with the OpenTelemetry SDK, logs and metrics as JSON.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math/rand/v2"
	"net/http"
	"os"
	"os/signal"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracehttp"
	"go.opentelemetry.io/otel/sdk/resource"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
)

const spikeDuration = 30 * time.Second

func main() {
	run := serve
	if len(os.Args) > 1 && os.Args[1] == "healthcheck" {
		run = healthcheck
	}
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "konduit-demo:", err)
		os.Exit(1)
	}
}

func env(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

func positive(key string, def int) (int, error) {
	v, err := strconv.Atoi(env(key, strconv.Itoa(def)))
	if err != nil || v < 1 {
		return 0, fmt.Errorf("%s must be a positive whole number", key)
	}
	return v, nil
}

func serve() error {
	rps, err := positive("REQUESTS_PER_SECOND", 4)
	if err != nil {
		return err
	}
	spikeEvery, err := positive("SPIKE_INTERVAL_SECONDS", 600)
	if err != nil {
		return err
	}
	autoSpike, err := strconv.ParseBool(env("AUTO_SPIKE", "true"))
	if err != nil {
		return errors.New("AUTO_SPIKE must be true or false")
	}
	client := &collectorClient{
		baseURL: strings.TrimRight(env("COLLECTOR_URL", "http://localhost:4317"), "/"),
		apiKey:  os.Getenv("INGEST_API_KEY"),
		http:    http.Client{Timeout: 10 * time.Second},
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	slog.Info("waiting for the collector", "url", client.baseURL)
	if err := client.waitReady(ctx); err != nil {
		return nil // interrupted while waiting
	}

	otel.SetErrorHandler(otel.ErrorHandlerFunc(func(err error) { slog.Warn("trace export failed", "error", err) }))
	tracers, err := newTracers(ctx, client)
	if err != nil {
		return err
	}
	sim := newSimulator(tracers, client)

	port := env("PORT", "8080")
	srv := &http.Server{Addr: ":" + port, Handler: routes(sim), ReadHeaderTimeout: 5 * time.Second}
	serveErr := make(chan error, 1)
	go func() { serveErr <- srv.ListenAndServe() }()
	slog.Info("simulating traffic", "services", services, "requests_per_second", rps, "port", port)

	requests := time.NewTicker(time.Second / time.Duration(rps))
	defer requests.Stop()
	flush := time.NewTicker(3 * time.Second)
	defer flush.Stop()
	var spikes <-chan time.Time
	if autoSpike {
		t := time.NewTicker(time.Duration(spikeEvery) * time.Second)
		defer t.Stop()
		spikes = t.C
	}

	for {
		select {
		case now := <-requests.C:
			sim.request(ctx, scenarios[rand.IntN(len(scenarios))], now)
		case now := <-flush.C:
			logs, metrics := sim.drain(now)
			if len(logs) == 0 {
				continue
			}
			err := errors.Join(client.send(ctx, "/api/v1/logs", logs), client.send(ctx, "/api/v1/metrics", metrics))
			if err != nil && ctx.Err() == nil {
				slog.Warn("could not send telemetry", "error", err)
			}
		case <-spikes:
			service := services[1+rand.IntN(len(services)-1)] // the gateway fails by cascade
			slog.Info("injecting error spike", "service", service, "for", spikeDuration.String())
			sim.spike(service, spikeDuration)
		case err := <-serveErr:
			return err
		case <-ctx.Done():
			downCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			errs := []error{srv.Shutdown(downCtx)}
			for _, tp := range tracers {
				errs = append(errs, tp.Shutdown(downCtx))
			}
			return errors.Join(errs...)
		}
	}
}

// newTracers creates one provider per simulated service, because the service
// name belongs to the provider's resource.
func newTracers(ctx context.Context, client *collectorClient) (map[string]*sdktrace.TracerProvider, error) {
	opts := []otlptracehttp.Option{
		otlptracehttp.WithEndpointURL(client.baseURL + "/v1/traces"),
		otlptracehttp.WithCompression(otlptracehttp.GzipCompression),
	}
	if client.apiKey != "" {
		opts = append(opts, otlptracehttp.WithHeaders(map[string]string{"Authorization": "Bearer " + client.apiKey}))
	}
	out := map[string]*sdktrace.TracerProvider{}
	for _, service := range services {
		exporter, err := otlptracehttp.New(ctx, opts...)
		if err != nil {
			return nil, err
		}
		out[service] = sdktrace.NewTracerProvider(
			sdktrace.WithBatcher(exporter, sdktrace.WithBatchTimeout(time.Second)),
			sdktrace.WithResource(resource.NewSchemaless(
				attribute.String("service.name", service),
				attribute.String("deployment.environment.name", "demo"),
			)),
		)
	}
	return out, nil
}

func routes(sim *simulator) http.Handler {
	reply := func(w http.ResponseWriter, status int, body any) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(body)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, _ *http.Request) {
		reply(w, http.StatusOK, map[string]any{"status": "ok", "service": "konduit-demo", "services": services})
	})
	mux.HandleFunc("POST /spike/{service}", func(w http.ResponseWriter, r *http.Request) {
		service := r.PathValue("service")
		if !slices.Contains(services, service) {
			reply(w, http.StatusNotFound, map[string]any{"error": "unknown service", "services": services})
			return
		}
		slog.Info("manual error spike", "service", service)
		sim.spike(service, spikeDuration)
		reply(w, http.StatusAccepted, map[string]any{"message": fmt.Sprintf("%s will fail for %s", service, spikeDuration)})
	})
	return mux
}

// healthcheck lets the shell-less container image probe itself.
func healthcheck() error {
	client := http.Client{Timeout: 3 * time.Second}
	resp, err := client.Get("http://127.0.0.1:" + env("PORT", "8080") + "/health")
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return errors.New(resp.Status)
	}
	return nil
}
