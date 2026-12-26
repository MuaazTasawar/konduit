package models

import "time"

// StatusError is the OpenTelemetry span status code for a failed span
// (0 = unset, 1 = ok, 2 = error).
const StatusError uint8 = 2

// TraceSummary is one row per trace, aggregated over all of its spans.
type TraceSummary struct {
	TraceID       string    `json:"trace_id"`
	SpanID        string    `json:"span_id"`
	ServiceName   string    `json:"service_name"`
	OperationName string    `json:"operation_name"`
	StartTime     time.Time `json:"start_time"`
	DurationMs    float64   `json:"duration_ms"`
	SpanCount     uint64    `json:"span_count"`
	ErrorCount    uint64    `json:"error_count"`
	Services      []string  `json:"services"`
	StatusCode    uint8     `json:"status_code"`
}

type TraceFilter struct {
	Service       string
	Search        string
	ErrorsOnly    bool
	MinDurationMs float64
	Since         time.Time
	Until         time.Time
	Limit         int
}

type LogFilter struct {
	Service  string
	Severity string
	Search   string
	TraceID  string
	Since    time.Time
	Until    time.Time
	Limit    int
}

type MetricFilter struct {
	Service string
	Name    string
	Since   time.Time
	Until   time.Time
	Limit   int
}

type AnomalyFilter struct {
	Service string
	Since   time.Time
	Limit   int
}

type ServiceStats struct {
	ServiceName string    `json:"service_name"`
	SpanCount   uint64    `json:"span_count"`
	ErrorCount  uint64    `json:"error_count"`
	AvgMs       float64   `json:"avg_ms"`
	P95Ms       float64   `json:"p95_ms"`
	P99Ms       float64   `json:"p99_ms"`
	LastSeen    time.Time `json:"last_seen"`
}

type ThroughputPoint struct {
	Timestamp time.Time `json:"timestamp"`
	Spans     uint64    `json:"spans"`
	Errors    uint64    `json:"errors"`
}

type Overview struct {
	TraceCount      uint64            `json:"trace_count"`
	SpanCount       uint64            `json:"span_count"`
	ErrorCount      uint64            `json:"error_count"`
	LogCount        uint64            `json:"log_count"`
	AnomalyCount    uint64            `json:"anomaly_count"`
	ActiveAnomalies uint64            `json:"active_anomalies"`
	Services        []ServiceStats    `json:"services"`
	Throughput      []ThroughputPoint `json:"throughput"`
}

type MetricSeries struct {
	ServiceName string `json:"service_name"`
	MetricName  string `json:"metric_name"`
}

// FailureGroup counts identical failures; used as evidence for root causes.
type FailureGroup struct {
	Source  string // "span" or "log"
	Name    string // operation name, or severity for logs
	Message string
	Count   uint64
}
