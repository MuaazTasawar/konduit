-- Tables are ordered by service and time, so lookups by trace ID need a skip index.
ALTER TABLE traces ADD INDEX IF NOT EXISTS idx_traces_trace_id trace_id TYPE bloom_filter(0.01) GRANULARITY 1;
ALTER TABLE logs ADD INDEX IF NOT EXISTS idx_logs_trace_id trace_id TYPE bloom_filter(0.01) GRANULARITY 1;
ALTER TABLE traces MATERIALIZE INDEX idx_traces_trace_id;
ALTER TABLE logs MATERIALIZE INDEX idx_logs_trace_id;
