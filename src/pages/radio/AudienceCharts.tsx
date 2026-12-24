import { useEffect, useRef, useState, type KeyboardEvent, type PointerEvent, type ReactNode } from "react";
import { axisTicks, dayMarks, statsRuns, type RadioAudience, type StatsSeries } from "../../core/agent/radioStats";
import { fmt } from "../../i18n/es";
import { R } from "./common";

const A = R.audience;
// The readable step of the accent: it stands out on the card in light and dark, with any accent.
const INK = "var(--accent-soft-foreground)";
const LEFT = 36;
const BOTTOM = 22;
const TOP = 8;

export const num = (v: number, digits = 1) => v.toLocaleString("es", { maximumFractionDigits: v >= 100 ? 0 : digits });

function useWidth() {
  const ref = useRef<HTMLDivElement>(null);
  const [width, setWidth] = useState(0);
  useEffect(() => {
    const el = ref.current;
    if (!el) return;
    const ro = new ResizeObserver(() => setWidth(el.clientWidth));
    ro.observe(el);
    return () => ro.disconnect();
  }, []);
  return { ref, width };
}

function Tip({ x, width, title, a }: { x: number; width: number; title: string; a: RadioAudience }) {
  return (
    <div role="status" className="pointer-events-none absolute top-0 z-10 w-max max-w-48 rounded-xl border border-[var(--border)] bg-[var(--surface)] px-3 py-2 text-xs shadow-lg"
      style={x > width / 2 ? { right: width - x + 10 } : { left: x + 10 }}>
      <p className="text-[var(--muted)]">{title}</p>
      <p><b className="text-sm">{num(a.average)}</b> {A.tipAverage}</p>
      <p><b>{num(a.peak)}</b> {A.tipPeak}</p>
      <p><b>{num(a.sessions)}</b> {A.tipSessions}</p>
    </div>
  );
}

function Axis({ ticks, top, width, height }: { ticks: number[]; top: number; width: number; height: number }) {
  const plot = height - TOP - BOTTOM;
  return ticks.map((v) => {
    const y = TOP + plot * (1 - v / top);
    return (
      <g key={v}>
        <line x1={LEFT} x2={width} y1={y} y2={y} stroke="var(--border)" strokeWidth="1" />
        <text x={LEFT - 6} y={y + 4} textAnchor="end" className="fill-[var(--muted)] text-[11px] tabular-nums">{num(v)}</text>
      </g>
    );
  });
}

/** Listeners over time: the average as a line; pointing at it (or the arrow keys) reads any moment. */
export function AudienceLine({ series, label, title, name }: {
  series: StatsSeries;
  /** The text of a place of the time axis, and of a point's time. */
  label: (x: number) => string;
  title: (a: RadioAudience) => string;
  name: string;
}) {
  const { ref, width } = useWidth();
  const [on, setOn] = useState<number | null>(null);
  const height = 220;
  const { points, step, span } = series;
  const ticks = axisTicks(Math.max(0, ...points.map((p) => p.data.average)));
  const top = ticks[ticks.length - 1]!;
  const plotW = Math.max(1, width - LEFT - 8);
  const plotH = height - TOP - BOTTOM;
  // Each point stands in the middle of the time it covers.
  const px = (x: number) => LEFT + ((x + step / 2) / span) * plotW;
  const py = (v: number) => TOP + plotH * (1 - v / top);
  const at = on === null ? undefined : points[Math.min(on, points.length - 1)];

  const nearest = (e: PointerEvent<HTMLDivElement>) => {
    const x = e.clientX - e.currentTarget.getBoundingClientRect().left;
    let best = 0;
    points.forEach((p, i) => { if (Math.abs(px(p.x) - x) < Math.abs(px(points[best]!.x) - x)) best = i; });
    setOn(points.length ? best : null);
  };
  const keys = (e: KeyboardEvent) => {
    const move = { ArrowLeft: -1, ArrowRight: 1 }[e.key];
    if (e.key === "Escape") setOn(null);
    if (!move || !points.length) return;
    e.preventDefault();
    setOn((i) => Math.max(0, Math.min(points.length - 1, (i ?? points.length - 1) + (i === null ? 0 : move))));
  };
  const marks = dayMarks(span, width < 480 ? 4 : 8);

  return (
    <div ref={ref} className="relative w-full touch-pan-y rounded-xl outline-none focus-visible:ring-2 focus-visible:ring-[var(--focus)]" style={{ height }}
      tabIndex={0} role="group" aria-label={name} onPointerMove={nearest} onPointerDown={nearest} onPointerLeave={() => setOn(null)}
      onKeyDown={keys} onBlur={() => setOn(null)} data-testid="radio-audience-line">
      {width > 0 ? (
        <svg width={width} height={height} className="block" aria-hidden>
          <Axis ticks={ticks} top={top} width={width} height={height} />
          {marks.map((x) => <text key={x} x={LEFT + (x / span) * plotW} y={height - 6} className="fill-[var(--muted)] text-[11px]">{label(x)}</text>)}
          {statsRuns(series).map((run) => {
            const line = run.map((p, i) => `${i ? "L" : "M"}${px(p.x).toFixed(1)},${py(p.data.average).toFixed(1)}`).join("");
            const first = run[0]!;
            const last = run[run.length - 1]!;
            // Time on its own, with nothing counted around it, is a dot: a line needs two ends.
            if (run.length === 1) return <circle key={first.x} cx={px(first.x)} cy={py(first.data.average)} r="4" fill={INK} />;
            return (
              <g key={first.x}>
                <path d={`${line}L${px(last.x).toFixed(1)},${py(0)}L${px(first.x).toFixed(1)},${py(0)}Z`} fill={INK} fillOpacity="0.1" />
                <path d={line} fill="none" stroke={INK} strokeWidth="2" strokeLinejoin="round" strokeLinecap="round" />
              </g>
            );
          })}
          {at ? (
            <>
              <line x1={px(at.x)} x2={px(at.x)} y1={TOP} y2={TOP + plotH} stroke="var(--muted)" strokeWidth="1" />
              <circle cx={px(at.x)} cy={py(at.data.average)} r="5" fill={INK} stroke="var(--surface)" strokeWidth="2" />
            </>
          ) : null}
        </svg>
      ) : null}
      {at ? <Tip x={px(at.x)} width={width} title={title(at.data)} a={at.data} /> : null}
    </div>
  );
}

