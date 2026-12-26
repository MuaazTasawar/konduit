package store

import (
	"context"
	"time"

	"github.com/MuaazTasawar/konduit/collector/models"
)

// insert sends rows as a single block.
func insert[T any](ctx context.Context, s *Store, query string, rows []T, values func(T) []any) error {
	batch, err := s.conn.PrepareBatch(ctx, query)
	if err != nil {
		return err
	}
	defer batch.Close()
	for _, row := range rows {
		if err := batch.Append(values(row)...); err != nil {
			return err
		}
	}
	return batch.Send()
}

func (s *Store) InsertTraces(ctx context.Context, rows []models.Trace) error {
	return insert(ctx, s, `INSERT INTO traces (trace_id, span_id, parent_span_id, service_name,
		operation_name, start_time, end_time, duration_ms, status_code, status_message, attributes)`,
		rows, func(t models.Trace) []any {
			return []any{t.TraceID, t.SpanID, t.ParentSpanID, t.ServiceName, t.OperationName,
				t.StartTime, t.EndTime, t.DurationMs, t.StatusCode, t.StatusMessage, t.Attributes}
		})
}

func (s *Store) InsertLogs(ctx context.Context, rows []models.Log) error {
	return insert(ctx, s, `INSERT INTO logs (log_id, trace_id, span_id, service_name, severity,
		message, timestamp, attributes)`,
		rows, func(l models.Log) []any {
			return []any{l.LogID, l.TraceID, l.SpanID, l.ServiceName, l.Severity,
				l.Message, l.Timestamp, l.Attributes}
		})
}

func (s *Store) InsertMetrics(ctx context.Context, rows []models.Metric) error {
	return insert(ctx, s, `INSERT INTO metrics (metric_id, service_name, metric_name, value,
		timestamp, labels)`,
		rows, func(m models.Metric) []any {
			return []any{m.MetricID, m.ServiceName, m.MetricName, m.Value, m.Timestamp, m.Labels}
		})
}

// SaveAnomaly inserts the anomaly or replaces its earlier version.
func (s *Store) SaveAnomaly(ctx context.Context, a models.Anomaly) error {
	return insert(ctx, s, `INSERT INTO anomalies (anomaly_id, service_name, metric_name, detected_at,
		resolved_at, current_value, baseline_mean, baseline_stddev, z_score, hypothesis,
		hypothesis_status, model, version)`,
		[]models.Anomaly{a}, func(a models.Anomaly) []any {
			return []any{a.AnomalyID, a.ServiceName, a.MetricName, a.DetectedAt, a.ResolvedAt,
				a.CurrentValue, a.BaselineMean, a.BaselineStddev, a.ZScore, a.Hypothesis,
				a.HypothesisStatus, a.Model, uint64(time.Now().UnixNano())}
		})
}
