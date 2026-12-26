package api

import (
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/MuaazTasawar/konduit/collector/config"
	"github.com/MuaazTasawar/konduit/collector/ingest"
	"github.com/MuaazTasawar/konduit/collector/models"
	"github.com/MuaazTasawar/konduit/collector/store"
)

type fake struct {
	Reader // unimplemented queries panic, which the tests would notice
	traces []models.Trace
	addErr error
	filter models.TraceFilter
	qErr   error
}

func (f *fake) Ping(context.Context) error { return f.qErr }
func (f *fake) ListTraces(_ context.Context, tf models.TraceFilter) ([]models.TraceSummary, error) {
	f.filter = tf
	return []models.TraceSummary{}, f.qErr
}
func (f *fake) AddTraces(t []models.Trace) (ingest.Rejected, error) {
	f.traces = append(f.traces, t...)
	return ingest.Rejected{}, f.addErr
}
func (f *fake) AddLogs(l []models.Log) (ingest.Rejected, error) {
	return ingest.Rejected{Count: len(l), Reason: "message is required"}, nil
}
func (f *fake) AddMetrics([]models.Metric) (ingest.Rejected, error) { return ingest.Rejected{}, nil }
func (f *fake) Stats() []store.BatcherStats {
	return []store.BatcherStats{{Name: "traces", Written: 3}}
}

func setup(t *testing.T) (*fake, func(method, path, body string, headers ...string) *httptest.ResponseRecorder) {
	f := &fake{}
	h, err := NewRouter(config.Config{IngestAPIKey: "in", ReadAPIKey: "out", MaxBodyBytes: 1024,
		CORSOrigins: []string{"http://ok"}}, f, f, func() uint64 { return 0 })
	if err != nil {
		t.Fatal(err)
	}
	return f, func(method, path, body string, headers ...string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		for i := 0; i < len(headers); i += 2 {
			req.Header.Set(headers[i], headers[i+1])
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		return w
	}
}

func TestKeysAreScoped(t *testing.T) {
	_, do := setup(t)
	for _, tc := range []struct {
		method, path, key string
		want              int
	}{
		{"GET", "/health", "", 200}, {"GET", "/ready", "", 200},
		{"GET", "/api/v1/traces", "", 401}, {"GET", "/api/v1/traces", "in", 401}, {"GET", "/api/v1/traces", "out", 200},
		{"POST", "/api/v1/traces", "", 401}, {"POST", "/api/v1/traces", "out", 401}, {"POST", "/api/v1/traces", "in", 202},
		{"POST", "/v1/traces", "", 401}, {"GET", "/metrics", "in", 401}, {"GET", "/metrics", "out", 200},
	} {
		if w := do(tc.method, tc.path, "{}", "Authorization", "Bearer "+tc.key); w.Code != tc.want {
			t.Errorf("%s %s with key %q: %d, want %d", tc.method, tc.path, tc.key, w.Code, tc.want)
		}
	}
	if w := do("GET", "/api/v1/traces", "", "X-API-Key", "out"); w.Code != 200 {
		t.Errorf("X-API-Key: %d", w.Code)
	}
}

func TestIngestBodies(t *testing.T) {
	f, do := setup(t)
	auth := []string{"X-API-Key", "in", "Content-Type", "application/json"}
	if w := do("POST", "/api/v1/traces", ` [{"service_name":"a"},{"service_name":"b"}]`, auth...); w.Code != 202 || len(f.traces) != 2 {
		t.Errorf("array: %d %+v", w.Code, f.traces)
	}
	if w := do("POST", "/api/v1/traces", `{bad`, auth...); w.Code != 400 {
		t.Errorf("bad JSON: %d", w.Code)
	}
	if w := do("POST", "/api/v1/logs", `{}`, auth...); w.Code != 400 || !strings.Contains(w.Body.String(), "message is required") {
		t.Errorf("all rejected: %d %s", w.Code, w.Body)
	}
	if w := do("POST", "/api/v1/traces", strings.Repeat(" ", 2000), auth...); w.Code != 413 {
		t.Errorf("large body: %d", w.Code)
	}
	var bomb bytes.Buffer
	zw := gzip.NewWriter(&bomb)
	_, _ = zw.Write(bytes.Repeat([]byte(" "), 100_000))
	_ = zw.Close()
	if w := do("POST", "/v1/traces", bomb.String(), append(auth, "Content-Encoding", "gzip")...); w.Code != 413 {
		t.Errorf("zip bomb of %d bytes: %d", bomb.Len(), w.Code)
	}
	if w := do("POST", "/v1/traces", `{"resourceSpans":[]}`, auth...); w.Code != 200 || w.Body.String() != "{}" {
		t.Errorf("OTLP JSON: %d %s", w.Code, w.Body)
	}
	if w := do("POST", "/v1/logs", "", "X-API-Key", "in", "Content-Type", "text/plain"); w.Code != 415 {
		t.Errorf("content type: %d", w.Code)
	}
	f.addErr = store.ErrBufferFull
	if w := do("POST", "/api/v1/traces", `{}`, auth...); w.Code != 503 || w.Header().Get("Retry-After") == "" {
		t.Errorf("full buffer: %d", w.Code)
	}
}

func TestQueryParameters(t *testing.T) {
	f, do := setup(t)
	key := []string{"X-API-Key", "out"}
	if w := do("GET", "/api/v1/traces?window=30&status=error&min_duration_ms=5&q=pay&service=a&limit=7", "", key...); w.Code != 200 {
		t.Fatal(w.Code, w.Body)
	}
	if g := f.filter; !g.ErrorsOnly || g.MinDurationMs != 5 || g.Search != "pay" || g.Service != "a" || g.Limit != 7 || g.Until.Sub(g.Since) != 30*time.Minute {
		t.Errorf("filter %+v", g)
	}
	for _, q := range []string{"limit=0", "limit=x", "since=yesterday", "window=NaN", "status=odd", "since=2026-01-02T00:00:00Z&until=2026-01-01T00:00:00Z"} {
		if w := do("GET", "/api/v1/traces?"+q, "", key...); w.Code != 400 {
			t.Errorf("%s: %d", q, w.Code)
		}
	}
	if w := do("GET", "/api/v1/metrics", "", key...); w.Code != 400 {
		t.Errorf("metrics without service: %d", w.Code)
	}
	f.qErr = errors.New("clickhouse at 10.0.0.1 said no")
	if w := do("GET", "/api/v1/traces", "", key...); w.Code != 500 || strings.Contains(w.Body.String(), "10.0.0.1") {
		t.Errorf("leaked error: %d %s", w.Code, w.Body)
	}
	if w := do("GET", "/ready", ""); w.Code != 503 {
		t.Errorf("ready while down: %d", w.Code)
	}
}

func TestCORS(t *testing.T) {
	_, do := setup(t)
	if w := do(http.MethodOptions, "/v1/traces", "", "Origin", "http://ok"); w.Code != 204 || w.Header().Get("Access-Control-Allow-Origin") != "http://ok" {
		t.Errorf("allowed origin: %d %v", w.Code, w.Header())
	}
	if w := do("GET", "/health", "", "Origin", "http://evil"); w.Header().Get("Access-Control-Allow-Origin") != "" {
		t.Error("unlisted origin allowed")
	}
}
