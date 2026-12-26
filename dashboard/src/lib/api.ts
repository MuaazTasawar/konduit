export interface TraceSummary {
  trace_id: string;
  service_name: string;
  operation_name: string;
  start_time: string;
  duration_ms: number;
  span_count: number;
  error_count: number;
  services: string[];
  status_code: number;
}

export interface Span {
  trace_id: string;
  span_id: string;
  parent_span_id: string;
  service_name: string;
  operation_name: string;
  start_time: string;
  end_time: string;
  duration_ms: number;
  status_code: number;
  status_message: string;
  attributes: Record<string, string>;
}

export interface Log {
  log_id: string;
  trace_id: string;
  span_id: string;
  service_name: string;
  severity: string;
  message: string;
  timestamp: string;
  attributes: Record<string, string>;
}

export interface Metric {
  metric_id: string;
  value: number;
  timestamp: string;
}

export interface Anomaly {
  anomaly_id: string;
  service_name: string;
  metric_name: string;
  detected_at: string;
  resolved_at: string | null;
  current_value: number;
  baseline_mean: number;
  z_score: number;
  hypothesis: string;
  hypothesis_status: "pending" | "ready" | "fallback";
  model: string;
}

export interface ServiceStats {
  service_name: string;
  span_count: number;
  error_count: number;
  avg_ms: number;
  p95_ms: number;
  p99_ms: number;
  last_seen: string;
}

export interface Overview {
  trace_count: number;
  span_count: number;
  error_count: number;
  log_count: number;
  anomaly_count: number;
  active_anomalies: number;
  services: ServiceStats[];
  throughput: { timestamp: string; spans: number; errors: number }[];
}

export interface MetricSeries {
  service_name: string;
  metric_name: string;
}

/** OpenTelemetry span status: 0 unset, 1 ok, 2 error. */
export const isError = (span: { status_code: number }) => span.status_code === 2;

type Params = Record<string, string | number | undefined>;

/** Builds a URL of the dashboard's own proxy route, leaving out empty parameters. */
export function apiUrl(path: string, params: Params = {}): string {
  const query = new URLSearchParams();
  for (const [key, value] of Object.entries(params)) {
    if (value !== undefined && value !== "") query.set(key, String(value));
  }
  const text = query.toString();
  return `/api/collector/${path}${text ? `?${text}` : ""}`;
}

export async function getJSON<T>(url: string, signal?: AbortSignal): Promise<T> {
  const res = await fetch(url, { cache: "no-store", signal });
  const body = await res.json().catch(() => null);
  if (!res.ok) throw new Error(body?.error ?? `Request failed (${res.status})`);
  return body as T;
}
