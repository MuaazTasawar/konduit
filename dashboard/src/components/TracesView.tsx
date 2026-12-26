"use client";

import { useCallback } from "react";
import { apiUrl, isError, type Overview, type TraceSummary } from "@/lib/api";
import { formatDuration, formatTime } from "@/lib/format";
import { useFilters } from "@/lib/useFilters";
import { usePolling } from "@/lib/usePolling";
import TraceWaterfall from "./TraceWaterfall";
import { Empty, ErrorNotice, PageHeader, SearchInput, Select, ServiceSelect, StatusBadge, WindowSelect } from "./ui";

export default function TracesView() {
  const { get, set } = useFilters();
  const window = get("window", "60");
  const service = get("service");
  const status = get("status");
  const slow = get("min_duration_ms");
  const q = get("q");
  const selected = get("trace_id");

  const { data, error, loading } = usePolling<{ traces: TraceSummary[] }>(
    apiUrl("traces", { window, service, status, min_duration_ms: slow, q, limit: 100 }),
  );
  const { data: overview } = usePolling<Overview>(apiUrl("overview", { window }), 60_000);
  const traces = data?.traces ?? [];
  const search = useCallback((value: string) => set({ q: value }), [set]);

  return (
    <div className="stack">
      <PageHeader title="Traces">Requests across all services. Select one to see where its time went.</PageHeader>
      <div className="row">
        <WindowSelect value={window} onChange={(v) => set({ window: v })} />
        <ServiceSelect value={service} services={overview?.services.map((s) => s.service_name) ?? []} onChange={(v) => set({ service: v })} />
        <Select label="Status" value={status} onChange={(v) => set({ status: v })} options={[["", "Any status"], ["error", "Errors only"]]} />
        <Select label="Duration" value={slow} onChange={(v) => set({ min_duration_ms: v })}
          options={[["", "Any duration"], ["100", "Over 100 ms"], ["500", "Over 500 ms"], ["1000", "Over 1 s"]]} />
        <SearchInput initial={q} placeholder="Operation or trace ID" onSearch={search} />
      </div>
      <ErrorNotice message={error} />
      <div className={`split ${selected ? "split-even" : ""}`}>
        <div className="card" style={{ padding: 0 }}>
          {traces.length === 0 ? (
            <Empty loading={loading}>No traces match these filters.</Empty>
          ) : (
            <div className={`table-wrap table-tall ${loading ? "updating" : ""}`}>
              <table>
                <thead>
                  <tr><th>Time</th><th>Operation</th><th>Service</th><th className="num">Spans</th><th className="num">Duration</th><th>Status</th></tr>
                </thead>
                <tbody>
                  {traces.map((t) => (
                    <tr key={t.trace_id} aria-selected={t.trace_id === selected}>
                      <td className="nowrap muted">{formatTime(t.start_time)}</td>
                      <td className="break">
                        <button className="link-button" style={{ textAlign: "left" }}
                          onClick={() => set({ trace_id: t.trace_id === selected ? "" : t.trace_id })}>
                          {t.operation_name}
                        </button>
                      </td>
                      <td>{t.service_name}</td>
                      <td className="num">{t.span_count}</td>
                      <td className="num">{formatDuration(t.duration_ms)}</td>
                      <td><StatusBadge error={isError(t)} /></td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          )}
        </div>
        {selected && <div className="card"><TraceWaterfall key={selected} traceId={selected} /></div>}
      </div>
    </div>
  );
}
