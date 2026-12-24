// The marks editor's arithmetic: times as people write them, what a mark may be, and the waveform's columns.
import type { Marks, Track } from "./api";

export type MarkName = "in" | "mix" | "out";
export const MARKS: MarkName[] = ["in", "mix", "out"];

/** The least a track plays before the next one, and the longest fade: the booth's own limits. */
const MIN_PLAY = 1;
const MAX_FADE = 30;
export const MAX_TRIM = 12;

/** The seconds of the track on screen. */
export interface View { from: number; to: number }
export type ViewName = "all" | "start" | "end";

const round = (s: number) => Math.round(s * 100) / 100;

/** The marks a track has now: by hand, or as measured. */
export function marksOf(t: Track, length: number): Marks {
  if (t.marks) return { ...t.marks, trim: t.marks.trim ?? 0 };
  if (t.analyzed && (t.cueOut ?? 0) > (t.cueIn ?? 0)) return { in: t.cueIn ?? 0, mix: t.mix ?? 0, out: t.cueOut ?? 0, trim: 0 };
  return { in: 0, mix: round(length), out: round(length), trim: 0 };
}

/** The marks with one of them moved to `at`, as far as the others let it. */
export function moveMark(m: Marks, name: MarkName, at: number, length: number): Marks {
  const limits: Record<MarkName, [number, number]> = {
    in: [0, m.mix - MIN_PLAY],
    mix: [Math.max(m.in + MIN_PLAY, m.out - MAX_FADE), m.out],
    out: [m.mix, Math.min(length, m.mix + MAX_FADE)],
  };
  const [low, high] = limits[name];
  if (high < low) return m;
  return { ...m, [name]: round(Math.min(high, Math.max(low, at))) };
}

/** 205.4 → «3:25,40». */
export function timeText(s: number): string {
  const c = Math.round(Math.max(0, s) * 100);
  const sec = Math.floor(c / 100) % 60;
  return `${Math.floor(c / 6000)}:${String(sec).padStart(2, "0")},${String(c % 100).padStart(2, "0")}`;
}

/** «3:25,4», «3:25.4» or «205,4» → seconds; null when it is not a time. */
export function parseTime(text: string): number | null {
  const m = /^\s*(?:(\d+):)?(\d+(?:[.,]\d*)?)\s*$/.exec(text);
  if (!m) return null;
  const sec = Number((m[2] ?? "").replace(",", "."));
  if (m[1] !== undefined && sec >= 60) return null;
  return Number(m[1] ?? 0) * 60 + sec;
}

/** What a view shows, around the marks as they are when it is chosen. */
export function viewOf(name: ViewName, m: Marks, length: number): View {
  if (name === "all") return { from: 0, to: length };
  const [from, to] = name === "start" ? [m.in - 3, m.in + 9] : [m.mix - 6, m.out + 4];
  const low = Math.max(0, Math.min(from, length - 1));
  return { from: low, to: Math.max(low + 1, Math.min(to, length)) };
}

/** The marks whose lines are within `reach` pixels of x, the nearest first; several at the same place come together. */
export function marksAt(m: Marks, view: View, width: number, x: number, reach: number): MarkName[] {
  const near = MARKS.map((name) => ({ name, d: Math.abs(((m[name] - view.from) / (view.to - view.from)) * width - x) }))
    .filter((k) => k.d <= reach)
    .sort((a, b) => a.d - b.d);
  return near.filter((k) => k.d - (near[0]?.d ?? 0) < 2).map((k) => k.name);
}

/** The highest peak (0 to 1) of each of `columns` columns of the view. */
export function columnsOf(peaks: Uint8Array, step: number, view: View, columns: number): number[] {
  const per = (view.to - view.from) / columns / step;
  const first = view.from / step;
  return Array.from({ length: columns }, (_, c) => {
    const a = Math.floor(first + c * per);
    const b = Math.max(a + 1, Math.ceil(first + (c + 1) * per));
    let top = 0;
    for (let i = a; i < b && i < peaks.length; i++) top = Math.max(top, peaks[i] ?? 0);
    return top / 255;
  });
}

/** The gain a track plays with, in dB, and whether the ceiling (no sample over full scale) held it back. */
export function gainOf(t: Track, trim: number): { db: number; limited: boolean } {
  const want = (t.analyzed ? t.gain ?? 0 : 0) + trim;
  const top = t.analyzed && trim > 0 ? -(t.peak ?? 0) : Infinity;
  return { db: Math.min(want, top), limited: want > top + 0.05 };
}
