/** Helpers for the consumption charts of the main node and its sites (GET /api/v1/tunnels/metrics). */
import type { NodeMetrics, NodeMetricsPoint } from "./types";

export interface ChartBox {
  width: number;
  height: number;
}

/**
 * SVG path of one series. Points without a value, or further apart than `maxGap` seconds (the node stopped
 * reporting, the agent restarted), break the line instead of joining across the hole. Values above yMax are drawn
 * at the top edge.
 */
export function seriesPath(
  times: readonly number[],
  values: readonly (number | undefined)[],
  box: ChartBox,
  range: readonly [number, number],
  yMax: number,
  maxGap = Infinity,
): string {
  const [t0, t1] = range;
  const span = t1 - t0 || 1;
  const top = yMax > 0 ? yMax : 1;
  const segments: string[][] = [];
  let prevT: number | null = null;
  for (let i = 0; i < times.length; i++) {
    const v = values[i];
    const t = times[i]!;
    if (v === undefined || !Number.isFinite(v)) {
      prevT = null;
      continue;
    }
    const x = ((t - t0) / span) * box.width;
    const y = box.height - (Math.min(Math.max(v, 0), top) / top) * box.height;
    if (prevT === null || t - prevT > maxGap) segments.push([]);
    segments[segments.length - 1]!.push(`${x.toFixed(1)},${y.toFixed(1)}`);
    prevT = t;
  }
  // A lone point would draw nothing: a tiny step with round caps shows it as a dot.
  return segments.map((seg) => `M${seg[0]}${seg.length === 1 ? "l0.1,0" : seg.slice(1).map((p) => `L${p}`).join("")}`).join("");
}

/** The smallest 1, 2 or 5 × 10ⁿ at or above v: a round top for an axis. 0 and below give 1. */
export function niceCeil(v: number): number {
  if (!(v > 0)) return 1;
  const exp = Math.floor(Math.log10(v));
  const base = 10 ** exp;
  for (const m of [1, 2, 5, 10]) {
    if (v <= m * base * (1 + 1e-9)) return m * base;
  }
  return 10 * base;
}

/** Bits per second in the unit that keeps the number short: "850 kbps", "12.3 Mbps", "1.2 Gbps". */
export function bpsLabel(bps: number): string {
  const units: [number, string][] = [[1e9, "Gbps"], [1e6, "Mbps"], [1e3, "kbps"]];
  for (const [size, unit] of units) {
    if (bps >= size) {
      const v = bps / size;
      return `${v >= 100 ? Math.round(v) : v.toFixed(1)} ${unit}`;
    }
  }
  return `${Math.round(Math.max(0, bps))} bps`;
}

/** The last value a series had, or undefined when it never had one. */
export function lastValue(values: readonly (number | undefined)[]): number | undefined {
  for (let i = values.length - 1; i >= 0; i--) {
    if (values[i] !== undefined) return values[i];
  }
  return undefined;
}

export type NetSource = "host" | "tunnel" | "none";

export interface NodeSeries {
  times: number[];
  cpu: (number | undefined)[];
  mem: (number | undefined)[];
  rx: (number | undefined)[];
  tx: (number | undefined)[];
  /**
   * Where the network series comes from: the node's own interfaces when it reports them, otherwise the WireGuard
   * traffic the main node measures (a MikroTik, a Linux box or an older agent), otherwise nothing.
   */
  net: NetSource;
  /** Whether the machine figures (CPU, memory) exist at any point. */
  hasHost: boolean;
}

const pick = (points: readonly NodeMetricsPoint[], key: keyof NodeMetricsPoint) => points.map((p) => p[key]);

/** Splits a node's points into the series the charts draw. */
export function nodeSeries(node: Pick<NodeMetrics, "points">): NodeSeries {
  const points = node.points ?? [];
  const has = (key: keyof NodeMetricsPoint) => points.some((p) => p[key] !== undefined);
  const net: NetSource = has("rxBps") || has("txBps") ? "host" : has("tunRxBps") || has("tunTxBps") ? "tunnel" : "none";
  return {
    times: points.map((p) => p.t),
    cpu: pick(points, "cpu"),
    mem: pick(points, "mem"),
    rx: pick(points, net === "tunnel" ? "tunRxBps" : "rxBps"),
    tx: pick(points, net === "tunnel" ? "tunTxBps" : "txBps"),
    net,
    hasHost: has("cpu") || has("mem"),
  };
}

/** The time window the charts share: the last `windowSec` up to the newest point (or now). */
export function chartRange(nodes: readonly Pick<NodeMetrics, "points">[], windowSec: number, nowSec: number): [number, number] {
  let end = 0;
  for (const n of nodes) {
    const last = n.points?.[n.points.length - 1];
    if (last && last.t > end) end = last.t;
  }
  if (!end) end = nowSec;
  return [end - windowSec, end];
}
