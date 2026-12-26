import type { Anomaly } from "@/lib/api";
import { formatDateTime, metricFormatter, severityOf } from "@/lib/format";

export default function AnomalyCard({ anomaly, selected, onSelect }: { anomaly: Anomaly; selected: boolean; onSelect: () => void }) {
  const severity = severityOf(anomaly.z_score);
  const active = anomaly.resolved_at === null;
  return (
    <button className="card anomaly stack-sm" data-active={active} aria-pressed={selected} onClick={onSelect}>
      <span className="row between">
        <strong>{anomaly.service_name}</strong>
        <span className="row" style={{ gap: 6 }}>
          <span className={`badge ${active ? "badge-error" : "badge-ok"}`}>{active ? "Active" : "Resolved"}</span>
          <span className={`badge ${severity.badge}`}>{severity.label}</span>
        </span>
      </span>
      <span className="small muted">
        {anomaly.metric_name} at {metricFormatter(anomaly.metric_name)(anomaly.current_value)} · {formatDateTime(anomaly.detected_at)}
      </span>
    </button>
  );
}
