"use client";

import { useMemo, useState } from "react";
import type { Bucket } from "@/lib/types";

// Decisions per time bucket as stacked bars: allowed, ran after approval, held, denied (bottom to
// top, so green and amber never touch; the palette passed the dataviz validator in this order).
// Thin bars with a 2px surface gap between segments, a recessive axis, a legend with totals, and a
// per-bar tooltip.

const SERIES = [
  { key: "allowed", label: "Allowed", fill: "fill-allow", bg: "bg-allow" },
  { key: "run_after_approval", label: "Ran after approval", fill: "fill-run", bg: "bg-run" },
  { key: "held", label: "Held for a human", fill: "fill-held", bg: "bg-held" },
  { key: "denied", label: "Denied", fill: "fill-deny", bg: "bg-deny" },
] as const;
type Key = (typeof SERIES)[number]["key"];

const W = 960;
const H = 220;
const PAD = { top: 12, right: 8, bottom: 26, left: 36 };
const GAP = 2;

function niceMax(v: number): number {
  if (v <= 4) return 4;
  const pow = 10 ** Math.floor(Math.log10(v));
  for (const m of [1, 1.5, 2, 2.5, 3, 4, 5, 6, 8, 10]) if (m * pow >= v) return m * pow;
  return 10 * pow;
}

function timeLabel(iso: string, spanHours: number) {
  const d = new Date(iso);
  return spanHours > 48
    ? d.toLocaleDateString("en-GB", { weekday: "short", hour: "2-digit", hour12: false })
    : d.toLocaleTimeString("en-GB", { hour: "2-digit", minute: "2-digit", hour12: false });
}

export function DecisionChart({ series }: { series: Bucket[] }) {
  const [hover, setHover] = useState<number | null>(null);
  const totals = useMemo(() => {
    const t: Record<Key, number> = { allowed: 0, run_after_approval: 0, held: 0, denied: 0 };
    for (const b of series) for (const s of SERIES) t[s.key] += b[s.key];
    return t;
  }, [series]);
  const max = niceMax(Math.max(1, ...series.map((b) => SERIES.reduce((n, s) => n + b[s.key], 0))));
  const plotW = W - PAD.left - PAD.right;
  const plotH = H - PAD.top - PAD.bottom;
  const step = plotW / Math.max(1, series.length);
  const barW = Math.max(2, Math.min(18, step * 0.62));
  const y = (v: number) => (v / max) * plotH;
  const spanHours = series.length > 1 ? (new Date(series.at(-1)!.start).getTime() - new Date(series[0].start).getTime()) / 3.6e6 : 1;
  const ticks = [0, max / 2, max];
  const labelEvery = Math.max(1, Math.round(series.length / 6));
  const all = SERIES.reduce((n, s) => n + totals[s.key], 0);

  return (
    <div>
      <ul className="mb-4 flex flex-wrap gap-x-6 gap-y-2" aria-label="Legend">
        {SERIES.map((s) => (
          <li key={s.key} className="flex items-center gap-2 text-[13px] text-muted">
            <span aria-hidden className={`h-2.5 w-2.5 rounded-[2px] ${s.bg}`} />
            {s.label}
            <span className="tabular font-medium text-ink">{totals[s.key]}</span>
          </li>
        ))}
      </ul>
      <div className="relative">
        <svg
          viewBox={`0 0 ${W} ${H}`}
          className="block h-auto w-full"
          role="img"
          aria-label={`Tool-call decisions over time: ${all} in total, ${totals.denied} denied, ${totals.held} held for a human`}
          onMouseLeave={() => setHover(null)}
        >
          {ticks.map((t) => (
            <g key={t}>
              <line x1={PAD.left} x2={W - PAD.right} y1={PAD.top + plotH - y(t)} y2={PAD.top + plotH - y(t)} className="stroke-line" />
              <text x={PAD.left - 8} y={PAD.top + plotH - y(t) + 4} textAnchor="end" className="fill-muted text-[11px]">
                {Number.isInteger(t) ? t : t.toFixed(1)}
              </text>
            </g>
          ))}
          {series.map((b, i) => {
            const cx = PAD.left + step * i + step / 2;
            let top = PAD.top + plotH;
            const segs = SERIES.filter((s) => b[s.key] > 0).map((s) => {
              const h = y(b[s.key]);
              const seg = { s, y: top - h, h };
              top -= h;
              return seg;
            });
            return (
              <g key={b.start} onMouseEnter={() => setHover(i)}>
                {/* hit target wider and taller than the bar */}
                <rect x={cx - step / 2} y={PAD.top} width={step} height={plotH} fill="transparent" />
                {hover === i && <rect x={cx - step / 2} y={PAD.top} width={step} height={plotH} className="fill-ink/5" />}
                {segs.map(({ s, y: sy, h }, j) => {
                  const last = j === segs.length - 1;
                  const hh = Math.max(1, h - (last ? 0 : GAP));
                  return (
                    <rect
                      key={s.key}
                      x={cx - barW / 2}
                      y={sy + (last ? 0 : GAP)}
                      width={barW}
                      height={hh}
                      rx={last ? Math.min(2, barW / 2) : 0}
                      className={s.fill}
                    />
                  );
                })}
                {i % labelEvery === 0 && (
                  <text x={cx} y={H - 6} textAnchor="middle" className="fill-muted text-[11px]">
                    {timeLabel(b.start, spanHours)}
                  </text>
                )}
              </g>
            );
          })}
          <line x1={PAD.left} x2={W - PAD.right} y1={PAD.top + plotH} y2={PAD.top + plotH} className="stroke-line-strong" />
        </svg>
        {hover !== null && series[hover] && (
          <div
            role="tooltip"
            className="pointer-events-none absolute top-2 z-10 w-52 rounded-md border border-line bg-panel-2 p-3 text-[13px] shadow-[0_12px_24px_-12px_rgb(0_0_0/0.3)]"
            // Set only in the browser after a hover (CSSOM), which the CSP allows; never server-rendered.
            style={{
              left: `clamp(0px, calc(${((PAD.left + step * hover + step / 2) / W) * 100}% - 104px), calc(100% - 208px))`,
            }}
          >
            <div className="mb-2 font-medium text-ink">{timeLabel(series[hover].start, Math.min(spanHours, 48))}</div>
            {SERIES.map((s) => (
              <div key={s.key} className="flex items-center justify-between gap-3 py-0.5">
                <span className="flex items-center gap-2 text-muted">
                  <span aria-hidden className={`h-2 w-2 rounded-[2px] ${s.bg}`} />
                  {s.label}
                </span>
                <span className="tabular font-medium text-ink">{series[hover][s.key]}</span>
              </div>
            ))}
          </div>
        )}
      </div>
    </div>
  );
}
