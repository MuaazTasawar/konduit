package config

import (
	"strings"
	"testing"
)

func TestDefaultsAreValid(t *testing.T) {
	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Port != "4317" || cfg.Gemini.Model == "" || cfg.Batch.Size != 1000 {
		t.Fatalf("unexpected defaults: %+v", cfg)
	}
}

func TestReportsEveryProblem(t *testing.T) {
	t.Setenv("BATCH_SIZE", "lots")
	t.Setenv("ANOMALY_ZSCORE_THRESHOLD", "NaN")
	t.Setenv("CLICKHOUSE_DB", "x; DROP DATABASE y")
	_, err := Load()
	if err == nil {
		t.Fatal("expected an error")
	}
	for _, want := range []string{"BATCH_SIZE", "ANOMALY_ZSCORE_THRESHOLD", "CLICKHOUSE_DB"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error does not mention %s: %v", want, err)
		}
	}
}

func TestProductionRequiresDistinctKeys(t *testing.T) {
	t.Setenv("APP_ENV", "production")
	t.Setenv("CLICKHOUSE_PASSWORD", "secret")
	if _, err := Load(); err == nil {
		t.Fatal("production without keys must fail")
	}
	t.Setenv("INGEST_API_KEY", "same-key-same-key-1")
	t.Setenv("READ_API_KEY", "same-key-same-key-1")
	if _, err := Load(); err == nil {
		t.Fatal("identical keys must fail")
	}
	t.Setenv("READ_API_KEY", "different-key-different-1")
	if _, err := Load(); err != nil {
		t.Fatal(err)
	}
}