/** The average audience of each hour of the day: when the station is most listened to. */
export function HourColumns({ hours, name }: { hours: readonly RadioAudience[]; name: string }) {
  const { ref, width } = useWidth();
  const [on, setOn] = useState<number | null>(null);
  const height = 180;
  const ticks = axisTicks(Math.max(0, ...hours.map((h) => h.average)));
  const top = ticks[ticks.length - 1]!;
  const plotW = Math.max(1, width - LEFT);
  const plotH = height - TOP - BOTTOM;
  const slot = plotW / 24;
  const bar = Math.min(24, Math.max(3, slot - 2));
  const best = hours.reduce((b, h, i) => (h.average > (hours[b]?.average ?? 0) ? i : b), 0);
  const at = on === null ? undefined : hours[on];
  const middle = (i: number) => LEFT + slot * (i + 0.5);
  const column = (i: number, v: number): ReactNode => {
    const h = (v / top) * plotH;
    if (h <= 0) return null;
    const r = Math.min(4, h, bar / 2);
    const x = middle(i) - bar / 2;
    const y = TOP + plotH - h;
    return <path d={`M${x},${TOP + plotH}V${y + r}q0,${-r} ${r},${-r}h${bar - 2 * r}q${r},0 ${r},${r}V${TOP + plotH}Z`} fill={INK} fillOpacity={on === null || on === i ? 1 : 0.55} />;
  };
  const point = (e: PointerEvent<HTMLDivElement>) => {
    const i = Math.floor((e.clientX - e.currentTarget.getBoundingClientRect().left - LEFT) / slot);
    setOn(i >= 0 && i < 24 ? i : null);
  };
  const keys = (e: KeyboardEvent) => {
    const move = { ArrowLeft: -1, ArrowRight: 1 }[e.key];
    if (e.key === "Escape") setOn(null);
    if (!move) return;
    e.preventDefault();
    setOn((i) => (i === null ? best : Math.max(0, Math.min(23, i + move))));
  };
  const two = (n: number) => String(n % 24).padStart(2, "0");
  return (
    <div ref={ref} className="relative w-full touch-pan-y rounded-xl outline-none focus-visible:ring-2 focus-visible:ring-[var(--focus)]" style={{ height }}
      tabIndex={0} role="group" aria-label={name} onPointerMove={point} onPointerDown={point} onPointerLeave={() => setOn(null)}
      onKeyDown={keys} onBlur={() => setOn(null)} data-testid="radio-audience-hours">
      {width > 0 ? (
        <svg width={width} height={height} className="block" aria-hidden>
          <Axis ticks={ticks} top={top} width={width} height={height} />
          {hours.map((h, i) => <g key={i}>{column(i, h.average)}</g>)}
          {hours.map((_, i) => (i % (width < 480 ? 6 : 3) === 0
            ? <text key={i} x={middle(i)} y={height - 6} textAnchor="middle" className="fill-[var(--muted)] text-[11px] tabular-nums">{two(i)}:00</text> : null))}
        </svg>
      ) : null}
      {at && on !== null ? <Tip x={middle(on)} width={width} title={fmt(A.hourSpan, { from: `${two(on)}:00`, to: `${two(on + 1)}:00` })} a={at} /> : null}
    </div>
  );
}
