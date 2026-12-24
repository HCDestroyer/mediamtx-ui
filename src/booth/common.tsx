import { useCallback, useEffect, useState } from "react";
import { booth as B } from "../i18n/es/booth";
import { fmt } from "../i18n/es";
import { BoothError, type OutputStatus } from "./api";

export { B, fmt };

/** Loads data and reloads it every `every` ms (0: once); `reload` asks again now. `load` must be stable (one of
 * api's calls). */
export function usePoll<V>(load: () => Promise<V>, every: number): { data: V | null; error: unknown; reload: () => void } {
  const [data, setData] = useState<V | null>(null);
  const [error, setError] = useState<unknown>(null);
  const run = useCallback(() => {
    load().then((v) => { setData(v); setError(null); }, setError);
  }, [load]);
  useEffect(() => {
    run();
    if (!every) return;
    // Nobody looks at a hidden window or tab: it asks again when it is back.
    const t = setInterval(() => { if (!document.hidden && !window.__cabinaHidden) run(); }, every);
    return () => clearInterval(t);
  }, [run, every]);
  return { data, error, reload: run };
}

/** A message for what the program answered, in the interface's words where it is a known one. */
export function errorText(e: unknown): string {
  const raw = e instanceof BoothError || e instanceof Error ? e.message : String(e ?? "");
  return engineError(raw) || B.failed;
}

/** The engine's errors (in English) in the interface's words; anything else as it came. */
export function engineError(raw: string): string {
  const m = raw.toLowerCase();
  const E = B.errors;
  if (m.includes("ffmpeg is missing")) return E.ffmpeg;
  if (m.includes("speed test failed") || m.includes("got nothing of the test")) return E.speed;
  if (m.includes("already has a source")) return E.busy;
  if (m.includes("too many wrong")) return E.tooMany;
  if (m.includes("no such station")) return E.station;
  if (m.includes("password") && !m.includes("stream id")) return E.password;
  if (m.includes("srt server refused")) return E.srtRefused;
  if (m.includes("connection refused") || m.includes("actively refused")) return E.refused;
  if (m.includes("timeout") || m.includes("i/o timeout")) return E.timeout;
  if (m.includes("no such host") || m.includes("lookup")) return E.dns;
  if (m.includes("input is not working")) return E.input;
  return raw;
}

export type Tone = "default" | "success" | "warning" | "danger" | "accent";

export function outputState(o: OutputStatus, disabled: boolean): { label: string; tone: Tone } {
  if (disabled) return { label: B.state.disabled, tone: "default" };
  switch (o.state) {
    case "on air": return { label: B.state["on air"], tone: "success" };
    case "connecting": return { label: B.state.connecting, tone: "accent" };
    case "retrying": return { label: B.state.retrying, tone: "warning" };
    default: return { label: B.state.off, tone: "default" };
  }
}

export function clock(iso?: string): string {
  return iso ? new Date(iso).toLocaleTimeString("es", { hour: "2-digit", minute: "2-digit", second: "2-digit" }) : "";
}

export function num(n: number, digits = 0): string {
  return n.toLocaleString("es", { minimumFractionDigits: digits, maximumFractionDigits: digits });
}
