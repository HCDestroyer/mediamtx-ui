import { lastValue, niceCeil, seriesPath } from "../core/agent/nodeMetrics";

export interface ChartSeries {
  label: string;
  /** Shown in the legend instead of the label when space is short, for example "↓"; the label stays for screen readers. */
  short?: string;
  /** CSS color, for example `var(--accent)`. */
  color: string;
  values: readonly (number | undefined)[];
}

interface Props {
  title: string;
  times: readonly number[];
  series: readonly ChartSeries[];
  /** Shared time window, unix seconds. */
  range: readonly [number, number];
  format: (v: number) => string;
  /** Fixed top of the axis (100 for percentages); otherwise a round number above the largest value. */
  yMax?: number;
  /** Seconds between points beyond which the line breaks. */
  maxGap?: number;
  /** Shown instead of the chart when no series has a value. */
  empty: string;
  /** Labels of the time axis: its left end and "now". */
  startLabel: string;
  endLabel: string;
}

const W = 300;
const H = 80;

/** Line chart of a few series over time, in plain SVG: no chart library, it scales to its container. */
export function MetricChart({ title, times, series, range, format, yMax, maxGap, empty, startLabel, endLabel }: Props) {
  const all = series.flatMap((s) => s.values.filter((v): v is number => v !== undefined && Number.isFinite(v)));
  // A little headroom so the axis label does not sit on the line.
  const top = yMax ?? niceCeil(1.1 * Math.max(0, ...all));
  const legend = series.map((s) => ({ ...s, last: lastValue(s.values) }));
  const summary = `${title}: ${legend.map((s) => `${s.label} ${s.last === undefined ? "—" : format(s.last)}`).join(", ")}`;
  return (
    <figure className="flex min-w-0 flex-col gap-1" data-testid="metric-chart">
      <figcaption className="flex flex-col text-xs">
        <span className="truncate font-medium" title={title}>{title}</span>
        <span className="flex flex-wrap gap-x-3 tabular-nums text-[var(--muted)]">
          {legend.map((s) => (
            <span key={s.label} className="inline-flex items-center gap-1">
              <span aria-hidden className="inline-block h-0.5 w-3 rounded" style={{ background: s.color }} />
              {series.length > 1 ? <span title={s.label}>{s.short ?? s.label}</span> : null}
              <span className="text-[var(--foreground)]">{s.last === undefined ? "—" : format(s.last)}</span>
            </span>
          ))}
        </span>
      </figcaption>
      {all.length === 0 ? (
        <div className="flex h-20 items-center justify-center rounded-lg bg-[var(--surface-secondary)] text-xs text-[var(--muted)]">{empty}</div>
      ) : (
        <div className="relative">
          <svg viewBox={`0 0 ${W} ${H}`} preserveAspectRatio="none" className="h-20 w-full overflow-visible" role="img" aria-label={summary}>
            {[0, 0.5, 1].map((f) => (
              <line key={f} x1="0" x2={W} y1={H * f} y2={H * f} stroke="var(--border)" strokeWidth="1" vectorEffect="non-scaling-stroke" strokeDasharray={f === 1 ? undefined : "3 3"} />
            ))}
            {series.map((s) => (
              <path
                key={s.label}
                d={seriesPath(times, s.values, { width: W, height: H }, range, top, maxGap)}
                fill="none"
                stroke={s.color}
                strokeWidth="1.6"
                strokeLinejoin="round"
                strokeLinecap="round"
                vectorEffect="non-scaling-stroke"
              />
            ))}
          </svg>
          <span className="pointer-events-none absolute left-1 top-0 text-[10px] tabular-nums text-[var(--muted)]">{format(top)}</span>
        </div>
      )}
      <div className="flex justify-between text-[10px] text-[var(--muted)]">
        <span>{startLabel}</span>
        <span>{endLabel}</span>
      </div>
    </figure>
  );
}
