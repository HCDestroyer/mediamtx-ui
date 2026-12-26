import { ADDRESS_KINDS, type AddressKind, type AddressOption } from "./addressHelp";

/**
 * Reads and writes the `#options` of an input or output address, the way the agent does (agent/internal/addr):
 * everything after the first `#`, split on `&`, each `key` or `key=value`. The base (before `#`, including an SRT
 * `?query`) is never touched, and options the window does not know are written back as they were, in place.
 */

/** One option as written. `value` is null for a bare key (`#no_sync`). */
export interface RawOption {
  key: string;
  value: string | null;
}

export interface SplitAddress {
  base: string;
  options: RawOption[];
}

export function splitAddress(url: string): SplitAddress {
  const at = url.indexOf("#");
  if (at < 0) return { base: url, options: [] };
  const base = url.slice(0, at);
  const options = url
    .slice(at + 1)
    .split("&")
    .filter((pair) => pair !== "")
    .map((pair): RawOption => {
      const eq = pair.indexOf("=");
      return eq < 0 ? { key: pair, value: null } : { key: pair.slice(0, eq), value: pair.slice(eq + 1) };
    });
  return { base, options };
}

export function joinAddress(base: string, options: RawOption[]): string {
  if (options.length === 0) return base;
  return `${base}#${options.map((o) => (o.value === null ? o.key : `${o.key}=${o.value}`)).join("&")}`;
}

/**
 * Applies the window's values to an address. `values` holds every option the window shows: a string (written as
 * `key=value`), null (a bare key), or undefined (removed). Options already in the address keep their position;
 * new ones go at the end in the window's order. Options not in `values` (unknown to the window) are kept as they were.
 */
export function applyOptions(url: string, values: Record<string, string | null | undefined>): string {
  const { base, options } = splitAddress(url);
  const out: RawOption[] = [];
  const seen = new Set<string>();
  for (const o of options) {
    if (!(o.key in values)) {
      out.push(o);
      continue;
    }
    if (seen.has(o.key)) continue; // a repeated key: the agent keeps the last one, the window writes it once
    seen.add(o.key);
    const v = values[o.key];
    if (v !== undefined) out.push({ key: o.key, value: v });
  }
  for (const [key, v] of Object.entries(values)) {
    if (!seen.has(key) && v !== undefined) out.push({ key, value: v });
  }
  return joinAddress(base, out);
}

/** The value of each option as the agent would read it (the last one wins when a key is repeated). */
export function readOptions(url: string): Record<string, string | null> {
  const found: Record<string, string | null> = {};
  for (const o of splitAddress(url).options) found[o.key] = o.value;
  return found;
}

export type AddressSide = "input" | "output";

const KIND_BY_SCHEME: Record<string, string | ((rest: string, side: AddressSide) => string | null)> = {
  udp: (_, side) => (side === "input" ? "udp-in" : "udp-out"),
  rtp: (_, side) => (side === "input" ? "udp-in" : "udp-out"),
  srt: "srt",
  srtla: "srtla",
  // Like the agent: an http(s) input whose address mentions .m3u8 is HLS through FFmpeg, anything else MPEG-TS.
  http: (rest, side) => (side === "input" && rest.toLowerCase().includes(".m3u8") ? "hls" : "ts-http"),
  https: (rest, side) => (side === "output" ? null : rest.toLowerCase().includes(".m3u8") ? "hls" : "ts-http"), // the agent serves plain http only
  mediamtx: "mediamtx",
  rtsp: "ffmpeg-protocols",
  rtsps: "ffmpeg-protocols",
  rtmp: "ffmpeg-protocols",
  rtmps: "ffmpeg-protocols",
  dvb: "dvb",
  file: "file",
};

/** The address type an address belongs to on that side, or null when the scheme is not one the agent reads there. */
export function addressKind(url: string, side: AddressSide): AddressKind | null {
  const match = /^([a-z][a-z0-9+.-]*):\/\/([^#]*)/i.exec(url.trim());
  if (!match) return null;
  const pick = KIND_BY_SCHEME[match[1]!.toLowerCase()];
  if (!pick) return null;
  const id = typeof pick === "string" ? pick : pick(match[2]!, side);
  const kind = id ? (ADDRESS_KINDS.find((k) => k.id === id) ?? null) : null;
  if (!kind || (kind.where !== "both" && kind.where !== side)) return null;
  return kind;
}

/** The options the agent reads for this address on that side. */
export function optionsFor(url: string, side: AddressSide): AddressOption[] {
  const kind = addressKind(url, side);
  if (!kind) return [];
  return kind.options.filter((o) => !o.only || o.only === side);
}

/** Why a value cannot be written, as a code the window turns into text; null when it is fine. */
export type OptionProblem = "number" | "range" | "length" | "separator";

export function checkOptionValue(option: AddressOption, value: string | null | undefined): OptionProblem | null {
  if (value === null || value === undefined) return null;
  // & and # would cut the option (and everything after it) when the agent reads the address.
  if (/[&#]/.test(value)) return "separator";
  if (option.control.type === "number") {
    if (!/^-?\d+$/.test(value)) return "number";
    const n = Number(value);
    if (n < option.control.min || n > option.control.max) return "range";
  }
  if (option.control.type === "text") {
    const { minLength = 0, maxLength = Infinity } = option.control;
    if (value.length < minLength || value.length > maxLength) return "length";
  }
  return null;
}

/**
 * The options written in `values` that make the agent ignore this one (`#no_sync`, `#pace=0`), as they would be
 * written; empty when it is in use.
 */
export function unusedBecause(option: AddressOption, values: Record<string, string | null | undefined>): string[] {
  return (option.unusedWith ?? [])
    .filter((c) => values[c.name] !== undefined && (c.value === undefined || values[c.name] === c.value))
    .map((c) => (c.value === undefined ? c.name : `${c.name}=${c.value}`));
}

/** The tabs of the options window, in order. */
export const OPTION_GROUPS = ["connection", "security", "network", "pacing", "request", "content"] as const;
export type OptionGroup = (typeof OPTION_GROUPS)[number];

const GROUP_OF: Record<string, OptionGroup> = {
  mode: "connection", latency: "connection", timeout: "connection", engine: "connection",
  passphrase: "security", pbkeylen: "security", streamid: "security",
  ttl: "network", pkt: "network", dscp: "network", tos: "network",
  pace: "pacing", no_sync: "pacing", rate: "pacing", delay: "pacing",
  ua: "request", referer: "request", cookies: "request", headers: "request",
  variant: "content", pnr: "content",
};

export const optionGroup = (option: AddressOption): OptionGroup => GROUP_OF[option.name] ?? "content";

/** The options split by tab, without empty tabs. */
export function groupOptions(options: AddressOption[]): Array<{ group: OptionGroup; options: AddressOption[] }> {
  return OPTION_GROUPS.map((group) => ({ group, options: options.filter((o) => optionGroup(o) === group) })).filter((g) => g.options.length > 0);
}
