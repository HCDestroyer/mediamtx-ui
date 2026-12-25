import { useEffect, useRef, useState, type KeyboardEvent, type PointerEvent, type ReactNode } from "react";

// The readable step of the accent: it stands out on the card in light and dark, with any accent.
const INK = "var(--accent-soft-foreground)";
const LEFT = 36;
const BOTTOM = 22;
const TOP = 8;

const num = (v: number) => v.toLocaleString("es", { maximumFractionDigits: v >= 10 ? 0 : 1 });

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

/** Up to five round values from 0 to above the largest one. */
export function ticksFor(max: number, whole = false): number[] {
  const least = whole ? 1 : 0.1;
  let step = least;
  for (let unit = least; max > step * 4; unit *= 10) step = [unit, 2 * unit, 5 * unit].find((s) => max <= s * 4) ?? 10 * unit;
  return Array.from({ length: Math.max(1, Math.ceil(max / step - 1e-9)) + 1 }, (_, i) => Math.round(i * step * 10) / 10);
}

function Axis({ ticks, width, height }: { ticks: number[]; width: number; height: number }) {
  const top = ticks[ticks.length - 1]!;
  return ticks.map((v) => {
    const y = TOP + (height - TOP - BOTTOM) * (1 - v / top);
    return (
      <g key={v}>
        <line x1={LEFT} x2={width} y1={y} y2={y} stroke="var(--border)" strokeWidth="1" />
        <text x={LEFT - 6} y={y + 4} textAnchor="end" className="fill-[var(--muted)] text-[11px] tabular-nums">{num(v)}</text>
      </g>
    );
  });
}

function Tip({ x, width, title, value }: { x: number; width: number; title: string; value: string }) {
  return (
    <div role="status" className="pointer-events-none absolute top-0 z-10 w-max max-w-48 rounded-xl border border-[var(--border)] bg-[var(--surface)] px-3 py-2 text-xs shadow-lg"
      style={x > width / 2 ? { right: width - x + 10 } : { left: x + 10 }}>
      <p className="text-[var(--muted)]">{title}</p>
      <p><b className="text-sm">{value}</b></p>
    </div>
  );
}

interface Item { x: number; v: number; title: string }

/** Reading a chart by pointing at it, or with the arrow keys. */
function Frame({ name, height, items, xOf, value, whole, children, marks }: {
  name: string; height: number; items: readonly Item[]; whole?: boolean;
  xOf: (i: number, plot: number) => number; value: (v: number) => string;
  children: (g: { width: number; plotH: number; top: number; at: (i: number) => number; on: number | null }) => ReactNode;
  marks: (width: number) => { i: number; text: string }[];
}) {
  const { ref, width } = useWidth();
  const [on, setOn] = useState<number | null>(null);
  const ticks = ticksFor(Math.max(0, ...items.map((p) => p.v)), whole);
  const plot = Math.max(1, width - LEFT - 8);
  const at = (i: number) => LEFT + xOf(i, plot);
  const point = (e: PointerEvent<HTMLDivElement>) => {
    const x = e.clientX - e.currentTarget.getBoundingClientRect().left;
    let best = 0;
    items.forEach((_, i) => { if (Math.abs(at(i) - x) < Math.abs(at(best) - x)) best = i; });
    setOn(items.length ? best : null);
  };
  const keys = (e: KeyboardEvent) => {
    const move = { ArrowLeft: -1, ArrowRight: 1 }[e.key];
    if (e.key === "Escape") setOn(null);
    if (!move || !items.length) return;
    e.preventDefault();
    setOn((i) => Math.max(0, Math.min(items.length - 1, (i ?? items.length - 1) + (i === null ? 0 : move))));
  };
  const seen = on === null ? null : Math.min(on, items.length - 1);
  return (
    <div ref={ref} className="relative w-full touch-pan-y rounded-xl outline-none focus-visible:ring-2 focus-visible:ring-[var(--focus)]" style={{ height }}
      tabIndex={0} role="group" aria-label={name} onPointerMove={point} onPointerDown={point} onPointerLeave={() => setOn(null)} onKeyDown={keys} onBlur={() => setOn(null)}>
      {width > 0 ? (
        <svg width={width} height={height} className="block" aria-hidden>
          <Axis ticks={ticks} width={width} height={height} />
          {children({ width, plotH: height - TOP - BOTTOM, top: ticks[ticks.length - 1]!, at, on: seen })}
          {marks(width).map((m) => (
            <text key={m.i} x={Math.min(width - 16, Math.max(LEFT + 14, at(m.i)))} y={height - 6} textAnchor="middle" className="fill-[var(--muted)] text-[11px] tabular-nums">{m.text}</text>
          ))}
        </svg>
      ) : null}
      {seen !== null && seen >= 0 ? <Tip x={at(seen)} width={width} title={items[seen]!.title} value={value(items[seen]!.v)} /> : null}
    </div>
  );
}

