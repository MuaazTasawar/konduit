"use client";

import { apiUrl, type Metric, type MetricSeries } from "@/lib/api";
import { metricFormatter } from "@/lib/format";
import { useFilters } from "@/lib/useFilters";
import { usePolling } from "@/lib/usePolling";
import MetricsChart from "./MetricsChart";
import { Empty, ErrorNotice, PageHeader, Select, StatCard, WindowSelect } from "./ui";

export default function MetricsView() {
  const { get, set } = useFilters();
  const window = get("window", "60");
  const catalog = usePolling<{ series: MetricSeries[] }>(apiUrl("metrics/catalog", { window: 10080 }), 60_000);
  const series = catalog.data?.series ?? [];

  const services = [...new Set(series.map((s) => s.service_name))];
  const service = services.includes(get("service")) ? get("service") : (services[0] ?? "");
  const names = series.filter((s) => s.service_name === service).map((s) => s.metric_name);
  const wanted = get("metric", "error_rate");
  const metric = names.includes(wanted) ? wanted : (names[0] ?? "");

  const { data, error, loading } = usePolling<{ metrics: Metric[] }>(
    service && metric ? apiUrl("metrics", { service, metric, window, limit: 1000 }) : null,
  );
  const points = [...(data?.metrics ?? [])].reverse();
  const values = points.map((p) => p.value);
  const format = metricFormatter(metric);

  return (
    <div className="stack">
      <PageHeader title="Metrics">Any metric a service has reported in the last 7 days.</PageHeader>
      <ErrorNotice message={catalog.error ?? error} />
      {series.length === 0 ? (
        <div className="card"><Empty loading={catalog.loading}>No metrics have been received yet.</Empty></div>
      ) : (
        <>
          <div className="row">
            <WindowSelect value={window} onChange={(v) => set({ window: v })} />
            <Select label="Service" value={service} onChange={(v) => set({ service: v })} options={services} />
            <Select label="Metric" value={metric} onChange={(v) => set({ metric: v })} options={names} />
          </div>
          {points.length === 0 ? (
            <div className="card"><Empty loading={loading}>No samples in this time range.</Empty></div>
          ) : (
            <div className={`stack ${loading ? "updating" : ""}`}>
              <div className="stat-grid">
                <StatCard label="Latest" value={format(values[values.length - 1])} />
                <StatCard label="Average" value={format(values.reduce((a, b) => a + b, 0) / values.length)} />
                <StatCard label="Highest" value={format(values.reduce((a, b) => Math.max(a, b)))} />
              </div>
              <div className="card">
                <MetricsChart title={`${service} — ${metric}`} height={280} format={format}
                  times={points.map((p) => Date.parse(p.timestamp))}
                  series={[{ name: metric, color: "var(--series-1)", values }]} />
                {points.length === 1000 && <p className="small muted">Showing the newest 1000 samples. Choose a shorter range to see all of them.</p>}
              </div>
            </div>
          )}
        </>
      )}
    </div>
  );
}
