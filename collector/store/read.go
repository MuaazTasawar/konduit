package store

import (
	"context"
	"strings"
	"time"

	"github.com/MuaazTasawar/konduit/collector/models"
)

// where collects conditions joined by AND; every value is a bound parameter.
type where struct {
	conds []string
	args  []any
}

func (w *where) add(cond string, args ...any) {
	w.conds = append(w.conds, cond)
	w.args = append(w.args, args...)
}

func (w *where) String() string {
	if len(w.conds) == 0 {
		return "1"
	}
	return strings.Join(w.conds, " AND ")
}

// Binding a time.Time directly would truncate it to whole seconds.
const msParam = "fromUnixTimestamp64Milli(toInt64(?), 'UTC')"

func (w *where) between(column string, since, until time.Time) {
	if !since.IsZero() {
		w.add(column+" >= "+msParam, since.UnixMilli())
	}
	if !until.IsZero() {
		w.add(column+" <= "+msParam, until.UnixMilli())
	}
}

// query scans every row into a T. The result is never nil, so it encodes as [].
func query[T any](ctx context.Context, s *Store, fields func(*T) []any, sql string, args ...any) ([]T, error) {
	rows, err := s.conn.Query(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []T{}
	for rows.Next() {
		var item T
		if err := rows.Scan(fields(&item)...); err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

func (s *Store) ListTraces(ctx context.Context, f models.TraceFilter) ([]models.TraceSummary, error) {
	var w, h where
	w.between("start_time", f.Since, f.Until)
	if f.Service != "" {
		h.add("has(svcs, ?)", f.Service)
	}
	if f.ErrorsOnly {
		h.add("errors > 0")
	}
	if f.MinDurationMs > 0 {
		h.add("total_ms >= ?", f.MinDurationMs)
	}
	if f.Search != "" {
		h.add("(trace_id = ? OR countIf(positionCaseInsensitiveUTF8(operation_name, ?) > 0) > 0)", f.Search, f.Search)
	}
	args := append(append(w.args, h.args...), f.Limit)
	// The root span is the one without a parent; if it has not arrived (or was
	// sampled out), the earliest span stands in for it.
	return query(ctx, s, func(t *models.TraceSummary) []any {
		return []any{&t.TraceID, &t.SpanID, &t.ServiceName, &t.OperationName, &t.StartTime,
			&t.DurationMs, &t.SpanCount, &t.ErrorCount, &t.Services, &t.StatusCode}
	}, `SELECT trace_id,
			argMin(span_id, (parent_span_id != '', start_time)),
			argMin(service_name, (parent_span_id != '', start_time)),
			argMin(operation_name, (parent_span_id != '', start_time)),
			min(start_time) AS started,
			toFloat64(dateDiff('millisecond', min(start_time), max(end_time))) AS total_ms,
			count() AS spans,
			countIf(status_code = 2) AS errors,
			arraySort(groupUniqArray(service_name)) AS svcs,
			toUInt8(if(errors > 0, 2, 0))
		FROM traces WHERE `+w.String()+`
		GROUP BY trace_id HAVING `+h.String()+`
		ORDER BY started DESC LIMIT ?`, args...)
}

func (s *Store) GetTrace(ctx context.Context, traceID string) ([]models.Trace, error) {
	return query(ctx, s, func(t *models.Trace) []any {
		return []any{&t.TraceID, &t.SpanID, &t.ParentSpanID, &t.ServiceName, &t.OperationName,
			&t.StartTime, &t.EndTime, &t.DurationMs, &t.StatusCode, &t.StatusMessage, &t.Attributes}
	}, `SELECT trace_id, span_id, parent_span_id, service_name, operation_name,
			start_time, end_time, duration_ms, status_code, status_message, attributes
		FROM traces WHERE trace_id = ? ORDER BY start_time LIMIT 5000`, traceID)
}

func (s *Store) ListLogs(ctx context.Context, f models.LogFilter) ([]models.Log, error) {
	var w where
	w.between("timestamp", f.Since, f.Until)
	if f.Service != "" {
		w.add("service_name = ?", f.Service)
	}
	if f.Severity != "" {
		w.add("severity = ?", f.Severity)
	}
	if f.TraceID != "" {
		w.add("trace_id = ?", f.TraceID)
	}
	if f.Search != "" {
		w.add("positionCaseInsensitiveUTF8(message, ?) > 0", f.Search)
	}
	return query(ctx, s, func(l *models.Log) []any {
		return []any{&l.LogID, &l.TraceID, &l.SpanID, &l.ServiceName, &l.Severity,
			&l.Message, &l.Timestamp, &l.Attributes}
	}, `SELECT log_id, trace_id, span_id, service_name, severity, message, timestamp, attributes
		FROM logs WHERE `+w.String()+` ORDER BY timestamp DESC LIMIT ?`, append(w.args, f.Limit)...)
}

// ListMetrics returns the newest points first.
func (s *Store) ListMetrics(ctx context.Context, f models.MetricFilter) ([]models.Metric, error) {
	var w where
	w.add("service_name = ? AND metric_name = ?", f.Service, f.Name)
	w.between("timestamp", f.Since, f.Until)
	return query(ctx, s, func(m *models.Metric) []any {
		return []any{&m.MetricID, &m.ServiceName, &m.MetricName, &m.Value, &m.Timestamp, &m.Labels}
	}, `SELECT metric_id, service_name, metric_name, value, timestamp, labels
		FROM metrics WHERE `+w.String()+` ORDER BY timestamp DESC LIMIT ?`, append(w.args, f.Limit)...)
}

// MetricCatalog lists which metrics each service has reported since the given time.
func (s *Store) MetricCatalog(ctx context.Context, since time.Time) ([]models.MetricSeries, error) {
	return query(ctx, s, func(m *models.MetricSeries) []any {
		return []any{&m.ServiceName, &m.MetricName}
	}, `SELECT DISTINCT service_name, metric_name FROM metrics
		WHERE timestamp >= `+msParam+` ORDER BY service_name, metric_name LIMIT 2000`, since.UnixMilli())
}

const anomalyColumns = `anomaly_id, service_name, metric_name, detected_at, resolved_at,
	current_value, baseline_mean, baseline_stddev, z_score, hypothesis, hypothesis_status, model`

func anomalyFields(a *models.Anomaly) []any {
	return []any{&a.AnomalyID, &a.ServiceName, &a.MetricName, &a.DetectedAt, &a.ResolvedAt,
		&a.CurrentValue, &a.BaselineMean, &a.BaselineStddev, &a.ZScore, &a.Hypothesis,
		&a.HypothesisStatus, &a.Model}
}

func (s *Store) ListAnomalies(ctx context.Context, f models.AnomalyFilter) ([]models.Anomaly, error) {
	var w where
	w.between("detected_at", f.Since, time.Time{})
	if f.Service != "" {
		w.add("service_name = ?", f.Service)
	}
	return query(ctx, s, anomalyFields, `SELECT `+anomalyColumns+` FROM anomalies FINAL
		WHERE `+w.String()+` ORDER BY detected_at DESC LIMIT ?`, append(w.args, f.Limit)...)
}

// UnfinishedAnomalies returns anomalies that a previous run left open or unanalysed.
func (s *Store) UnfinishedAnomalies(ctx context.Context) ([]models.Anomaly, error) {
	return query(ctx, s, anomalyFields, `SELECT `+anomalyColumns+` FROM anomalies FINAL
		WHERE resolved_at IS NULL OR hypothesis_status = 'pending' ORDER BY detected_at`)
}

func (s *Store) Overview(ctx context.Context, since, until time.Time) (models.Overview, error) {
	var o models.Overview
	from, to := since.UnixMilli(), until.UnixMilli()

	err := s.conn.QueryRow(ctx, `SELECT uniq(trace_id), count(), countIf(status_code = 2) FROM traces
		WHERE start_time >= `+msParam+` AND start_time <= `+msParam, from, to).
		Scan(&o.TraceCount, &o.SpanCount, &o.ErrorCount)
	if err != nil {
		return o, err
	}
	err = s.conn.QueryRow(ctx, `SELECT count() FROM logs
		WHERE timestamp >= `+msParam+` AND timestamp <= `+msParam, from, to).Scan(&o.LogCount)
	if err != nil {
		return o, err
	}
	err = s.conn.QueryRow(ctx, `SELECT countIf(detected_at >= `+msParam+`), countIf(resolved_at IS NULL)
		FROM anomalies FINAL`, from).Scan(&o.AnomalyCount, &o.ActiveAnomalies)
	if err != nil {
		return o, err
	}

	o.Services, err = query(ctx, s, func(v *models.ServiceStats) []any {
		return []any{&v.ServiceName, &v.SpanCount, &v.ErrorCount, &v.AvgMs, &v.P95Ms, &v.P99Ms, &v.LastSeen}
	}, `SELECT service_name, count(), countIf(status_code = 2), avg(duration_ms),
			quantile(0.95)(duration_ms), quantile(0.99)(duration_ms), max(start_time)
		FROM traces WHERE start_time >= `+msParam+` AND start_time <= `+msParam+`
		GROUP BY service_name ORDER BY service_name LIMIT 200`, from, to)
	if err != nil {
		return o, err
	}

	step := max(until.Sub(since)/60, time.Second)
	points, err := query(ctx, s, func(p *models.ThroughputPoint) []any {
		return []any{&p.Timestamp, &p.Spans, &p.Errors}
	}, `SELECT toDateTime(intDiv(toUnixTimestamp(start_time), ?) * ?, 'UTC') AS bucket,
			count(), countIf(status_code = 2)
		FROM traces WHERE start_time >= `+msParam+` AND start_time <= `+msParam+`
		GROUP BY bucket ORDER BY bucket`, int64(step.Seconds()), int64(step.Seconds()), from, to)
	o.Throughput = fillGaps(points, since, until, int64(step.Seconds()))
	return o, err
}

// fillGaps inserts zero points for empty buckets, so quiet periods are drawn as zero.
func fillGaps(points []models.ThroughputPoint, since, until time.Time, step int64) []models.ThroughputPoint {
	byTime := make(map[int64]models.ThroughputPoint, len(points))
	for _, p := range points {
		byTime[p.Timestamp.Unix()] = p
	}
	out := []models.ThroughputPoint{}
	for t := since.Unix() / step * step; t <= until.Unix(); t += step {
		p, ok := byTime[t]
		if !ok {
			p = models.ThroughputPoint{Timestamp: time.Unix(t, 0).UTC()}
		}
		out = append(out, p)
	}
	return out
}

// TopFailures returns the most frequent span and log errors of a service.
func (s *Store) TopFailures(ctx context.Context, service string, since time.Time) ([]models.FailureGroup, error) {
	return query(ctx, s, func(f *models.FailureGroup) []any {
		return []any{&f.Source, &f.Name, &f.Message, &f.Count}
	}, `SELECT 'span' AS source, operation_name AS name, substringUTF8(status_message, 1, 200) AS message, count() AS n
			FROM traces WHERE service_name = ? AND start_time >= `+msParam+` AND status_code = 2
			GROUP BY name, message ORDER BY n DESC LIMIT 5
		UNION ALL
		SELECT 'log' AS source, severity AS name, substringUTF8(logs.message, 1, 200) AS message, count() AS n
			FROM logs WHERE service_name = ? AND timestamp >= `+msParam+` AND severity IN ('ERROR', 'FATAL')
			GROUP BY name, message ORDER BY n DESC LIMIT 5`,
		service, since.UnixMilli(), service, since.UnixMilli())
}
