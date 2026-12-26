import type { Span } from "./api";

export interface SpanRow {
  span: Span;
  depth: number;
  /** Position on the timeline, in percent of the whole trace. */
  left: number;
  width: number;
}

const millis = (iso: string) => new Date(iso).getTime();

/** Orders spans as a tree, parents before children, siblings by start time. */
export function layoutTrace(spans: Span[]): { rows: SpanRow[]; totalMs: number } {
  if (spans.length === 0) return { rows: [], totalMs: 0 };
  const start = Math.min(...spans.map((s) => millis(s.start_time)));
  const end = Math.max(...spans.map((s) => millis(s.end_time)));
  const totalMs = Math.max(end - start, 1);

  const sorted = [...spans].sort((a, b) => millis(a.start_time) - millis(b.start_time));
  const ids = new Set(spans.map((s) => s.span_id));
  const children = new Map<string, Span[]>();
  const roots: Span[] = [];
  for (const span of sorted) {
    // A span whose parent never arrived is shown at the top level.
    if (!span.parent_span_id || !ids.has(span.parent_span_id)) roots.push(span);
    else children.set(span.parent_span_id, [...(children.get(span.parent_span_id) ?? []), span]);
  }

  const rows: SpanRow[] = [];
  const seen = new Set<string>();
  const visit = (span: Span, depth: number) => {
    if (seen.has(span.span_id)) return; // duplicate ID or a cycle
    seen.add(span.span_id);
    const left = ((millis(span.start_time) - start) / totalMs) * 100;
    rows.push({ span, depth, left, width: Math.min((span.duration_ms / totalMs) * 100, 100 - left) });
    for (const child of children.get(span.span_id) ?? []) visit(child, depth + 1);
  };
  roots.forEach((s) => visit(s, 0));
  sorted.forEach((s) => visit(s, 0)); // members of a cycle have no root
  return { rows, totalMs };
}

const SLOTS = 7;

/**
 * Gives each service a chart colour derived from its name, so it looks the
 * same in every trace unless two services of one trace want the same slot.
 */
export function serviceColors(services: string[]): Map<string, string> {
  const colors = new Map<string, string>();
  const taken = new Set<number>();
  for (const service of [...new Set(services)].sort()) {
    if (taken.size === SLOTS) {
      colors.set(service, "var(--text-muted)");
      continue;
    }
    let slot = [...service].reduce((h, c) => (h * 31 + c.charCodeAt(0)) >>> 0, 7) % SLOTS;
    while (taken.has(slot)) slot = (slot + 1) % SLOTS;
    taken.add(slot);
    colors.set(service, `var(--series-${slot + 1})`);
  }
  return colors;
}
