import { describe, expect, it } from "vitest";
import { apiUrl, type Span } from "./api";
import { formatDuration, metricFormatter, niceTicks } from "./format";
import { layoutTrace, serviceColors } from "./trace";

const span = (id: string, parent: string, start: number, ms: number): Span => ({
  trace_id: "t", span_id: id, parent_span_id: parent, service_name: "s", operation_name: id,
  start_time: new Date(start).toISOString(), end_time: new Date(start + ms).toISOString(),
  duration_ms: ms, status_code: 0, status_message: "", attributes: {},
});

describe("layoutTrace", () => {
  it("nests children under parents in start order", () => {
    const { rows, totalMs } = layoutTrace([span("late", "root", 60, 20), span("root", "", 0, 100), span("leaf", "early", 20, 5), span("early", "root", 10, 40)]);
    expect(rows.map((r) => [r.span.span_id, r.depth])).toEqual([["root", 0], ["early", 1], ["leaf", 2], ["late", 1]]);
    expect(totalMs).toBe(100);
    expect(rows[3]).toMatchObject({ left: 60, width: 20 });
  });

  it("keeps orphans, duplicates and cycles from losing rows or looping", () => {
    const { rows } = layoutTrace([span("orphan", "missing", 0, 1), span("a", "b", 0, 1), span("b", "a", 0, 1), span("orphan", "missing", 0, 1)]);
    expect(rows.map((r) => r.span.span_id).sort()).toEqual(["a", "b", "orphan"]);
  });
});

describe("serviceColors", () => {
  it("never repeats a colour within a trace", () => {
    const colors = serviceColors(["a", "b", "c", "d", "e", "f", "g", "h"]);
    const used = [...colors.values()].filter((c) => c.includes("series"));
    expect(new Set(used).size).toBe(7);
    expect(colors.size).toBe(8);
  });
});

describe("formatting", () => {
  it("picks units", () => {
    expect(metricFormatter("error_rate")(0.123)).toBe("12.3%");
    expect(metricFormatter("avg_latency_ms")(1500)).toBe("1.50 s");
    expect(metricFormatter("queue.depth")(3)).toBe("3");
    expect(formatDuration(0.25)).toBe("0.25 ms");
  });
  it("builds ticks that cover the maximum", () => {
    expect(niceTicks(0)).toEqual([0, 1]);
    expect(niceTicks(100)).toEqual([0, 25, 50, 75, 100]);
    for (const max of [0.003, 0.7, 13, 999]) expect(niceTicks(max).at(-1)).toBeGreaterThanOrEqual(max);
  });
  it("drops empty query parameters", () => {
    expect(apiUrl("traces", { q: "a&b", service: "", limit: 5 })).toBe("/api/collector/traces?q=a%26b&limit=5");
  });
});
