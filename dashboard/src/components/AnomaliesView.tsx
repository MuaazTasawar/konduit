"use client";

import { apiUrl, type Anomaly } from "@/lib/api";
import { useFilters } from "@/lib/useFilters";
import { usePolling } from "@/lib/usePolling";
import AnomalyCard from "./AnomalyCard";
import RootCausePanel from "./RootCausePanel";
import { Empty, ErrorNotice, PageHeader } from "./ui";

export default function AnomaliesView() {
  const { get, set } = useFilters();
  const { data, error, loading } = usePolling<{ anomalies: Anomaly[] }>(apiUrl("anomalies", { limit: 100 }), 5_000);
  const anomalies = data?.anomalies ?? [];
  const selected = anomalies.find((a) => a.anomaly_id === get("id")) ?? anomalies[0];
  const active = anomalies.filter((a) => a.resolved_at === null).length;

  return (
    <div className="stack">
      <PageHeader title="Anomalies" actions={data && <span className={`badge ${active ? "badge-error" : "badge-ok"}`}>{active} active</span>}>
        Unusual error rates of the last 7 days, each with a likely cause.
      </PageHeader>
      <ErrorNotice message={error} />
      {!selected ? (
        <div className="card"><Empty loading={loading}>No anomalies. Error rates have stayed close to normal.</Empty></div>
      ) : (
        <div className="split split-side">
          <div className="stack-sm">
            {anomalies.map((a) => (
              <AnomalyCard key={a.anomaly_id} anomaly={a} selected={a === selected} onSelect={() => set({ id: a.anomaly_id })} />
            ))}
          </div>
          <RootCausePanel key={selected.anomaly_id} anomaly={selected} />
        </div>
      )}
    </div>
  );
}
