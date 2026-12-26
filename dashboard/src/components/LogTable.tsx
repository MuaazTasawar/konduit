"use client";

import Link from "next/link";
import { Fragment, useState } from "react";
import type { Log } from "@/lib/api";
import { formatDateTime, formatTime } from "@/lib/format";
import { Attributes } from "./ui";

const BADGES: Record<string, string> = {
  FATAL: "badge-error", ERROR: "badge-error", WARN: "badge-warn", INFO: "badge-info",
};

export default function LogTable({ logs }: { logs: Log[] }) {
  const [open, setOpen] = useState<string | null>(null);
  return (
    <table>
      <thead><tr><th>Time</th><th>Level</th><th>Service</th><th>Message</th></tr></thead>
      <tbody>
        {logs.map((log) => {
          const expanded = open === log.log_id;
          return (
            <Fragment key={log.log_id}>
              <tr>
                <td className="nowrap muted">{formatTime(log.timestamp)}</td>
                <td><span className={`badge ${BADGES[log.severity] ?? ""}`}>{log.severity}</span></td>
                <td className="nowrap">{log.service_name}</td>
                <td className="break">
                  <button className="link-button" style={{ color: "inherit", textAlign: "left" }} aria-expanded={expanded}
                    onClick={() => setOpen(expanded ? null : log.log_id)}>
                    {log.message}
                  </button>
                </td>
              </tr>
              {expanded && (
                <tr>
                  <td colSpan={4}>
                    <dl className="details">
                      <dt>Time</dt><dd>{formatDateTime(log.timestamp)}</dd>
                      {log.trace_id && (
                        <>
                          <dt>Trace</dt>
                          <dd><Link className="mono" href={`/traces?trace_id=${encodeURIComponent(log.trace_id)}`}>{log.trace_id}</Link></dd>
                        </>
                      )}
                      <Attributes values={log.attributes} />
                    </dl>
                  </td>
                </tr>
              )}
            </Fragment>
          );
        })}
      </tbody>
    </table>
  );
}
