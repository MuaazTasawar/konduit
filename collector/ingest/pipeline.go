// Package ingest validates telemetry and hands it to storage and detection.
package ingest

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/MuaazTasawar/konduit/collector/analysis"
	"github.com/MuaazTasawar/konduit/collector/config"
	"github.com/MuaazTasawar/konduit/collector/models"
	"github.com/MuaazTasawar/konduit/collector/store"
)

const (
	maxAge         = 30 * 24 * time.Hour // matches the table TTL
	maxFuture      = time.Hour
	maxName        = 255
	maxMessage     = 32 << 10
	maxAttributes  = 128
	maxAttrValue   = 4 << 10
	deriveInterval = 15 * time.Second
)

type Writer interface {
	InsertTraces(context.Context, []models.Trace) error
	InsertLogs(context.Context, []models.Log) error
	InsertMetrics(context.Context, []models.Metric) error
}

// Observer receives every accepted metric.
type Observer interface{ Observe(models.Metric) }

type Pipeline struct {
	traces   *store.Batcher[models.Trace]
	logs     *store.Batcher[models.Log]
	metrics  *store.Batcher[models.Metric]
	rates    *analysis.ErrorRates
	observer Observer
}

func New(cfg config.Batch, w Writer, observer Observer) *Pipeline {
	return &Pipeline{
		traces:   store.NewBatcher("traces", cfg, w.InsertTraces),
		logs:     store.NewBatcher("logs", cfg, w.InsertLogs),
		metrics:  store.NewBatcher("metrics", cfg, w.InsertMetrics),
		rates:    analysis.NewErrorRates(),
		observer: observer,
	}
}

// Run derives error rates from spans until ctx ends.
func (p *Pipeline) Run(ctx context.Context) {
	p.rates.Run(ctx, deriveInterval, func(m models.Metric) {
		if p.metrics.Add(m) == nil {
			p.observer.Observe(m)
		}
	})
}

// Close writes everything still buffered.
func (p *Pipeline) Close(ctx context.Context) error {
	return errors.Join(p.traces.Close(ctx), p.logs.Close(ctx), p.metrics.Close(ctx))
}

func (p *Pipeline) Stats() []store.BatcherStats {
	return []store.BatcherStats{p.traces.Stats(), p.logs.Stats(), p.metrics.Stats()}
}

// Rejected describes invalid items that were skipped. The rest were accepted.
type Rejected struct {
	Count  int
	Reason string // why the first one was invalid
}

func filter[T any](items []T, normalise func(*T) error) ([]T, Rejected) {
	valid := make([]T, 0, len(items))
	var rej Rejected
	for _, item := range items {
		if err := normalise(&item); err != nil {
			if rej.Count == 0 {
				rej.Reason = err.Error()
			}
			rej.Count++
			continue
		}
		valid = append(valid, item)
	}
	return valid, rej
}

// AddTraces queues spans. An error means nothing was queued and the caller may retry.
func (p *Pipeline) AddTraces(spans []models.Trace) (Rejected, error) {
	now := time.Now()
	valid, rej := filter(spans, func(t *models.Trace) error { return normaliseTrace(t, now) })
	if err := p.traces.Add(valid...); err != nil {
		return rej, err
	}
	for _, t := range valid {
		p.rates.ObserveSpan(t.ServiceName, t.StatusCode == models.StatusError)
	}
	return rej, nil
}

func (p *Pipeline) AddLogs(logs []models.Log) (Rejected, error) {
	now := time.Now()
	valid, rej := filter(logs, func(l *models.Log) error { return normaliseLog(l, now) })
	return rej, p.logs.Add(valid...)
}

func (p *Pipeline) AddMetrics(metrics []models.Metric) (Rejected, error) {
	now := time.Now()
	valid, rej := filter(metrics, func(m *models.Metric) error { return normaliseMetric(m, now) })
	if err := p.metrics.Add(valid...); err != nil {
		return rej, err
	}
	for _, m := range valid {
		if m.MetricName == analysis.ErrorRateMetric {
			p.rates.Reported(m.ServiceName)
		}
		p.observer.Observe(m)
	}
	return rej, nil
}

