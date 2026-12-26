"use client";

import { useCallback, useState } from "react";
import { apiUrl, type Log, type Overview } from "@/lib/api";
import { useFilters } from "@/lib/useFilters";
import { usePolling } from "@/lib/usePolling";
import LogTable from "./LogTable";
import { Empty, ErrorNotice, PageHeader, SearchInput, Select, ServiceSelect, WindowSelect } from "./ui";

const MAX_ROWS = 1000;

export default function LogsView() {
  const { get, set } = useFilters();
  const [limit, setLimit] = useState(100);
  const window = get("window", "60");
  const service = get("service");
  const severity = get("severity");
  const q = get("q");
  const traceId = get("trace_id");

  const { data, error, loading } = usePolling<{ logs: Log[] }>(
    apiUrl("logs", { window, service, severity, q, trace_id: traceId, limit }),
  );
  const { data: overview } = usePolling<Overview>(apiUrl("overview", { window }), 60_000);
  const logs = data?.logs ?? [];
  const search = useCallback((value: string) => set({ q: value }), [set]);

  return (
    <div className="stack">
      <PageHeader title="Logs">Structured logs from all services, newest first. Select a message for details.</PageHeader>
      <div className="row">
        <WindowSelect value={window} onChange={(v) => set({ window: v })} />
        <ServiceSelect value={service} services={overview?.services.map((s) => s.service_name) ?? []} onChange={(v) => set({ service: v })} />
        <Select label="Level" value={severity} onChange={(v) => set({ severity: v })}
          options={[["", "All levels"], "FATAL", "ERROR", "WARN", "INFO", "DEBUG", "TRACE"]} />
        <SearchInput initial={q} placeholder="Search messages" onSearch={search} />
        {traceId && <button className="button" onClick={() => set({ trace_id: "" })}>Trace {traceId.slice(0, 8)}… ✕</button>}
      </div>
      <ErrorNotice message={error} />
      <div className="card" style={{ padding: 0 }}>
        {logs.length === 0 ? (
          <Empty loading={loading}>No logs match these filters.</Empty>
        ) : (
          <div className={`table-wrap table-tall ${loading ? "updating" : ""}`}><LogTable logs={logs} /></div>
        )}
      </div>
      {logs.length >= limit && (
        <div className="row small muted">
          Showing the newest {logs.length}.
          {limit < MAX_ROWS
            ? <button className="button" onClick={() => setLimit(Math.min(limit * 3, MAX_ROWS))}>Show more</button>
            : " Narrow the filters to see older logs."}
        </div>
      )}
    </div>
  );
}
