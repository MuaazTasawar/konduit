export function formatDuration(ms: number): string {
  if (ms < 1) return `${ms.toFixed(2)} ms`;
  if (ms < 1000) return `${ms.toFixed(ms < 10 ? 1 : 0)} ms`;
  return `${(ms / 1000).toFixed(2)} s`;
}

export const formatPercent = (ratio: number) => `${(ratio * 100).toFixed(1)}%`;

const compact = new Intl.NumberFormat("en", { notation: "compact", maximumFractionDigits: 1 });
export const formatCount = (n: number) => compact.format(n);

export const formatTime = (iso: string | number) => new Date(iso).toLocaleTimeString([], { hour12: false });
export const formatDateTime = (iso: string) => new Date(iso).toLocaleString([], { hour12: false });

/** Picks a unit from the metric's name. */
export function metricFormatter(name: string): (value: number) => string {
  if (/(_rate|_ratio|\.utilization)$/.test(name)) return formatPercent;
  if (/(_ms|\.ms)(\.avg)?$/.test(name)) return formatDuration;
  return (v) => (Math.abs(v) >= 1000 ? formatCount(v) : String(Number(v.toFixed(3))));
}

export function severityOf(zScore: number): { label: string; badge: string } {
  if (zScore > 10) return { label: "Critical", badge: "badge-error" };
  if (zScore > 5) return { label: "High", badge: "badge-warn" };
  return { label: "Elevated", badge: "badge-info" };
}

/** Evenly spaced round numbers from zero to just above max. */
export function niceTicks(max: number, count = 4): number[] {
  if (!(max > 0)) return [0, 1];
  const raw = max / count;
  const magnitude = 10 ** Math.floor(Math.log10(raw));
  const step = [1, 2, 2.5, 5, 10].map((m) => m * magnitude).find((s) => s >= raw * (1 - 1e-9))!;
  return Array.from({ length: Math.ceil(max / step - 1e-9) + 1 }, (_, i) => i * step);
}
