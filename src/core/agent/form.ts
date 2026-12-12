import type { AgentService, AgentStreamSpec, BackupMode, StreamKind } from "./types";

/** String-based model of the service editor; numbers stay text until the form is validated. */
export interface ServiceForm {
  /** Present when editing; empty for a new service (the agent derives it from the name). */
  id: string;
  name: string;
  /** Channel number, empty when none. */
  number: string;
  enabled: boolean;
  inputs: Array<{ url: string; timeoutSec: string }>;
  backupMode: BackupMode;
  returnDelaySec: string;
  /** Continuity buffer in seconds; empty or 0 turns it off. */
  bufferSec: string;
  serviceId: string;
  pmtPid: string;
  provider: string;
  cbrKbps: string;
  /** Let the agent measure the stream and assign the constant bitrate. */
  cbrAuto: boolean;
  streams: Array<{ pid: string; kind: StreamKind; lang: string; fallbackAny: boolean }>;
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
  slateText: string;
  /** Id of an uploaded picture; empty draws the card. */
  slateImage: string;
  slateAfterSec: string;
}

export type SlateMode = "inherit" | "on" | "off";
export const SLATE_TEXT_MAX = 60;
export const SLATE_AFTER_MIN = 3;
export const SLATE_AFTER_MAX = 300;

/** The structure the downstream device usually expects: one video and two audio languages. */
export const DEFAULT_STREAMS: ServiceForm["streams"] = [
  { pid: "256", kind: "video", lang: "", fallbackAny: false },
  { pid: "257", kind: "audio", lang: "spa", fallbackAny: true },
  { pid: "258", kind: "audio", lang: "eng", fallbackAny: false },
];

export const EMPTY_SERVICE_FORM: ServiceForm = {
  id: "",
  name: "",
  number: "",
  enabled: true,
  inputs: [{ url: "", timeoutSec: "" }],
  backupMode: "active",
  returnDelaySec: "30",
  bufferSec: "",
  serviceId: "100",
  pmtPid: "4096",
  provider: "",
  cbrKbps: "",
  cbrAuto: false,
  streams: DEFAULT_STREAMS.map((s) => ({ ...s })),
  // No output by default: the service can be watched through HTTP play right away.
  outputs: [],
  noPlay: false,
  descramble: false,
  passthrough: false,
  qualityFailover: false,
  cam: "",
  slateMode: "inherit",
  slateText: "",
  slateImage: "",
  slateAfterSec: "",
};

export function serviceToForm(s: AgentService): ServiceForm {
  return {
    id: s.id,
    name: s.name,
    number: s.number ? String(s.number) : "",
    enabled: s.enabled,
    inputs: s.inputs.map((i) => ({ url: i.url, timeoutSec: i.timeoutSec ? String(i.timeoutSec) : "" })),
    backupMode: s.backup.mode,
    returnDelaySec: String(s.backup.returnDelaySec ?? 30),
    bufferSec: s.bufferMs ? String(s.bufferMs / 1000) : "",
    serviceId: String(s.profile.serviceId),
    pmtPid: String(s.profile.pmtPid),
    provider: s.profile.provider ?? "",
    cbrKbps: s.profile.cbrKbps ? String(s.profile.cbrKbps) : "",
    cbrAuto: s.profile.cbrAuto === true,
    streams: s.profile.streams.map((st) => ({
      pid: String(st.pid), kind: st.kind, lang: st.lang ?? "", fallbackAny: st.fallbackAny === true,
    })),
    outputs: s.outputs.map((o) => ({ url: o.url })),
    noPlay: s.noPlay === true,
    descramble: s.descramble === true,
    passthrough: s.passthrough === true,
    qualityFailover: s.qualityFailover === true,
    cam: s.cam ?? "",
    slateMode: s.slate?.mode ?? "inherit",
    slateText: s.slate?.text ?? "",
    slateImage: s.slate?.image ?? "",
    slateAfterSec: s.slate?.afterSec ? String(s.slate.afterSec) : "",
  };
}

const int = (text: string): number => (/^\d+$/.test(text.trim()) ? Number(text.trim()) : NaN);