/** One measure over time, as a line. x is in seconds; gap is the silence that breaks the line. */
export function TimeLine({ items, name, value, label, gap, whole, height = 170 }: {
  items: readonly Item[]; name: string; value: (v: number) => string; label: (x: number) => string; gap: number; whole?: boolean; height?: number;
}) {
  const from = items[0]?.x ?? 0;
  const span = Math.max(1, (items[items.length - 1]?.x ?? 1) - from);
  return (
    <Frame name={name} height={height} items={items} value={value} whole={whole} xOf={(i, plot) => ((items[i]!.x - from) / span) * plot}
      marks={(width) => {
        const n = Math.min(items.length, width < 420 ? 3 : 5);
        return n < 2 ? [] : Array.from({ length: n }, (_, k) => Math.round((k * (items.length - 1)) / (n - 1))).map((i) => ({ i, text: label(items[i]!.x) }));
      }}>
      {({ plotH, top, at, on }) => {
        const y = (v: number) => TOP + plotH * (1 - v / top);
        const d = items.map((p, i) => `${i === 0 || p.x - items[i - 1]!.x > gap ? "M" : "L"}${at(i).toFixed(1)},${y(p.v).toFixed(1)}`).join("");
        return (
          <>
            <path d={d} fill="none" stroke={INK} strokeWidth="2" strokeLinejoin="round" strokeLinecap="round" />
            {on !== null ? (
              <>
                <line x1={at(on)} x2={at(on)} y1={TOP} y2={TOP + plotH} stroke="var(--muted)" strokeWidth="1" />
                <circle cx={at(on)} cy={y(items[on]!.v)} r="5" fill={INK} stroke="var(--surface)" strokeWidth="2" />
              </>
            ) : null}
          </>
        );
      }}
    </Frame>
  );
}

/** One measure per day, as columns. */
export function DayColumns({ items, name, value, label, height = 180 }: {
  items: readonly Item[]; name: string; value: (v: number) => string; label: (i: number) => string; height?: number;
}) {
  const n = Math.max(1, items.length);
  return (
    <Frame name={name} height={height} items={items} value={value} xOf={(i, plot) => (plot / n) * (i + 0.5)}
      marks={(width) => {
        const every = Math.ceil(n / (width < 480 ? 4 : 8));
        return items.map((_, i) => i).filter((i) => i % every === 0).map((i) => ({ i, text: label(i) }));
      }}>
      {({ width, plotH, top, at, on }) => {
        const bar = Math.min(24, Math.max(2, (width - LEFT - 8) / n - 2));
        return items.map((p, i) => {
          const h = (p.v / top) * plotH;
          if (h <= 0) return null;
          const r = Math.min(4, h, bar / 2);
          return <path key={p.x} d={`M${at(i) - bar / 2},${TOP + plotH}v${-(h - r)}q0,${-r} ${r},${-r}h${bar - 2 * r}q${r},0 ${r},${r}v${h - r}Z`} fill={INK} fillOpacity={on === null || on === i ? 1 : 0.55} />;
        });
      }}
    </Frame>
  );
}
