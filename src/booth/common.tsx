import { createContext, useCallback, useContext, useEffect, useRef, useState } from "react";
import { booth as B } from "../i18n/es/booth";
import { fmt } from "../i18n/es";
import { boothLists } from "../i18n/es/boothLists";
import { boothAuto } from "../i18n/es/boothAuto";
import { BoothError, type BoothState, type OutputStatus } from "./api";

export { B, fmt };

/** Whether this is a phone of the remote control: what is done on the computer is not shown. */
export const OnPhone = createContext(false);
export const useOnPhone = () => useContext(OnPhone);
/** Takes the person to another page, on one of its tabs: where what is missing here is made. */
export const GoTo = createContext<(page: keyof typeof B.nav, tab?: string) => void>(() => undefined);
/** Files are saved from a browser or the computer's window, not from the app for phones. */
export const useCanSave = () => !useContext(OnPhone) && !window.cabinaApp;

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

/** Whether the booth stopped answering: seconds pass, with the screen in sight, and nothing new comes. */
export function useSilence(news: unknown, seconds: number): boolean {
  const waited = useRef(0);
  const [silent, setSilent] = useState(false);
  useEffect(() => {
    waited.current = 0;
    setSilent(false);
  }, [news]);
  useEffect(() => {
    const t = setInterval(() => {
      waited.current = document.hidden ? 0 : waited.current + 1;
      if (waited.current >= seconds) setSilent(true);
    }, 1000);
    return () => clearInterval(t);
  }, [seconds]);
  return silent;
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
  const auto = autoError(raw, m);
  if (auto) return auto;
  if (m.includes("ffmpeg is missing")) return E.ffmpeg;
  if (m.includes("no output to go on the air")) return B.onAir.needsOutput;
  if (m.includes("installer came damaged")) return B.update.damaged;
  if (m.includes("speed test failed") || m.includes("got nothing of the test")) return E.speed;
  if (m.includes("already has a source")) return E.busy;
  if (m.includes("too many wrong")) return E.tooMany;
  if (m.includes("too many people signing in")) return E.queue;
  if (m.includes("title file of a cloud booth")) return E.titleFile;
  if (m.includes("no such station")) return E.station;
  if (m.includes("password") && !m.includes("stream id")) return E.password;
  if (m.includes("srt server refused")) return E.srtRefused;
  if (m.includes("connection refused") || m.includes("actively refused")) return E.refused;
  if (m.includes("timeout") || m.includes("i/o timeout")) return E.timeout;
  if (m.includes("no such host") || m.includes("lookup")) return E.dns;
  if (m.includes("input is not working")) return E.input;
  return raw;
}

/** The errors of the automation's lists, events and advertising; "" for any other. */
function autoError(raw: string, m: string): string {
  const E = boothLists.errors;
  const at = /^no (file|folder) at (.*)$/.exec(raw);
  if (at) return fmt(at[1] === "file" ? E.noFile : E.noFolder, { path: at[2] ?? "" });
  if (m.startsWith("no audio file ffmpeg")) return E.noTrack;
  if (m.includes("needs its advertiser")) return E.advertiser;
  if (m.includes("last day is before") || m.includes("goes from a day to a later")) return E.datesOrder;
  if (m.includes("the dates are")) return E.dates;
  if (m.includes("no spots for today")) return E.noSpots;
  if (m.includes("plays this list")) return E.listUsed;
  if (m.includes("list needs a name")) return E.listName;
  if (m.includes("list has no files")) return E.listEmpty;
  if (m.includes("no such list")) return E.noList;
  if (m.includes("that category exists")) return boothAuto.categories.errors.exists;
  if (m.includes("category needs a name")) return boothAuto.categories.errors.name;
  if (m.includes("no such category")) return boothAuto.categories.errors.gone;
  if (m.includes("too many categories")) return boothAuto.categories.errors.many;
  if (m.includes("saved station needs a name")) return boothAuto.relay.errors.name;
  if (m.includes("address is already saved")) return boothAuto.relay.errors.twice;
  if (m.includes("saved station is gone")) return boothAuto.relay.errors.gone;
  if (m.includes("list is an m3u")) return E.listKind;
  if (m.includes("the time is hh:mm")) return E.time;
  return "";
}

export type Tone = "default" | "success" | "warning" | "danger" | "accent";

/** Where the booth is: put on the air it still has to reach a server, and may lose it. `up` of `all` outputs are taking it. */
export type AirState = { is: "off" | "connecting" | "lost" | "live"; up: number; all: number };

export function airState(st: Pick<BoothState, "onAir" | "status"> | null | undefined): AirState {
  if (!st?.onAir) return { is: "off", up: 0, all: 0 };
  const outs = (st.status.outputs ?? []).filter((o) => o.state !== "off");
  const up = outs.filter((o) => o.state === "on air").length;
  const is = up ? "live" : outs.length && outs.every((o) => o.state === "connecting" && !o.error) ? "connecting" : "lost";
  return { is, up, all: outs.length };
}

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
