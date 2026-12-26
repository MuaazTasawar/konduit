package ingest

import (
	"context"
	"errors"
	"math"
	"testing"
	"time"

	"github.com/MuaazTasawar/konduit/collector/config"
	"github.com/MuaazTasawar/konduit/collector/models"
	"github.com/MuaazTasawar/konduit/collector/store"
)

type memory struct {
	traces  []models.Trace
	logs    []models.Log
	metrics []models.Metric
	seen    int
}

func (m *memory) InsertTraces(_ context.Context, r []models.Trace) error {
	m.traces = append(m.traces, r...)
	return nil
}
func (m *memory) InsertLogs(_ context.Context, r []models.Log) error {
	m.logs = append(m.logs, r...)
	return nil
}
func (m *memory) InsertMetrics(_ context.Context, r []models.Metric) error {
	m.metrics = append(m.metrics, r...)
	return nil
}
func (m *memory) Observe(models.Metric) { m.seen++ }

func TestInvalidItemsAreSkippedAndCounted(t *testing.T) {
	mem := &memory{}
	p := New(config.Batch{Size: 10, FlushInterval: time.Hour, MaxBuffered: 10}, mem, mem)
	now := time.Now()
	rej, err := p.AddTraces([]models.Trace{
		{ServiceName: "a", OperationName: "op", StartTime: now, EndTime: now.Add(1500 * time.Microsecond)},
		{ServiceName: "a", OperationName: "op", StartTime: now, EndTime: now.Add(-time.Second)},
		{ServiceName: "a", OperationName: "op", StartTime: now.AddDate(-1, 0, 0), EndTime: now},
		{OperationName: "op", StartTime: now, EndTime: now},
	})
	if err != nil || rej.Count != 3 {
		t.Fatalf("rej=%+v err=%v", rej, err)
	}
	if rej, _ := p.AddMetrics([]models.Metric{
		{ServiceName: "a", MetricName: "m", Value: math.NaN()}, {ServiceName: "a", MetricName: "m", Value: 1},
	}); rej.Count != 1 || mem.seen != 1 {
		t.Fatalf("rej=%+v seen=%d", rej, mem.seen)
	}
	if err := p.Close(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(mem.traces) != 1 || mem.traces[0].DurationMs != 1.5 || mem.traces[0].TraceID == "" {
		t.Fatalf("stored %+v", mem.traces)
	}
}

func TestFullBufferIsReported(t *testing.T) {
	mem := &memory{}
	p := New(config.Batch{Size: 1, FlushInterval: time.Hour, MaxBuffered: 1}, mem, mem)
	_, err := p.AddLogs([]models.Log{{ServiceName: "a", Message: "1"}, {ServiceName: "a", Message: "2"}})
	if !errors.Is(err, store.ErrBufferFull) {
		t.Fatal(err)
	}
}

func TestTruncateKeepsWholeCharacters(t *testing.T) {
	if got := truncate("aé", 2); got != "a" {
		t.Fatalf("got %q", got)
	}
	if Severity("warning") != "WARN" || Severity("critical") != "FATAL" || Severity("") != "INFO" {
		t.Fatal("severity mapping")
	}
}