export function formToService(f: ServiceForm): Omit<AgentService, "id"> & { id?: string } {
  const streams: AgentStreamSpec[] = f.streams.map((s) => ({
    pid: int(s.pid),
    kind: s.kind,
    ...(s.lang.trim() ? { lang: s.lang.trim().toLowerCase() } : {}),
    ...(s.fallbackAny ? { fallbackAny: true } : {}),
  }));
  return {
    ...(f.id ? { id: f.id } : {}),
    name: f.name.trim(),
    ...(f.number.trim() ? { number: int(f.number) } : {}),
    enabled: f.enabled,
    inputs: f.inputs.map((i) => ({ url: i.url.trim(), ...(i.timeoutSec.trim() ? { timeoutSec: int(i.timeoutSec) } : {}) })),
    backup: { mode: f.backupMode, returnDelaySec: int(f.returnDelaySec) || 30 },
    profile: {
      serviceId: int(f.serviceId),
      pmtPid: int(f.pmtPid),
      name: f.name.trim(),
      ...(f.provider.trim() ? { provider: f.provider.trim() } : {}),
      ...(f.cbrAuto ? { cbrAuto: true } : f.cbrKbps.trim() ? { cbrKbps: int(f.cbrKbps) } : {}),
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
  if (f.slateMode === "inherit") return {};
  if (f.slateMode === "off") return { slate: { mode: "off" } };
  return {
    slate: {
      mode: "on",
      ...(f.slateText.trim() ? { text: f.slateText.trim() } : {}),
      ...(f.slateImage ? { image: f.slateImage } : {}),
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
  | "pid-duplicate"
  | "lang-invalid"
  | "cbr-invalid"
  | "delay-invalid"
  | "buffer-invalid"
  | "slate-text-invalid"
  | "slate-after-invalid"
  | "slate-passthrough"
  | "streams-required"
  | "inputs-required";

export interface ServiceFormErrors {
  name?: ServiceFormErrorCode;
  number?: ServiceFormErrorCode;
  serviceId?: ServiceFormErrorCode;
  pmtPid?: ServiceFormErrorCode;
  cbrKbps?: ServiceFormErrorCode;
  returnDelaySec?: ServiceFormErrorCode;
  bufferSec?: ServiceFormErrorCode;
  slateText?: ServiceFormErrorCode;
  slateAfterSec?: ServiceFormErrorCode;
  slate?: ServiceFormErrorCode;
  inputs: Array<{ url?: ServiceFormErrorCode; timeoutSec?: ServiceFormErrorCode }>;
  outputs: Array<{ url?: ServiceFormErrorCode }>;
  streams: Array<{ pid?: ServiceFormErrorCode; lang?: ServiceFormErrorCode }>;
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

const INPUT_SCHEMES = ["udp", "rtp", "http", "https", "mediamtx", "rtsp", "rtsps", "rtmp", "rtmps", "srt", "file", "dvb"];
const OUTPUT_SCHEMES = ["udp", "rtp", "http", "mediamtx", "rtmp", "rtmps", "srt", "rtsp", "rtsps", "file"];

/** Checks `type://address#options`; returns the problem or null. */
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
  if (!f.cbrAuto && f.cbrKbps.trim() && !(int(f.cbrKbps) >= 1)) errors.cbrKbps = "cbr-invalid";
  if (f.bufferSec.trim() && !(int(f.bufferSec) >= 0 && int(f.bufferSec) <= 30)) errors.bufferSec = "buffer-invalid";
  if (f.slateMode === "on") {
    if ([...f.slateText].length > SLATE_TEXT_MAX || /[\u0000-\u001f\u007f]/.test(f.slateText)) errors.slateText = "slate-text-invalid";
    if (f.slateAfterSec.trim() && !(int(f.slateAfterSec) >= SLATE_AFTER_MIN && int(f.slateAfterSec) <= SLATE_AFTER_MAX)) errors.slateAfterSec = "slate-after-invalid";
    if (f.passthrough) errors.slate = "slate-passthrough";
  }
  if (f.backupMode === "active" && f.returnDelaySec.trim() && Number.isNaN(int(f.returnDelaySec))) errors.returnDelaySec = "delay-invalid";

  if (f.streams.length === 0) errors.general = errors.general ?? "streams-required";
  const used = new Map<number, number>();
  if (validPid(pmt)) used.set(pmt, -1);
  f.streams.forEach((stream, i) => {
    const e: ServiceFormErrors["streams"][number] = {};
    const pid = int(stream.pid);
    if (!validPid(pid)) e.pid = "pid-invalid";
    else if (used.has(pid)) e.pid = "pid-duplicate";
    else used.set(pid, i);
    if (stream.lang.trim() && !/^[a-zA-Z]{3}$/.test(stream.lang.trim())) e.lang = "lang-invalid";
    errors.streams[i] = e;
  });
  return errors;
}

export function hasErrors(e: ServiceFormErrors): boolean {
  return Boolean(
    e.name || e.number || e.serviceId || e.pmtPid || e.cbrKbps || e.returnDelaySec || e.bufferSec || e.slateText || e.slateAfterSec || e.slate || e.general ||
      e.inputs.some((x) => x.url || x.timeoutSec) || e.outputs.some((x) => x.url) || e.streams.some((x) => x.pid || x.lang),
  );
}