func normaliseTrace(t *models.Trace, now time.Time) error {
	if err := required("service_name", t.ServiceName); err != nil {
		return err
	}
	if err := required("operation_name", t.OperationName); err != nil {
		return err
	}
	if err := timestamp("start_time", &t.StartTime, now); err != nil {
		return err
	}
	if err := timestamp("end_time", &t.EndTime, now); err != nil {
		return err
	}
	if t.EndTime.Before(t.StartTime) {
		return errors.New("end_time is before start_time")
	}
	if t.StatusCode > models.StatusError {
		return errors.New("status_code must be 0 (unset), 1 (ok) or 2 (error)")
	}
	if t.TraceID == "" {
		t.TraceID = uuid.NewString()
	}
	if t.SpanID == "" {
		t.SpanID = uuid.NewString()
	}
	t.DurationMs = float64(t.EndTime.Sub(t.StartTime)) / float64(time.Millisecond)
	for _, s := range []*string{&t.TraceID, &t.SpanID, &t.ParentSpanID, &t.ServiceName, &t.OperationName} {
		*s = truncate(*s, maxName)
	}
	t.StatusMessage = truncate(t.StatusMessage, maxAttrValue)
	t.Attributes = attributes(t.Attributes)
	return nil
}

func normaliseLog(l *models.Log, now time.Time) error {
	if err := required("service_name", l.ServiceName); err != nil {
		return err
	}
	if err := required("message", l.Message); err != nil {
		return err
	}
	if l.Timestamp.IsZero() {
		l.Timestamp = now
	}
	if err := timestamp("timestamp", &l.Timestamp, now); err != nil {
		return err
	}
	l.LogID = uuid.NewString()
	for _, s := range []*string{&l.TraceID, &l.SpanID, &l.ServiceName} {
		*s = truncate(*s, maxName)
	}
	l.Severity = Severity(l.Severity)
	l.Message = truncate(l.Message, maxMessage)
	l.Attributes = attributes(l.Attributes)
	return nil
}

func normaliseMetric(m *models.Metric, now time.Time) error {
	if err := required("service_name", m.ServiceName); err != nil {
		return err
	}
	if err := required("metric_name", m.MetricName); err != nil {
		return err
	}
	if math.IsNaN(m.Value) || math.IsInf(m.Value, 0) {
		return errors.New("value must be a finite number")
	}
	if m.Timestamp.IsZero() {
		m.Timestamp = now
	}
	if err := timestamp("timestamp", &m.Timestamp, now); err != nil {
		return err
	}
	m.MetricID = uuid.NewString()
	m.ServiceName = truncate(m.ServiceName, maxName)
	m.MetricName = truncate(m.MetricName, maxName)
	m.Labels = attributes(m.Labels)
	return nil
}

// Severity maps the many spellings of log levels to the six OpenTelemetry names.
func Severity(s string) string {
	switch u := strings.ToUpper(strings.TrimSpace(s)); u {
	case "TRACE", "DEBUG", "INFO", "WARN", "ERROR", "FATAL":
		return u
	case "WARNING":
		return "WARN"
	case "ERR":
		return "ERROR"
	case "CRITICAL", "PANIC", "EMERGENCY", "ALERT":
		return "FATAL"
	default:
		return "INFO"
	}
}

func required(field, value string) error {
	if strings.TrimSpace(value) == "" {
		return fmt.Errorf("%s is required", field)
	}
	return nil
}

// timestamp rejects times that ClickHouse would expire at once or that would
// scatter one insert over many partitions.
func timestamp(field string, t *time.Time, now time.Time) error {
	if t.IsZero() {
		return fmt.Errorf("%s is required", field)
	}
	if t.Before(now.Add(-maxAge)) || t.After(now.Add(maxFuture)) {
		return fmt.Errorf("%s must be within the last 30 days and not in the future", field)
	}
	*t = t.UTC()
	return nil
}

func attributes(in map[string]string) map[string]string {
	out := make(map[string]string, min(len(in), maxAttributes))
	for k, v := range in {
		if len(out) == maxAttributes {
			break
		}
		out[truncate(k, maxName)] = truncate(v, maxAttrValue)
	}
	return out
}

// truncate shortens s to at most n bytes without splitting a character.
func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n]
}
