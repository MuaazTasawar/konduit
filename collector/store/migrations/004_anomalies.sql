CREATE TABLE IF NOT EXISTS anomalies
(
    anomaly_id        String,
    service_name      String,
    metric_name       String,
    detected_at       DateTime64(3, 'UTC'),
    resolved_at       Nullable(DateTime64(3, 'UTC')),
    current_value     Float64,
    baseline_mean     Float64,
    baseline_stddev   Float64,
    z_score           Float64,
    hypothesis        String,
    hypothesis_status LowCardinality(String),
    model             String,
    version           UInt64
)
ENGINE = ReplacingMergeTree(version)
PARTITION BY toYYYYMM(detected_at)
ORDER BY (service_name, detected_at, anomaly_id)
TTL toDateTime(detected_at) + INTERVAL 90 DAY;
