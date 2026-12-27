import { isOutputLanguage } from "./languages";
import { isVideoFile } from "./videos";
import type { AgentInputSpec, AgentMapRule, AgentProgram, AgentService, AgentStreamSpec, BackupMode, SlateBackground, StreamKind } from "./types";

/** One PID override of an input: feed `outPid` from the input PID `inPid`, or from the stream with this language / index. */
export interface MapRow {
  outPid: string;
  inPid: string;
  lang: string;
  index: string;
}

/** One input of the form. The advanced fields stay absent until someone opens that section. */
export interface InputRow {
  url: string;
  timeoutSec: string;
  map?: MapRow[];
  /**
   * Language the output announces for an audio PID (key: output PID as text) while this input is on air: "" follows
   * the structure, "none" announces none. Saved as map rules (`outLang`), merged with the PID map's rule of that PID.
   */
  langs?: Record<string, string>;
  liveEnabled?: boolean;
  /** Local date and time as a datetime-local input writes it (YYYY-MM-DDTHH:mm); empty = no limit. */
  liveFrom?: string;
  liveTo?: string;
  liveTakeAfterSec?: string;
  liveHoldSec?: string;
}

export const EMPTY_INPUT: InputRow = { url: "", timeoutSec: "" };
export const MAX_LIVE_HOLD = 3600;
export const MAX_LIVE_TAKE = 30;

/** RFC 3339 (UTC) of a datetime-local value, or "" when it is empty or not a date. */
export function localToIso(local: string): string {
  const d = new Date(local);
  return local.trim() && !Number.isNaN(d.getTime()) ? d.toISOString() : "";
}

/** The datetime-local value (local time) of an RFC 3339 date. */
export function isoToLocal(iso: string | undefined): string {
  const d = iso ? new Date(iso) : null;
  if (!d || Number.isNaN(d.getTime())) return "";
  const p = (n: number) => String(n).padStart(2, "0");
  return `${d.getFullYear()}-${p(d.getMonth() + 1)}-${p(d.getDate())}T${p(d.getHours())}:${p(d.getMinutes())}`;
}

/** String-based model of the service editor; numbers stay text until the form is validated. */
export interface ServiceForm {
  /** Present when editing; empty for a new service (the agent derives it from the name). */
  id: string;
  name: string;
  /** Channel number, empty when none. */
  number: string;
  enabled: boolean;
  inputs: InputRow[];
  backupMode: BackupMode;
  returnDelaySec: string;
  /** Continuity buffer in seconds; empty or 0 turns it off. */
  bufferSec: string;
  serviceId: string;
  pmtPid: string;
  provider: string;
  lcn: string;
  cbrKbps: string;
  /** Let the agent measure the stream and assign the constant bitrate. */
  cbrAuto: boolean;
  /** Pace by the stream's own timestamps; only with a constant rate (cbrKbps or cbrAuto). */
  paceByTimestamps: boolean;
  /** Hide the closed captions of H.264 video. */
  hideCaptions: boolean;
  /** `lang` is the language the stream is looked for by; `outLang` the one the output announces ("" follows the source, "none" none). */
  streams: Array<{ pid: string; kind: StreamKind; lang: string; fallbackAny: boolean; outLang: string }>;
  outputs: Array<{ url: string }>;
  /** Hide the service from HTTP play. */
  noPlay: boolean;
  /** Remove the scrambling with a card server (softcam). */
  descramble: boolean;
  passthrough: boolean;
  /** Fail over to a backup when the active input delivers a broken stream. */
  qualityFailover: boolean;
  /** Card server id for descrambling; empty tries every server. */
  cam: string;
  /** Waiting screen: follow the agent's default, this service's own, or none. */
  slateMode: SlateMode;
  /** Title of the card; empty uses the channel's name. Kept also while following the agent's default. */
  slateTitle: string;
  slateText: string;
  /** "" uses the agent's background, "image" the uploaded picture, else a drawn background. */
  slateBackground: "" | SlateBackground | "image";
  /** Id of an uploaded picture; only used when slateBackground is "image". */
  slateImage: string;
  /** With a picture: show it alone, without the title and the text over it. */
  slateHideText: boolean;
  slateAfterSec: string;
}

