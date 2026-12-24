import { useEffect, useRef, useState, type PointerEvent } from "react";
import type { Marks } from "./api";
import { MARKS, columnsOf, marksAt, moveMark, type MarkName, type View } from "./marks";
import { boothAuto } from "../i18n/es/boothAuto";

const HEIGHT = 168;
const REACH = 18; // pixels around a mark's line that take it
export const MARK_COLOR: Record<MarkName, string> = { in: "#2fbf71", mix: "#ffc83d", out: "#ff5146" };

interface Props {
  label: string;
  peaks: Uint8Array;
  step: number;
  length: number;
  view: View;
  marks: Marks;
  /** Where it sounds now, in seconds; null when it does not. */
  playhead: number | null;
  onMarks: (m: Marks) => void;
  onListen: (at: number) => void;
}

/** A track's waveform with its marks, which are dragged on it; a touch anywhere else listens from there. */
export function Waveform({ label, peaks, step, length, view, marks, playhead, onMarks, onListen }: Props) {
  const canvas = useRef<HTMLCanvasElement>(null);
  const [width, setWidth] = useState(0);
  // The mark being dragged. Two at the same place: the way it moves says which one.
  const drag = useRef<{ x: number; names: MarkName[] } | null>(null);

  useEffect(() => {
    const el = canvas.current;
    if (!el) return;
    const o = new ResizeObserver(() => setWidth(el.clientWidth));
    o.observe(el);
    return () => o.disconnect();
  }, []);

  useEffect(() => {
    if (canvas.current && width) draw(canvas.current, width, { peaks, step, view, marks, playhead });
  }, [width, peaks, step, view, marks, playhead]);

  const x = (e: PointerEvent) => e.clientX - e.currentTarget.getBoundingClientRect().left;
  const time = (px: number) => view.from + (Math.min(width, Math.max(0, px)) / width) * (view.to - view.from);
  const down = (e: PointerEvent<HTMLCanvasElement>) => {
    if (e.button !== 0 || !width) return;
    const names = marksAt(marks, view, width, x(e), REACH);
    if (!names.length) return onListen(time(x(e)));
    e.currentTarget.setPointerCapture(e.pointerId);
    drag.current = { x: x(e), names };
  };
  const move = (e: PointerEvent<HTMLCanvasElement>) => {
    const d = drag.current;
    if (!d) {
      e.currentTarget.style.cursor = marksAt(marks, view, width, x(e), REACH).length ? "ew-resize" : "pointer";
      return;
    }
    const by = x(e) - d.x;
    if (d.names.length > 1) {
      if (Math.abs(by) < 2) return;
      d.names = [(by < 0 ? d.names.find((n) => n !== "out") : d.names.find((n) => n !== "mix")) ?? "mix"];
    }
    const name = d.names[0];
    if (name) onMarks(moveMark(marks, name, time(x(e)), length));
  };
  const up = () => { drag.current = null; };
  return (
    <canvas
      ref={canvas} role="img" aria-label={label} data-testid="booth-marks-wave"
      className="block w-full touch-pan-y rounded-xl bg-[var(--surface-secondary)]" style={{ height: HEIGHT }}
      onPointerDown={down} onPointerMove={move} onPointerUp={up} onPointerCancel={up}
    />
  );
}

type Drawing = Pick<Props, "peaks" | "step" | "view" | "marks" | "playhead">;

function draw(el: HTMLCanvasElement, width: number, d: Drawing) {
  const dpr = window.devicePixelRatio || 1;
  el.width = Math.round(width * dpr);
  el.height = Math.round(HEIGHT * dpr);
  const g = el.getContext("2d");
  if (!g) return;
  g.scale(dpr, dpr);
  const css = getComputedStyle(el);
  const muted = css.getPropertyValue("--muted") || "#888";
  const { marks: m, view } = d;
  const px = (s: number) => ((s - view.from) / (view.to - view.from)) * width;
  const mid = HEIGHT / 2;
  // The wave, as tall as its loudest moment allows, going down from the mix mark to the end as on the air.
  const top = Math.max(1, d.peaks.reduce((a, b) => Math.max(a, b), 0)) / 255;
  const bars = Math.floor(width / 3);
  columnsOf(d.peaks, d.step, view, bars).forEach((v, i) => {
    const at = view.from + ((i + 0.5) / bars) * (view.to - view.from);
    const on = at >= m.in && at <= m.out;
    const fade = on && at > m.mix ? 1 - (at - m.mix) / Math.max(m.out - m.mix, 0.05) : 1;
    const h = Math.max(1, (v / top) * fade * (HEIGHT / 2 - 22));
    g.globalAlpha = on ? 1 : 0.3;
    g.fillStyle = on && at > m.mix ? MARK_COLOR.mix : muted;
    g.fillRect(i * 3, mid - h, 2, h * 2);
  });
  g.globalAlpha = 1;
  g.font = "600 11px system-ui, sans-serif";
  g.textBaseline = "middle";
  for (const name of MARKS) {
    const at = px(m[name]);
    if (at < -1 || at > width + 1) continue;
    const line = Math.min(width - 2, Math.max(0, at - 1));
    g.fillStyle = MARK_COLOR[name];
    g.fillRect(line, 0, 2, HEIGHT);
    // Its flag: the end's goes at the bottom, so it never covers the mix mark's.
    const text = boothAuto.marks[name];
    const w = g.measureText(text).width + 12;
    const left = name === "in" ? line + w > width : line - w >= 0;
    const y = name === "out" ? HEIGHT - 18 : 0;
    g.fillRect(left ? line + 2 - w : line, y, w, 18);
    g.fillStyle = "#101216";
    g.fillText(text, (left ? line + 2 - w : line) + 6, y + 9.5);
  }
  if (d.playhead !== null) {
    g.fillStyle = css.color;
    g.fillRect(px(d.playhead) - 1, 0, 2, HEIGHT);
  }
}
