// Package config loads and validates the collector's settings from the
// environment. Everything is read once at startup so that a bad value stops
// the process immediately instead of failing on the first request.
package config

import (
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"
)

type Config struct {
	Env  string
	Port string

	// IngestAPIKey guards writes, ReadAPIKey guards queries. They are separate
	// so a key baked into an instrumented service cannot read telemetry back.
	IngestAPIKey string
	ReadAPIKey   string
	CORSOrigins  []string
	MaxBodyBytes int64

	ClickHouse ClickHouse
	Batch      Batch
	Anomaly    Anomaly
	Gemini     Gemini
}

type ClickHouse struct {
	Host     string
	Port     string
	Database string
	User     string
	Password string
	Secure   bool
}

type Batch struct {
	Size          int
	FlushInterval time.Duration
	MaxBuffered   int
}

type Anomaly struct {
	ZScoreThreshold float64
	MinSamples      int
	WindowSize      int
	MinDelta        float64
	Cooldown        time.Duration
}

type Gemini struct {
	APIKey  string
	Model   string
	Timeout time.Duration
}

// Load reads the environment and returns every problem found, not just the first.
func Load() (Config, error) {
	p := &parser{}
	cfg := Config{
		Env:          p.str("APP_ENV", "development"),
		Port:         p.str("PORT", "4317"),
		IngestAPIKey: p.str("INGEST_API_KEY", ""),
		ReadAPIKey:   p.str("READ_API_KEY", ""),
		CORSOrigins:  p.list("CORS_ORIGINS", "http://localhost:3000"),
		MaxBodyBytes: int64(p.integer("MAX_BODY_BYTES", 8<<20, 1024)),
		ClickHouse: ClickHouse{
			Host:     p.str("CLICKHOUSE_HOST", "localhost"),
			Port:     p.str("CLICKHOUSE_PORT", "8123"),
			Database: p.str("CLICKHOUSE_DB", "konduit"),
			User:     p.str("CLICKHOUSE_USER", "konduit_user"),
			Password: p.str("CLICKHOUSE_PASSWORD", ""),
			Secure:   p.boolean("CLICKHOUSE_SECURE", false),
		},
		Batch: Batch{
			Size:          p.integer("BATCH_SIZE", 1000, 1),
			FlushInterval: time.Duration(p.integer("BATCH_FLUSH_MS", 1000, 10)) * time.Millisecond,
			MaxBuffered:   p.integer("BATCH_MAX_BUFFERED", 50000, 1),
		},
		Anomaly: Anomaly{
			ZScoreThreshold: p.float("ANOMALY_ZSCORE_THRESHOLD", 2.5),
			MinSamples:      p.integer("ANOMALY_MIN_SAMPLES", 10, 2),
			WindowSize:      p.integer("ANOMALY_WINDOW_SIZE", 120, 3),
			MinDelta:        p.float("ANOMALY_MIN_DELTA", 0.05),
			Cooldown:        time.Duration(p.integer("ANOMALY_COOLDOWN_SECONDS", 60, 0)) * time.Second,
		},
		Gemini: Gemini{
			APIKey:  p.str("GEMINI_API_KEY", ""),
			Model:   p.str("GEMINI_MODEL", "gemini-3.8-flash"),
			Timeout: time.Duration(p.integer("GEMINI_TIMEOUT_SECONDS", 30, 1)) * time.Second,
		},
	}

	if !validIdentifier(cfg.ClickHouse.Database) {
		p.fail("CLICKHOUSE_DB must contain only letters, digits and underscores")
	}
	if cfg.Batch.MaxBuffered < cfg.Batch.Size {
		p.fail("BATCH_MAX_BUFFERED must be at least BATCH_SIZE")
	}
	if cfg.Anomaly.WindowSize < cfg.Anomaly.MinSamples {
		p.fail("ANOMALY_WINDOW_SIZE must be at least ANOMALY_MIN_SAMPLES")
	}
	if cfg.Production() {
		if len(cfg.IngestAPIKey) < 16 || len(cfg.ReadAPIKey) < 16 {
			p.fail("INGEST_API_KEY and READ_API_KEY must each be at least 16 characters when APP_ENV=production")
		} else if cfg.IngestAPIKey == cfg.ReadAPIKey {
			p.fail("INGEST_API_KEY and READ_API_KEY must be different")
		}
		if cfg.ClickHouse.Password == "" {
			p.fail("CLICKHOUSE_PASSWORD is required when APP_ENV=production")
		}
	}
	return cfg, errors.Join(p.errs...)
}

func (c Config) Production() bool { return c.Env == "production" }

type parser struct{ errs []error }

func (p *parser) fail(format string, args ...any) {
	p.errs = append(p.errs, fmt.Errorf(format, args...))
}

func (p *parser) str(key, def string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return def
}

func (p *parser) list(key, def string) []string {
	var out []string
	for _, v := range strings.Split(p.str(key, def), ",") {
		if v = strings.TrimSpace(v); v != "" {
			out = append(out, v)
		}
	}
	return out
}

func (p *parser) integer(key string, def, min int) int {
	raw := p.str(key, "")
	if raw == "" {
		return def
	}
	v, err := strconv.Atoi(raw)
	if err != nil || v < min {
		p.fail("%s must be a whole number of at least %d, got %q", key, min, raw)
		return def
	}
	return v
}

func (p *parser) float(key string, def float64) float64 {
	raw := p.str(key, "")
	if raw == "" {
		return def
	}
	v, err := strconv.ParseFloat(raw, 64)
	// The negated comparison also rejects NaN.
	if err != nil || !(v > 0 && v < 1e9) {
		p.fail("%s must be a positive number, got %q", key, raw)
		return def
	}
	return v
}

func (p *parser) boolean(key string, def bool) bool {
	raw := p.str(key, "")
	if raw == "" {
		return def
	}
	v, err := strconv.ParseBool(raw)
	if err != nil {
		p.fail("%s must be true or false, got %q", key, raw)
		return def
	}
	return v
}

func validIdentifier(s string) bool {
	for i, r := range s {
		letter := r == '_' || (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z')
		if !letter && (i == 0 || r < '0' || r > '9') {
			return false
		}
	}
	return s != ""
}