export type SlateMode = "inherit" | "on" | "off";
export const SLATE_TEXT_MAX = 60;
export const SLATE_TITLE_MAX = 32;
export const SLATE_AFTER_MIN = 3;
export const SLATE_AFTER_MAX = 300;

/** Ids the agent gives to waiting-screen videos (MP4/MOV are stored as .mp4, transport streams as .mts). */
export const isSlateVideo = (id: string) => /\.(mp4|mts)$/.test(id);

/** What kind of file the user picked for a waiting screen, by its type or, when the browser gives none (a .ts often
 * has none), by its name. The agent decides again from the file's own bytes. Any picture will do, for the panel makes a
 * PNG or a JPEG of it, but a drawing. */
export function slateFileKind(file: { type: string; name: string }): "image" | "video" | null {
  if (file.type.startsWith("image/") && file.type !== "image/svg+xml") return "image";
  if (!file.type || file.type === "application/octet-stream") {
    if (/\.(png|jpe?g)$/i.test(file.name)) return "image";
  }
  return isVideoFile(file) ? "video" : null;
}

/** Whether the waiting screen takes that video as it is; the others are converted first. */
export const slateTakes = (file: { type: string; name: string; size: number }, maxBytes: number) => file.size <= maxBytes
  && (/^video\/(mp4|quicktime|mp2t|vnd\.dlna\.mpeg-tts)$/.test(file.type) || (!/^video\//.test(file.type) && /\.(mp4|m4v|mov|ts|mts)$/i.test(file.name)));

/** The structure the downstream device usually expects: one video and two audio languages. */
export const DEFAULT_STREAMS: ServiceForm["streams"] = [
  { pid: "256", kind: "video", lang: "", fallbackAny: false, outLang: "" },
  { pid: "257", kind: "audio", lang: "spa", fallbackAny: true, outLang: "" },
  { pid: "258", kind: "audio", lang: "eng", fallbackAny: false, outLang: "" },
];

/** Kinds whose language means something (and is offered in the editor). */
export const hasLanguage = (kind: StreamKind): boolean => kind === "audio" || kind === "subtitle";

/** The output structure that copies an input's program: its number, PMT PID, and each stream's PID, kind and language. */
export function structureFromProgram(p: AgentProgram): Pick<ServiceForm, "serviceId" | "pmtPid" | "streams"> {
  let firstAudio = true;
  return {
    serviceId: String(p.number),
    pmtPid: String(p.pmtPid),
    streams: p.streams.map((st) => {
      // The first audio also takes any language, as in the default structure, so a mislabelled track still plays.
      const fallbackAny = st.kind === "audio" && firstAudio;
      if (st.kind === "audio") firstAudio = false;
      return { pid: String(st.pid), kind: st.kind, lang: st.lang ?? "", fallbackAny, outLang: "" };
    }),
  };
}

/** Whether the form's structure already has the input's program number, PMT PID and stream PIDs. */
export function structureMatches(f: Pick<ServiceForm, "serviceId" | "pmtPid" | "streams">, p: AgentProgram): boolean {
  const want = structureFromProgram(p);
  return (
    int(f.serviceId) === p.number &&
    int(f.pmtPid) === p.pmtPid &&
    f.streams.length === want.streams.length &&
    f.streams.every((st, i) => int(st.pid) === p.streams[i]?.pid && st.kind === p.streams[i]?.kind)
  );
}

export const EMPTY_SERVICE_FORM: ServiceForm = {
  id: "",
  name: "",
  number: "",
  enabled: true,
  inputs: [{ ...EMPTY_INPUT }],
  backupMode: "active",
  returnDelaySec: "30",
  bufferSec: "",
  serviceId: "100",
  pmtPid: "4096",
  provider: "",
  lcn: "",
  cbrKbps: "",
  cbrAuto: false,
  paceByTimestamps: false,
  hideCaptions: false,
  streams: DEFAULT_STREAMS.map((s) => ({ ...s })),
  // No output by default: the service can be watched through HTTP play right away.
  outputs: [],
  noPlay: false,
  descramble: false,
  passthrough: false,
  qualityFailover: false,
  cam: "",
  slateMode: "inherit",
  slateTitle: "",
  slateText: "",
  slateBackground: "",
  slateImage: "",
  slateHideText: false,
  slateAfterSec: "",
};

export function serviceToForm(s: AgentService): ServiceForm {
  return {
    id: s.id,
    name: s.name,
    number: s.number ? String(s.number) : "",
    enabled: s.enabled,
    inputs: s.inputs.map(inputToRow),
    backupMode: s.backup.mode,
    returnDelaySec: String(s.backup.returnDelaySec ?? 30),
    bufferSec: s.bufferMs ? String(s.bufferMs / 1000) : "",
    serviceId: String(s.profile.serviceId),
    pmtPid: String(s.profile.pmtPid),
    provider: s.profile.provider ?? "",
    lcn: s.profile.lcn ? String(s.profile.lcn) : "",
    cbrKbps: s.profile.cbrKbps ? String(s.profile.cbrKbps) : "",
    cbrAuto: s.profile.cbrAuto === true,
    paceByTimestamps: s.profile.paceByTimestamps === true,
    hideCaptions: s.profile.hideCaptions === true,
    streams: s.profile.streams.map((st) => ({
      pid: String(st.pid), kind: st.kind, lang: st.lang ?? "", fallbackAny: st.fallbackAny === true, outLang: st.outLang ?? "",
    })),
    outputs: s.outputs.map((o) => ({ url: o.url })),
    noPlay: s.noPlay === true,
    descramble: s.descramble === true,
    passthrough: s.passthrough === true,
    qualityFailover: s.qualityFailover === true,
    cam: s.cam ?? "",
    slateMode: s.slate?.mode ?? "inherit",
    slateTitle: s.slate?.title ?? "",
    slateText: s.slate?.text ?? "",
    slateBackground: s.slate?.image ? "image" : (s.slate?.background ?? ""),
    slateImage: s.slate?.image ?? "",
    slateHideText: !!(s.slate?.image && s.slate.hideText),
    slateAfterSec: s.slate?.afterSec ? String(s.slate.afterSec) : "",
  };
}

function inputToRow(i: AgentInputSpec): InputRow {
  const row: InputRow = { url: i.url, timeoutSec: i.timeoutSec ? String(i.timeoutSec) : "" };
  // A rule that only names the output language is not a PID map row: it belongs to the language list.
  const selecting = (i.map ?? []).filter((r) => r.inPid || r.kind || r.lang || r.index);
  if (selecting.length) {
    row.map = selecting.map((r) => ({ outPid: String(r.outPid), inPid: r.inPid ? String(r.inPid) : "", lang: r.lang ?? "", index: r.index ? String(r.index) : "" }));
  }
  const langs = (i.map ?? []).filter((r) => r.outLang);
  if (langs.length) row.langs = Object.fromEntries(langs.map((r) => [String(r.outPid), r.outLang!]));
  if (i.live) {
    row.liveEnabled = i.live.enabled;
    row.liveFrom = isoToLocal(i.live.from);
    row.liveTo = isoToLocal(i.live.to);
    row.liveTakeAfterSec = i.live.takeAfterSec !== undefined ? String(i.live.takeAfterSec) : "";
    row.liveHoldSec = i.live.holdSec !== undefined ? String(i.live.holdSec) : "";
  }
  return row;
}

/** `langPids` are the output PIDs that can carry a language: a choice for any other PID is dropped. */
function rowToInput(i: InputRow, langPids: Set<number>): AgentInputSpec {
  const langOf = (outPid: number) => {
    const v = (i.langs?.[String(outPid)] ?? "").trim().toLowerCase();
    return v && langPids.has(outPid) ? { outLang: v } : {};
  };
  const rules: AgentMapRule[] = (i.map ?? []).map((r) => ({
    outPid: int(r.outPid),
    ...(r.inPid.trim() ? { inPid: int(r.inPid) } : {}),
    ...(!r.inPid.trim() && r.lang.trim() ? { lang: r.lang.trim().toLowerCase() } : {}),
    ...(!r.inPid.trim() && r.index.trim() && int(r.index) > 0 ? { index: int(r.index) } : {}),
    ...langOf(int(r.outPid)),
  }));
  for (const key of Object.keys(i.langs ?? {})) {
    const outPid = int(key);
    if (!rules.some((r) => r.outPid === outPid) && langOf(outPid).outLang) rules.push({ outPid, ...langOf(outPid) });
  }
  const live = i.liveEnabled
    ? {
        enabled: true,
        ...(localToIso(i.liveFrom ?? "") ? { from: localToIso(i.liveFrom ?? "") } : {}),
        ...(localToIso(i.liveTo ?? "") ? { to: localToIso(i.liveTo ?? "") } : {}),
        ...((i.liveTakeAfterSec ?? "").trim() && int(i.liveTakeAfterSec ?? "") >= 0 ? { takeAfterSec: int(i.liveTakeAfterSec ?? "") } : {}),
        ...((i.liveHoldSec ?? "").trim() && int(i.liveHoldSec ?? "") >= 0 ? { holdSec: int(i.liveHoldSec ?? "") } : {}),
      }
    : undefined;
  return {
    url: i.url.trim(),
    ...(i.timeoutSec.trim() ? { timeoutSec: int(i.timeoutSec) } : {}),
    ...(rules.length ? { map: rules } : {}),
    ...(live ? { live } : {}),
  };
}

const int = (text: string): number => (/^\d+$/.test(text.trim()) ? Number(text.trim()) : NaN);

/**
 * A channel the operator builds with no source: a card:// input and its own waiting screen (a card with a title and a
 * line of text on one of the backgrounds), which is then what it plays, always.
 */
export function cardChannel(name: string, title: string, text: string, background: SlateBackground): Omit<AgentService, "id"> & { id?: string } {
  return formToService({
    ...EMPTY_SERVICE_FORM, name, inputs: [{ url: "card://operador", timeoutSec: "" }],
    slateMode: "on", slateTitle: title.slice(0, SLATE_TITLE_MAX), slateText: text.slice(0, SLATE_TEXT_MAX), slateBackground: background, slateAfterSec: String(SLATE_AFTER_MIN),
  });
}

export function formToService(f: ServiceForm): Omit<AgentService, "id"> & { id?: string } {
  const streams: AgentStreamSpec[] = f.streams.map((s) => ({
    pid: int(s.pid),
    kind: s.kind,
    ...(s.lang.trim() ? { lang: s.lang.trim().toLowerCase() } : {}),
    ...(s.fallbackAny ? { fallbackAny: true } : {}),
    ...(hasLanguage(s.kind) && s.outLang.trim() ? { outLang: s.outLang.trim().toLowerCase() } : {}),
  }));
  // Per-input languages are map rules, which a passthrough service cannot have.
  const langPids = new Set(f.passthrough ? [] : f.streams.filter((s) => hasLanguage(s.kind)).map((s) => int(s.pid)));
  return {
    ...(f.id ? { id: f.id } : {}),
    name: f.name.trim(),
    ...(f.number.trim() ? { number: int(f.number) } : {}),
    enabled: f.enabled,
    inputs: f.inputs.map((i) => rowToInput(i, langPids)),
    backup: { mode: f.backupMode, returnDelaySec: int(f.returnDelaySec) || 30 },
    profile: {
      serviceId: int(f.serviceId),
      pmtPid: int(f.pmtPid),
      name: f.name.trim(),
      ...(f.provider.trim() ? { provider: f.provider.trim() } : {}),
      ...(int(f.lcn) >= 1 ? { lcn: int(f.lcn) } : {}),
      ...(f.cbrAuto ? { cbrAuto: true } : f.cbrKbps.trim() ? { cbrKbps: int(f.cbrKbps) } : {}),
      // The agent accepts it only with a constant rate; without one the switch is locked and nothing is sent.
      ...(f.paceByTimestamps && hasConstantRate(f) ? { paceByTimestamps: true } : {}),
      ...(f.hideCaptions ? { hideCaptions: true } : {}),
      streams,
    },
    outputs: f.outputs.map((o) => ({ url: o.url.trim() })),
    ...(f.noPlay ? { noPlay: true } : {}),
    ...(f.passthrough ? { passthrough: true } : {}),
    ...(f.qualityFailover ? { qualityFailover: true } : {}),
    ...(int(f.bufferSec) >= 1 ? { bufferMs: int(f.bufferSec) * 1000 } : {}),
    ...(f.descramble ? { descramble: true } : {}),
    ...(f.descramble && f.cam ? { cam: f.cam } : {}),
    ...slateOf(f),
  };
}

/** Saved only when it differs from "follow the agent's default", so a service that never touched it stays as it was. */
function slateOf(f: ServiceForm): Pick<AgentService, "slate"> {
  const title = f.slateTitle.trim() ? { title: f.slateTitle.trim() } : {};
  if (f.slateMode === "inherit") return f.slateTitle.trim() ? { slate: title } : {};
  if (f.slateMode === "off") return { slate: { mode: "off" } };
  return {
    slate: {
      mode: "on",
      ...title,
      ...(f.slateText.trim() ? { text: f.slateText.trim() } : {}),
      ...(f.slateBackground === "image" && f.slateImage ? { image: f.slateImage, ...(f.slateHideText ? { hideText: true } : {}) } : {}),
      ...(f.slateBackground !== "image" && f.slateBackground ? { background: f.slateBackground } : {}),
      ...(int(f.slateAfterSec) >= 1 ? { afterSec: int(f.slateAfterSec) } : {}),
    },
  };
}

// ---- validation (mirrors the agent so most mistakes are caught before sending) ----

export type ServiceFormErrorCode =
  | "name-required"
  | "number-invalid"
  | "number-taken"
  | "address-invalid"
  | "input-scheme"
  | "output-scheme"
  | "output-cbr"
  | "timeout-invalid"
  | "service-id-invalid"
  | "pid-invalid"
  | "lcn-invalid"
  | "pid-duplicate"
  | "lang-invalid"
  | "cbr-invalid"
  | "delay-invalid"
  | "buffer-invalid"
  | "slate-text-invalid"
  | "slate-after-invalid"
  | "slate-title-invalid"
  | "slate-image-missing"
  | "map-out-invalid"
  | "map-in-invalid"
  | "map-duplicate"
  | "map-empty"
  | "map-lang-invalid"
  | "map-index-invalid"
  | "map-passthrough"
  | "live-window-invalid"
  | "live-hold-invalid"
  | "live-take-invalid"
  | "streams-required"
  | "inputs-required";

export interface ServiceFormErrors {
  name?: ServiceFormErrorCode;
  number?: ServiceFormErrorCode;
  serviceId?: ServiceFormErrorCode;
  pmtPid?: ServiceFormErrorCode;
  lcn?: ServiceFormErrorCode;
  cbrKbps?: ServiceFormErrorCode;
  returnDelaySec?: ServiceFormErrorCode;
  bufferSec?: ServiceFormErrorCode;
  slateTitle?: ServiceFormErrorCode;
  slateText?: ServiceFormErrorCode;
  slateAfterSec?: ServiceFormErrorCode;
  slate?: ServiceFormErrorCode;
  inputs: Array<{ url?: ServiceFormErrorCode; timeoutSec?: ServiceFormErrorCode; map?: ServiceFormErrorCode; live?: ServiceFormErrorCode }>;
  outputs: Array<{ url?: ServiceFormErrorCode }>;
  streams: Array<{ pid?: ServiceFormErrorCode; lang?: ServiceFormErrorCode; outLang?: ServiceFormErrorCode }>;
  /** Set when a list is empty. */
  general?: ServiceFormErrorCode;
}

/** Moves the row at `from` one place up (-1) or down (+1); out of range leaves the list as it is. */
export function moveRow<T>(rows: readonly T[], from: number, step: -1 | 1): T[] {
  const to = from + step;
  if (from < 0 || from >= rows.length || to < 0 || to >= rows.length) return [...rows];
  const next = [...rows];
  next.splice(to, 0, ...next.splice(from, 1));
  return next;
}

export const MAX_INPUTS = 8;
export const MAX_OUTPUTS = 8;

const INPUT_SCHEMES = ["udp", "rtp", "http", "https", "mediamtx", "rtsp", "rtsps", "rtmp", "rtmps", "srt", "srtla", "file", "dvb", "card"];
const OUTPUT_SCHEMES = ["udp", "rtp", "http", "mediamtx", "rtmp", "rtmps", "srt", "srtla", "rtsp", "rtsps", "file"];

/** Checks `type://address#options`; returns the problem or null. */
/** The service pads to a constant rate (fixed or measured): what pacing by timestamps needs. */
export function hasConstantRate(f: Pick<ServiceForm, "cbrAuto" | "cbrKbps">): boolean {
  return f.cbrAuto || int(f.cbrKbps) >= 1;
}

export function checkAddress(text: string, schemes: readonly string[], kind: "input" | "output"): ServiceFormErrorCode | null {
  const match = /^([a-z][a-z0-9+.-]*):\/\/([^#]+)(#.*)?$/i.exec(text.trim());
  if (!match) return "address-invalid";
  if (!schemes.includes(match[1]!.toLowerCase())) return kind === "input" ? "input-scheme" : "output-scheme";
  if (kind === "output" && /[#&]cbr=/.test(match[3] ?? "")) return "output-cbr";
  return null;
}

const validPid = (n: number) => Number.isInteger(n) && n >= 0x20 && n <= 0x1ffe;

export const MAX_NUMBER = 9999;

/** `taken` maps the channel numbers other services use to their names. */
export function validateServiceForm(f: ServiceForm, taken: Record<number, string> = {}): ServiceFormErrors {
  const errors: ServiceFormErrors = { inputs: [], outputs: [], streams: [] };
  if (!f.name.trim()) errors.name = "name-required";
  if (f.number.trim()) {
    const n = int(f.number);
    if (!(n >= 1 && n <= MAX_NUMBER)) errors.number = "number-invalid";
    else if (taken[n] !== undefined) errors.number = "number-taken";
  }

  if (f.inputs.length === 0) errors.general = "inputs-required";
  f.inputs.forEach((input, i) => {
    const e: ServiceFormErrors["inputs"][number] = {};
    const problem = checkAddress(input.url, INPUT_SCHEMES, "input");
    if (problem) e.url = problem;
    if (input.timeoutSec.trim() && !(int(input.timeoutSec) >= 1)) e.timeoutSec = "timeout-invalid";
    const mapProblem = checkMap(input.map ?? [], f) ?? checkLangs(input.langs ?? {}, f);
    if (mapProblem) e.map = mapProblem;
    const liveProblem = input.liveEnabled ? checkLive(input) : null;
    if (liveProblem) e.live = liveProblem;
    errors.inputs[i] = e;
  });

  f.outputs.forEach((output, i) => {
    const problem = checkAddress(output.url, OUTPUT_SCHEMES, "output");
    errors.outputs[i] = problem ? { url: problem } : {};
  });

  const serviceId = int(f.serviceId);
  if (!(serviceId >= 1 && serviceId <= 65535)) errors.serviceId = "service-id-invalid";
  const pmt = int(f.pmtPid);
  if (!validPid(pmt)) errors.pmtPid = "pid-invalid";
  if (f.lcn.trim() && !(int(f.lcn) >= 1 && int(f.lcn) <= 1023)) errors.lcn = "lcn-invalid";
  if (!f.cbrAuto && f.cbrKbps.trim() && !(int(f.cbrKbps) >= 1)) errors.cbrKbps = "cbr-invalid";
  if (f.bufferSec.trim() && !(int(f.bufferSec) >= 0 && int(f.bufferSec) <= 30)) errors.bufferSec = "buffer-invalid";
  if (f.slateMode !== "off" && ([...f.slateTitle].length > SLATE_TITLE_MAX || /[\u0000-\u001f\u007f]/.test(f.slateTitle))) errors.slateTitle = "slate-title-invalid";
  if (f.slateMode === "on") {
    if ([...f.slateText].length > SLATE_TEXT_MAX || /[\u0000-\u001f\u007f]/.test(f.slateText)) errors.slateText = "slate-text-invalid";
    if (f.slateAfterSec.trim() && !(int(f.slateAfterSec) >= SLATE_AFTER_MIN && int(f.slateAfterSec) <= SLATE_AFTER_MAX)) errors.slateAfterSec = "slate-after-invalid";
    if (f.slateBackground === "image" && !f.slateImage) errors.slate = "slate-image-missing";
  }
  if (f.backupMode === "active" && f.returnDelaySec.trim() && Number.isNaN(int(f.returnDelaySec))) errors.returnDelaySec = "delay-invalid";

  if (f.streams.length === 0 && !f.passthrough) errors.general = errors.general ?? "streams-required";
  const used = new Map<number, number>();
  if (validPid(pmt)) used.set(pmt, -1);
  f.streams.forEach((stream, i) => {
    const e: ServiceFormErrors["streams"][number] = {};
    const pid = int(stream.pid);
    if (!validPid(pid)) e.pid = "pid-invalid";
    else if (used.has(pid)) e.pid = "pid-duplicate";
    else used.set(pid, i);
    if (stream.lang.trim() && !/^[a-zA-Z]{3}$/.test(stream.lang.trim())) e.lang = "lang-invalid";
    if (hasLanguage(stream.kind) && !isOutputLanguage(stream.outLang.trim().toLowerCase())) e.outLang = "lang-invalid";
    errors.streams[i] = e;
  });
  return errors;
}

/** The PID map of one input against the output structure of the form. */
function checkMap(rows: MapRow[], f: ServiceForm): ServiceFormErrorCode | null {
  if (rows.length === 0) return null;
  if (f.passthrough) return "map-passthrough";
  const outs = new Set(f.streams.map((s) => int(s.pid)));
  const seenOut = new Set<number>();
  const seenIn = new Set<number>();
  for (const r of rows) {
    const out = int(r.outPid);
    if (!outs.has(out)) return "map-out-invalid";
    if (seenOut.has(out)) return "map-duplicate";
    seenOut.add(out);
    if (r.inPid.trim()) {
      const inPid = int(r.inPid);
      if (!(inPid >= 0x10 && inPid <= 0x1ffe)) return "map-in-invalid";
      if (seenIn.has(inPid)) return "map-duplicate";
      seenIn.add(inPid);
      continue;
    }
    if (r.lang.trim() && !/^[a-zA-Z]{3}$/.test(r.lang.trim())) return "map-lang-invalid";
    if (r.index.trim() && !(int(r.index) >= 0 && int(r.index) <= 15)) return "map-index-invalid";
    if (!r.lang.trim() && !(int(r.index) > 0)) return "map-empty";
  }
  return null;
}

/**
 * The output languages one input chooses. A passthrough service does not rebuild its PMT, so they cannot apply there:
 * they are not sent (formToService drops them) and the editor says why, instead of blocking the save.
 */
function checkLangs(langs: Record<string, string>, f: ServiceForm): ServiceFormErrorCode | null {
  if (f.passthrough) return null;
  const chosen = Object.values(langs).map((v) => v.trim().toLowerCase()).filter(Boolean);
  return chosen.every(isOutputLanguage) ? null : "map-lang-invalid";
}

function checkLive(i: InputRow): ServiceFormErrorCode | null {
  const from = (i.liveFrom ?? "").trim();
  const to = (i.liveTo ?? "").trim();
  if ((from && !localToIso(from)) || (to && !localToIso(to))) return "live-window-invalid";
  if (from && to && !(new Date(to).getTime() > new Date(from).getTime())) return "live-window-invalid";
  const take = (i.liveTakeAfterSec ?? "").trim();
  if (take && !(int(take) >= 0 && int(take) <= MAX_LIVE_TAKE)) return "live-take-invalid";
  const hold = (i.liveHoldSec ?? "").trim();
  if (hold && !(int(hold) >= 0 && int(hold) <= MAX_LIVE_HOLD)) return "live-hold-invalid";
  return null;
}

export function hasErrors(e: ServiceFormErrors): boolean {
  return Boolean(
    e.name || e.number || e.serviceId || e.pmtPid || e.cbrKbps || e.returnDelaySec || e.bufferSec || e.slateText || e.slateAfterSec || e.slate || e.general ||
      e.inputs.some((x) => x.url || x.timeoutSec || x.map || x.live) || e.outputs.some((x) => x.url) || e.streams.some((x) => x.pid || x.lang || x.outLang),
  );
}
