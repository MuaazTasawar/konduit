"use client";

import Link from "next/link";
import { apiUrl, type Overview } from "@/lib/api";
import { formatCount, formatDuration, formatPercent, formatTime } from "@/lib/format";
import { useFilters } from "@/lib/useFilters";
import { usePolling } from "@/lib/usePolling";
import MetricsChart from "./MetricsChart";
import { Empty, ErrorNotice, PageHeader, StatCard, WindowSelect } from "./ui";

const HIGH_ERROR_RATE = 0.05;

export default function OverviewView() {
  const { get, set } = useFilters();
  const window = get("window", "60");
  const { data, error, loading } = usePolling<Overview>(apiUrl("overview", { window }));
  const errorRate = data && data.span_count > 0 ? data.error_count / data.span_count : 0;

  return (
    <div className="stack">
      <PageHeader title="System overview" actions={<WindowSelect value={window} onChange={(v) => set({ window: v })} />}>
        Health of every service that sends telemetry.
      </PageHeader>
      <ErrorNotice message={error} />
      {!data ? (
        !error && <div className="card"><Empty loading={loading}>No data.</Empty></div>
      ) : (
        <div className={`stack ${loading ? "updating" : ""}`}>
          {data.active_anomalies > 0 && (
            <div className="notice row between">
              <span>{data.active_anomalies} active {data.active_anomalies === 1 ? "anomaly" : "anomalies"}</span>
              <Link href="/anomalies">See likely causes</Link>
            </div>
          )}
          <div className="stat-grid">
            <StatCard label="Traces" value={formatCount(data.trace_count)} sub={`${formatCount(data.span_count)} spans`} />
            <StatCard label="Span error rate" value={formatPercent(errorRate)} sub={`${formatCount(data.error_count)} failed spans`}
              tone={errorRate > HIGH_ERROR_RATE ? "var(--error)" : "var(--success)"} />
            <StatCard label="Services" value={data.services.length} />
            <StatCard label="Log entries" value={formatCount(data.log_count)} />
            <StatCard label="Anomalies" value={data.anomaly_count} sub={`${data.active_anomalies} active`}
              tone={data.active_anomalies > 0 ? "var(--error)" : "var(--success)"} />
          </div>
          <div className="card">
            <MetricsChart title="Spans over time" format={formatCount} times={data.throughput.map((p) => Date.parse(p.timestamp))}
              series={[
                { name: "All spans", color: "var(--series-1)", values: data.throughput.map((p) => p.spans) },
                { name: "Failed spans", color: "var(--series-2)", values: data.throughput.map((p) => p.errors) },
              ]} />
          </div>
          <div className="card" style={{ padding: 0 }}>
            {data.services.length === 0 ? (
              <Empty loading={false}>No traces in this time range. Point an OpenTelemetry exporter at the collector, or start the demo service.</Empty>
            ) : (
              <div className="table-wrap">
                <table>
                  <thead>
                    <tr>
                      <th>Service</th><th className="num">Spans</th><th className="num">Errors</th><th className="num">Average</th>
                      <th className="num">p95</th><th className="num">p99</th><th className="num">Last seen</th>
                    </tr>
                  </thead>
                  <tbody>
                    {data.services.map((s) => {
                      const rate = s.error_count / s.span_count;
                      return (
                        <tr key={s.service_name}>
                          <td><Link href={`/traces?service=${encodeURIComponent(s.service_name)}&window=${window}`}>{s.service_name}</Link></td>
                          <td className="num">{formatCount(s.span_count)}</td>
                          <td className="num"><span className={`badge ${rate > HIGH_ERROR_RATE ? "badge-error" : "badge-ok"}`}>{formatPercent(rate)}</span></td>
                          <td className="num">{formatDuration(s.avg_ms)}</td>
                          <td className="num">{formatDuration(s.p95_ms)}</td>
                          <td className="num">{formatDuration(s.p99_ms)}</td>
                          <td className="num">{formatTime(s.last_seen)}</td>
                        </tr>
                      );
                    })}
                  </tbody>
                </table>
              </div>
            )}
          </div>
        </div>
      )}
    </div>
  );
}
