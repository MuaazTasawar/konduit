"use client";

import { useEffect, useRef, useState } from "react";
import { formatTime, niceTicks } from "@/lib/format";

export interface Series {
  name: string;
  color: string;
  values: number[];
}

interface Props {
  title: string;
  times: number[];
  series: Series[];
  format: (value: number) => string;
  height?: number;
  /** Dashed horizontal line, such as an anomaly's baseline. */
  baseline?: number;
  /** Vertical line at a moment in time. */
  marker?: { time: number; label: string };
}

const PAD = { left: 52, right: 12, top: 18, bottom: 22 };

/** Time-series lines sharing one axis. Times must be in ascending order. */
export default function MetricsChart({ title, times, series, format, height = 180, baseline, marker }: Props) {
  const box = useRef<HTMLDivElement>(null);
  const [width, setWidth] = useState(600);
  const [hover, setHover] = useState<number | null>(null);

  useEffect(() => {
    if (!box.current) return;
    const observer = new ResizeObserver(([entry]) => setWidth(Math.max(entry.contentRect.width, 200)));
    observer.observe(box.current);
    return () => observer.disconnect();
  }, []);

  const count = times.length;
  const index = hover !== null && hover < count ? hover : null;
  const [t0, t1] = [times[0], times[count - 1]];
  const max = series.reduce((m, s) => s.values.reduce((a, b) => Math.max(a, b), m), baseline ?? 0);
  const ticks = niceTicks(max);
  const top = ticks[ticks.length - 1];
  const plotW = width - PAD.left - PAD.right;
  const plotH = height - PAD.top - PAD.bottom;
  const x = (t: number) => PAD.left + (t1 > t0 ? ((t - t0) / (t1 - t0)) * plotW : plotW / 2);
  const y = (v: number) => PAD.top + plotH - (Math.max(v, 0) / top) * plotH;

  function nearest(clientX: number, rect: DOMRect) {
    const px = clientX - rect.left;
    let best = 0;
    for (let i = 1; i < count; i++) if (Math.abs(x(times[i]) - px) < Math.abs(x(times[best]) - px)) best = i;
    setHover(best);
  }

  return (
    <div className="stack-sm">
      <div className="row between">
        <h2>{title}</h2>
        {series.length > 1 && (
          <div className="row small">
            {series.map((s) => (
              <span key={s.name}><span className="swatch" style={{ background: s.color }} />{s.name}</span>
            ))}
          </div>
        )}
      </div>
      <div className="chart" ref={box}>
        <svg
          height={height} viewBox={`0 0 ${width} ${height}`} role="img" tabIndex={0}
          aria-label={`${title}. Latest: ${series.map((s) => `${s.name} ${format(s.values[count - 1])}`).join(", ")}. Use the arrow keys to read values.`}
          onPointerMove={(e) => nearest(e.clientX, e.currentTarget.getBoundingClientRect())}
          onPointerLeave={() => setHover(null)}
          onBlur={() => setHover(null)}
          onKeyDown={(e) => {
            const step = e.key === "ArrowLeft" ? -1 : e.key === "ArrowRight" ? 1 : 0;
            if (!step) return;
            e.preventDefault();
            setHover(Math.min(Math.max((index ?? count - 1) + step, 0), count - 1));
          }}
        >
          {ticks.map((t) => (
            <g key={t}>
              <line x1={PAD.left} x2={width - PAD.right} y1={y(t)} y2={y(t)} stroke="var(--border)" strokeWidth={t === 0 ? 1 : 0.5} />
              <text x={PAD.left - 8} y={y(t) + 4} textAnchor="end">{format(t)}</text>
            </g>
          ))}
          <text x={PAD.left} y={height - 4}>{formatTime(t0)}</text>
          {t1 > t0 && <text x={width - PAD.right} y={height - 4} textAnchor="end">{formatTime(t1)}</text>}
          {baseline !== undefined && (
            <line x1={PAD.left} x2={width - PAD.right} y1={y(baseline)} y2={y(baseline)} stroke="var(--text-muted)" strokeDasharray="4 4" />
          )}
          {marker && marker.time >= t0 && marker.time <= t1 && (
            <g>
              <line x1={x(marker.time)} x2={x(marker.time)} y1={PAD.top} y2={PAD.top + plotH} stroke="var(--error)" strokeDasharray="2 3" />
              <text x={x(marker.time)} y={11} textAnchor="middle">{marker.label}</text>
            </g>
          )}
          {series.map((s) => (
            <polyline key={s.name} fill="none" stroke={s.color} strokeWidth={2} strokeLinejoin="round" strokeLinecap="round"
              points={s.values.map((v, i) => `${x(times[i]).toFixed(1)},${y(v).toFixed(1)}`).join(" ")} />
          ))}
          {index !== null && (
            <g>
              <line x1={x(times[index])} x2={x(times[index])} y1={PAD.top} y2={PAD.top + plotH} stroke="var(--text-muted)" />
              {series.map((s) => (
                <circle key={s.name} cx={x(times[index])} cy={y(s.values[index])} r={4} fill={s.color} stroke="var(--bg-card)" strokeWidth={2} />
              ))}
            </g>
          )}
        </svg>
        {index !== null && (
          <div className="chart-tip" style={x(times[index]) < width / 2 ? { left: x(times[index]) + 12 } : { right: width - x(times[index]) + 12 }}>
            <div className="muted">{formatTime(times[index])}</div>
            {series.map((s) => (
              <div key={s.name}><span className="swatch" style={{ background: s.color }} />{s.name}: <strong>{format(s.values[index])}</strong></div>
            ))}
          </div>
        )}
      </div>
      <details>
        <summary>Show as table</summary>
        <div className="table-wrap" style={{ maxHeight: 220 }}>
          <table>
            <thead><tr><th>Time</th>{series.map((s) => <th key={s.name} className="num">{s.name}</th>)}</tr></thead>
            <tbody>
              {times.map((t, i) => (
                <tr key={i}><td>{formatTime(t)}</td>{series.map((s) => <td key={s.name} className="num">{format(s.values[i])}</td>)}</tr>
              ))}
            </tbody>
          </table>
        </div>
      </details>
    </div>
  );
}
