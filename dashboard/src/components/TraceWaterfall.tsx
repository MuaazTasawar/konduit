"use client";

import Link from "next/link";
import { useState } from "react";
import { apiUrl, isError, type Span } from "@/lib/api";
import { formatDateTime, formatDuration } from "@/lib/format";
import { layoutTrace, serviceColors } from "@/lib/trace";
import { usePolling } from "@/lib/usePolling";
import { Attributes, Empty, ErrorNotice } from "./ui";

export default function TraceWaterfall({ traceId }: { traceId: string }) {
  // Keeps refreshing, because late spans can arrive after the trace is opened.
  const { data, error, loading } = usePolling<{ spans: Span[] }>(apiUrl(`traces/${encodeURIComponent(traceId)}`), 15_000);
  const [open, setOpen] = useState<string | null>(null);

  const { rows, totalMs } = layoutTrace(data?.spans ?? []);
  const colors = serviceColors(rows.map((r) => r.span.service_name));

  return (
    <div className="stack-sm">
      <div className="row between">
        <h2>Trace waterfall</h2>
        <Link href={`/logs?trace_id=${encodeURIComponent(traceId)}&window=10080`}>Logs of this trace</Link>
      </div>
      <div className="mono muted">{traceId}</div>
      <ErrorNotice message={error} />
      {rows.length === 0 ? (
        !error && <Empty loading={loading}>No spans were found for this trace. It may have expired.</Empty>
      ) : (
        <>
          <div className="row small">
            {[...colors].map(([service, color]) => (
              <span key={service}><span className="swatch" style={{ background: color }} />{service}</span>
            ))}
          </div>
          <div className="row between small muted">
            <span>{rows.length} spans</span>
            <span>Total {formatDuration(totalMs)}</span>
          </div>
          <div>
            {rows.map(({ span, depth, left, width }) => {
              const expanded = open === span.span_id;
              return (
                <div key={span.span_id}>
                  <button className="span-row" aria-expanded={expanded} onClick={() => setOpen(expanded ? null : span.span_id)}>
                    <span className="span-name" style={{ paddingLeft: Math.min(depth, 8) * 12 }} title={span.operation_name}>
                      {isError(span) && <span style={{ color: "var(--error)" }}>✕ </span>}
                      {span.operation_name}
                      <span className="small muted"> · {span.service_name} · {formatDuration(span.duration_ms)}</span>
                    </span>
                    <span className="span-track">
                      <span className="span-bar" style={{
                        left: `${left}%`, width: `${width}%`, background: colors.get(span.service_name),
                        outline: isError(span) ? "2px solid var(--error)" : undefined, outlineOffset: 1,
                      }} />
                    </span>
                  </button>
                  {expanded && (
                    <dl className="details card" style={{ margin: "4px 0 8px" }}>
                      <dt>Started</dt><dd>{formatDateTime(span.start_time)}</dd>
                      <dt>Status</dt><dd>{isError(span) ? `Error: ${span.status_message || "no message"}` : "OK"}</dd>
                      <dt>Span ID</dt><dd className="mono">{span.span_id}</dd>
                      <Attributes values={span.attributes} />
                    </dl>
                  )}
                </div>
              );
            })}
          </div>
        </>
      )}
    </div>
  );
}
