// Helpers for the landing's Remotion compositions. Every composition loops: anything that moves is periodic in a
// period that divides the composition's length, so the last frame flows into the first.

export const TAU = Math.PI * 2;
export const FONT = "ui-sans-serif, system-ui, -apple-system, 'Segoe UI', Roboto, sans-serif";

export interface MotionProps {
  accent: string;
  [key: string]: unknown;
}

/** 0..1 through a period. */
export const phase = (frame: number, period: number, offset = 0) => (((frame / period + offset) % 1) + 1) % 1;

/** 0..1 smooth wave. */
export const wave = (frame: number, period: number, offset = 0) => 0.5 + 0.5 * Math.sin(TAU * (frame / period + offset));

/** #rrggbb with an alpha, as rgba(). */
export function alpha(hex: string, a: number): string {
  const m = /^#?([0-9a-f]{2})([0-9a-f]{2})([0-9a-f]{2})$/i.exec(hex.trim());
  if (!m) return `rgba(163,230,53,${a})`;
  return `rgba(${parseInt(m[1]!, 16)},${parseInt(m[2]!, 16)},${parseInt(m[3]!, 16)},${a})`;
}

export interface Pt {
  x: number;
  y: number;
}

/** A point of a cubic Bézier curve. */
export function bezier(p0: Pt, p1: Pt, p2: Pt, p3: Pt, t: number): Pt {
  const u = 1 - t;
  const a = u * u * u, b = 3 * u * u * t, c = 3 * u * t * t, d = t * t * t;
  return { x: a * p0.x + b * p1.x + c * p2.x + d * p3.x, y: a * p0.y + b * p1.y + c * p2.y + d * p3.y };
}

/** The SVG path of a horizontal S curve between two points, and its control points. */
export function sCurve(from: Pt, to: Pt): { d: string; c: [Pt, Pt, Pt, Pt] } {
  const mx = (from.x + to.x) / 2;
  const c1 = { x: mx, y: from.y };
  const c2 = { x: mx, y: to.y };
  return { d: `M${from.x},${from.y} C${c1.x},${c1.y} ${c2.x},${c2.y} ${to.x},${to.y}`, c: [from, c1, c2, to] };
}

/** Ease in and out over 0..1, clamped. */
export function ease(t: number): number {
  const x = Math.min(Math.max(t, 0), 1);
  return x < 0.5 ? 4 * x * x * x : 1 - Math.pow(-2 * x + 2, 3) / 2;
}

/** How visible something is that shows from `start` for `len` frames, fading `fade` frames at each end. */
export function window01(frame: number, start: number, len: number, fade = 8): number {
  const t = frame - start;
  if (t < 0 || t > len) return 0;
  return Math.min(1, t / fade, (len - t) / fade);
}

/** A number with thin-space thousands, the way the landing writes them. */
export const groupNum = (n: number) => Math.round(n).toString().replace(/\B(?=(\d{3})+(?!\d))/g, " ");
