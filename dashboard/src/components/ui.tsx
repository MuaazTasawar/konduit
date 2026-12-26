"use client";

import { useEffect, useState, type ReactNode } from "react";

export function PageHeader({ title, children, actions }: { title: string; children: ReactNode; actions?: ReactNode }) {
  return (
    <div className="row between">
      <div>
        <h1>{title}</h1>
        <p className="muted">{children}</p>
      </div>
      {actions}
    </div>
  );
}

export function StatCard({ label, value, sub, tone }: { label: string; value: ReactNode; sub?: ReactNode; tone?: string }) {
  return (
    <div className="card stat" style={{ "--tone": tone } as React.CSSProperties}>
      <div className="label">{label}</div>
      <div className="stat-value">{value}</div>
      {sub && <div className="small muted">{sub}</div>}
    </div>
  );
}

export function ErrorNotice({ message }: { message?: string }) {
  return message ? <div className="notice" role="alert">Could not load the latest data: {message}</div> : null;
}

/** Placeholder for a list that has no rows, either yet or at all. */
export function Empty({ loading, children }: { loading: boolean; children: ReactNode }) {
  return <div className="empty">{loading ? "Loading…" : children}</div>;
}

export function StatusBadge({ error }: { error: boolean }) {
  return <span className={`badge ${error ? "badge-error" : "badge-ok"}`}>{error ? "Error" : "OK"}</span>;
}

export function Select({ label, value, onChange, options }: {
  label: string;
  value: string;
  onChange: (value: string) => void;
  options: (string | [value: string, text: string])[];
}) {
  return (
    <select aria-label={label} value={value} onChange={(e) => onChange(e.target.value)}>
      {options.map((o) => {
        const [v, text] = typeof o === "string" ? [o, o] : o;
        return <option key={v} value={v}>{text}</option>;
      })}
    </select>
  );
}

export function WindowSelect({ value, onChange }: { value: string; onChange: (value: string) => void }) {
  return (
    <Select label="Time range" value={value} onChange={onChange}
      options={[["15", "Last 15 minutes"], ["60", "Last hour"], ["360", "Last 6 hours"], ["1440", "Last 24 hours"], ["10080", "Last 7 days"]]} />
  );
}

/** Service filter that keeps a chosen service listed even when it has no data. */
export function ServiceSelect({ value, services, onChange }: { value: string; services: string[]; onChange: (value: string) => void }) {
  const names = [...new Set(value ? [...services, value] : services)].sort();
  return <Select label="Service" value={value} onChange={onChange} options={[["", "All services"], ...names]} />;
}

/** Reports the text once typing pauses. Give it a key to reset it from outside. */
export function SearchInput({ initial, placeholder, onSearch }: { initial: string; placeholder: string; onSearch: (value: string) => void }) {
  const [text, setText] = useState(initial);
  useEffect(() => {
    if (text.trim() === initial) return;
    const timer = setTimeout(() => onSearch(text.trim()), 350);
    return () => clearTimeout(timer);
  }, [text, initial, onSearch]);
  return <input type="search" aria-label={placeholder} placeholder={placeholder} value={text} onChange={(e) => setText(e.target.value)} />;
}

export function Attributes({ values }: { values: Record<string, string> }) {
  return Object.entries(values).sort(([a], [b]) => a.localeCompare(b)).map(([key, value]) => (
    <div key={key} style={{ display: "contents" }}>
      <dt>{key}</dt>
      <dd className="mono">{value}</dd>
    </div>
  ));
}
