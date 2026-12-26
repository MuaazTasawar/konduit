package store

import (
	"context"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/MuaazTasawar/konduit/collector/config"
	"github.com/MuaazTasawar/konduit/collector/models"
)

func TestMigrationsAreOrderedAndNonEmpty(t *testing.T) {
	ms, err := loadMigrations()
	if err != nil {
		t.Fatal(err)
	}
	for i, m := range ms {
		if int(m.version) != i+1 || len(m.statements) == 0 {
			t.Errorf("migration %d: version=%d statements=%d", i+1, m.version, len(m.statements))
		}
	}
}

func TestFillGaps(t *testing.T) {
	start := time.Unix(1000, 0).UTC()
	got := fillGaps([]models.ThroughputPoint{{Timestamp: start.Add(20 * time.Second), Spans: 4}}, start, start.Add(30*time.Second), 10)
	if len(got) != 4 || got[2].Spans != 4 || got[0].Spans != 0 {
		t.Fatalf("got %+v", got)
	}
}

// openTest connects to a real ClickHouse. Set CLICKHOUSE_TEST_HOST to run
// these tests; each one gets its own database.
func openTest(t *testing.T) (*Store, context.Context) {
	host := os.Getenv("CLICKHOUSE_TEST_HOST")
	if host == "" {
		t.Skip("CLICKHOUSE_TEST_HOST is not set")
	}
	get := func(key, def string) string {
		if v := os.Getenv(key); v != "" {
			return v
		}
		return def
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	t.Cleanup(cancel)
	name := fmt.Sprintf("konduit_test_%d", time.Now().UnixNano())
	s, err := Open(ctx, config.ClickHouse{
		Host: host, Port: get("CLICKHOUSE_TEST_PORT", "8123"), Database: name,
		User: get("CLICKHOUSE_TEST_USER", "konduit_user"), Password: get("CLICKHOUSE_TEST_PASSWORD", "konduit_pass"),
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = s.conn.Exec(context.Background(), "DROP DATABASE IF EXISTS "+name)
		_ = s.Close()
	})
	// Twice: the second run must be a no-op.
	for range 2 {
		if err := s.Migrate(ctx); err != nil {
			t.Fatal(err)
		}
	}
	return s, ctx
}

func TestTracesRoundTrip(t *testing.T) {
	s, ctx := openTest(t)
	now := time.Now().UTC().Truncate(time.Millisecond)
	span := func(trace, id, parent, service, op string, offset, ms int, status uint8) models.Trace {
		start := now.Add(time.Duration(offset) * time.Millisecond)
		return models.Trace{TraceID: trace, SpanID: id, ParentSpanID: parent, ServiceName: service, OperationName: op,
			StartTime: start, EndTime: start.Add(time.Duration(ms) * time.Millisecond), DurationMs: float64(ms),
			StatusCode: status, StatusMessage: "it's broken", Attributes: map[string]string{"k": "v"}}
	}
	if err := s.InsertTraces(ctx, []models.Trace{
		span("t1", "b", "a", "db", "SELECT", 5, 20, 2),
		span("t1", "a", "", "gateway", "GET /pay", 0, 50, 0),
		span("t2", "c", "", "gateway", "GET /ok", -1000, 10, 0),
	}); err != nil {
		t.Fatal(err)
	}

	window := models.TraceFilter{Since: now.Add(-time.Hour), Until: now.Add(time.Hour), Limit: 10}
	list := func(change func(*models.TraceFilter)) []models.TraceSummary {
		t.Helper()
		f := window
		change(&f)
		got, err := s.ListTraces(ctx, f)
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	all := list(func(*models.TraceFilter) {})
	if len(all) != 2 {
		t.Fatalf("got %d traces", len(all))
	}
	first := all[0]
	if first.TraceID != "t1" || first.OperationName != "GET /pay" || first.SpanCount != 2 || first.ErrorCount != 1 ||
		first.DurationMs != 50 || first.StatusCode != 2 || len(first.Services) != 2 {
		t.Errorf("bad summary: %+v", first)
	}
	for name, change := range map[string]func(*models.TraceFilter){
		"service":   func(f *models.TraceFilter) { f.Service = "db" },
		"errors":    func(f *models.TraceFilter) { f.ErrorsOnly = true },
		"duration":  func(f *models.TraceFilter) { f.MinDurationMs = 30 },
		"operation": func(f *models.TraceFilter) { f.Search = "/PAY" },
		"trace id":  func(f *models.TraceFilter) { f.Search = "t1" },
		"since":     func(f *models.TraceFilter) { f.Since = now },
	} {
		if got := list(change); len(got) != 1 || got[0].TraceID != "t1" {
			t.Errorf("filter %s returned %+v", name, got)
		}
	}
	if got := list(func(f *models.TraceFilter) { f.Service = "x') OR 1=1 --" }); len(got) != 0 {
		t.Errorf("injection attempt matched %d traces", len(got))
	}

	spans, err := s.GetTrace(ctx, "t1")
	if err != nil || len(spans) != 2 || spans[0].SpanID != "a" || spans[1].Attributes["k"] != "v" {
		t.Errorf("GetTrace: %v %+v", err, spans)
	}

	o, err := s.Overview(ctx, now.Add(-time.Hour), now.Add(time.Minute))
	if err != nil || o.TraceCount != 2 || o.SpanCount != 3 || o.ErrorCount != 1 || len(o.Services) != 2 {
		t.Errorf("Overview: %v %+v", err, o)
	}
	var spansSeen uint64
	for _, p := range o.Throughput {
		spansSeen += p.Spans
	}
	if spansSeen != 3 {
		t.Errorf("throughput covers %d of 3 spans", spansSeen)
	}
}

func TestLogsMetricsAndFailures(t *testing.T) {
	s, ctx := openTest(t)
	now := time.Now().UTC().Truncate(time.Millisecond)
	if err := s.InsertLogs(ctx, []models.Log{
		{LogID: "1", TraceID: "t1", ServiceName: "a", Severity: "ERROR", Message: "Pool exhausted", Timestamp: now},
		{LogID: "2", ServiceName: "a", Severity: "INFO", Message: "fine", Timestamp: now},
	}); err != nil {
		t.Fatal(err)
	}
	for name, f := range map[string]models.LogFilter{
		"severity": {Severity: "ERROR", Limit: 10}, "search": {Search: "pool", Limit: 10}, "trace": {TraceID: "t1", Limit: 10},
	} {
		if got, err := s.ListLogs(ctx, f); err != nil || len(got) != 1 || got[0].LogID != "1" {
			t.Errorf("%s: %v %+v", name, err, got)
		}
	}
	fails, err := s.TopFailures(ctx, "a", now.Add(-time.Minute))
	if err != nil || len(fails) != 1 || fails[0].Message != "Pool exhausted" || fails[0].Count != 1 {
		t.Errorf("TopFailures: %v %+v", err, fails)
	}

	if err := s.InsertMetrics(ctx, []models.Metric{{MetricID: "m", ServiceName: "a", MetricName: "error_rate", Value: 0.5, Timestamp: now}}); err != nil {
		t.Fatal(err)
	}
	ms, err := s.ListMetrics(ctx, models.MetricFilter{Service: "a", Name: "error_rate", Since: now, Limit: 5})
	if err != nil || len(ms) != 1 || !ms[0].Timestamp.Equal(now) {
		t.Errorf("ListMetrics: %v %+v", err, ms)
	}
	if cat, err := s.MetricCatalog(ctx, now.Add(-time.Hour)); err != nil || len(cat) != 1 {
		t.Errorf("MetricCatalog: %v %+v", err, cat)
	}
}

func TestSaveAnomalyReplacesEarlierVersion(t *testing.T) {
	s, ctx := openTest(t)
	now := time.Now().UTC().Truncate(time.Millisecond)
	a := models.Anomaly{AnomalyID: "x", ServiceName: "a", MetricName: "error_rate", DetectedAt: now, HypothesisStatus: models.HypothesisPending}
	if err := s.SaveAnomaly(ctx, a); err != nil {
		t.Fatal(err)
	}
	if open, err := s.UnfinishedAnomalies(ctx); err != nil || len(open) != 1 || open[0].ResolvedAt != nil {
		t.Fatalf("UnfinishedAnomalies: %v %+v", err, open)
	}
	a.ResolvedAt, a.HypothesisStatus, a.Hypothesis = &now, models.HypothesisReady, "because"
	if err := s.SaveAnomaly(ctx, a); err != nil {
		t.Fatal(err)
	}
	got, err := s.ListAnomalies(ctx, models.AnomalyFilter{Limit: 10})
	if err != nil || len(got) != 1 || got[0].Hypothesis != "because" || got[0].ResolvedAt == nil {
		t.Fatalf("ListAnomalies: %v %+v", err, got)
	}
	if open, _ := s.UnfinishedAnomalies(ctx); len(open) != 0 {
		t.Fatalf("still unfinished: %+v", open)
	}
}
