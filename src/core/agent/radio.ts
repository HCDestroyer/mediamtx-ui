import type { AgentClient } from "./api";
import type { RadioStats } from "./radioStats";

/** A studio, booth or encoder that may broadcast to a station. */
export interface RadioInput {
  id: string;
  name: string;
  password: string;
  /** The live input with the highest priority is on the air: a booth over the base studio has a higher one. */
  priority: number;
  /** A relay: the station pulls this http(s) stream instead of waiting for a booth. It has no password. */
  url?: string;
  /** Tells the operator when it is gone, even with another one on the air. */
  watch?: boolean;
}

/** A destination the station's audio is pushed to: another Icecast server. */
export interface RadioForward {
  id: string;
  name?: string;
  /** http(s)://host:port/mount */
  url: string;
  /** "source" when empty. */
  user?: string;
  password: string;
  disabled?: boolean;
}

export type OutputCodec = "mp3" | "aac" | "opus";

/** A transcoded version of a station on its own mount point, encoded by FFmpeg from what is on the air. */
export interface RadioOutput {
  /** Its mount point; the agent makes one up (station-codecKbps) when empty. */
  id: string;
  codec: OutputCodec;
  kbps: number;
  mono?: boolean;
  disabled?: boolean;
}

/** The bitrates the panel offers for each codec: low ones for phones on mobile data. */
export const OUTPUT_KBPS: Record<OutputCodec, readonly number[]> = {
  aac: [32, 48, 64, 96, 128],
  opus: [24, 32, 48, 64, 96],
  mp3: [64, 96, 128, 192],
};

/** "AAC 48 kbps · mono" */
export function outputName(o: Pick<RadioOutput, "codec" | "kbps" | "mono">, mono: string): string {
  return `${o.codec === "opus" ? "Opus" : o.codec.toUpperCase()} ${o.kbps} kbps${o.mono ? ` · ${mono}` : ""}`;
}

/** How a relay or a forward is doing. */
export interface RadioLinkState {
  connected: boolean;
  /** Connected since, or failing since. */
  since?: string;
  error?: string;
  bytes: number;
  /** Failed attempts in a row. */
  tries?: number;
}

const linkErrors: [RegExp, string][] = [
  [/^the stream ended/, "el stream terminó"],
  [/^no audio for/, "no llega audio"],
  [/^wrong user or password/, "usuario o contraseña incorrectos"],
  [/^the mount point is in use/, "el punto de montaje está ocupado o no se permite"],
  [/^the station is off the air/, "la emisora quedó fuera del aire"],
  [/^the booths changed format/, "las cabinas cambiaron de formato"],
  [/executable file not found|no such file/i, "FFmpeg no está instalado en el servidor"],
  [/^the server answered "?(.*?)"?$/, "el servidor respondió «$1»"],
  [/^not an http/, "la dirección no es http(s)"],
  [/connection refused|actively refused/i, "el servidor rechazó la conexión"],
  [/no such host/i, "no se encuentra el servidor"],
  [/i\/o timeout|timed out/i, "el servidor no responde"],
];

/** A relay's or forward's error, in the panel's language when it is a known one. */
export function linkError(err: string | undefined): string {
  if (!err) return "";
  for (const [re, es] of linkErrors) {
    const m = err.match(re);
    if (m) return es.replace("$1", m[1] ?? "");
  }
  return err;
}

export interface RadioStation {
  /** The mount point: the station's path on the radio port. */
  id: string;
  name: string;
  description?: string;
  genre?: string;
  url?: string;
  public?: boolean;
  /** Made by the server: the random part of the listeners' address (/<name>-<key>). */
  key?: string;
  /** Listeners may also use /<mount point>, which anyone can guess (stations made before the key keep it on). */
  shortUrl?: boolean;
  disabled?: boolean;
  inputs: RadioInput[];
  maxListeners?: number;
  /** The waiting audio, in the order it plays. The server keeps it. */
  holds?: RadioHoldFile[];
  /** Name of the first one, for older panels. */
  hold?: string;
  /** What listeners read meanwhile; empty uses each file's name, or the station's with only one. */
  holdTitle?: string;
  holdShuffle?: boolean;
  /** Leaves the station out of the alerts. */
  noAlerts?: boolean;
  /** Seconds an input may send silence before the next one takes the air; 0 or absent is off. */
  silenceSec?: number;
  forwards?: RadioForward[];
  outputs?: RadioOutput[];
  record?: RadioRecord;
  page?: RadioPage;
}

/** A file of the waiting audio. */
export interface RadioHoldFile {
  id: string;
  name: string;
  seconds: number;
  bytes: number;
  format: RadioFormat;
}

/** The play time of some files together, in seconds. */
export function addsUp(files: readonly Pick<RadioHoldFile, "seconds">[]): number {
  return files.reduce((n, f) => n + f.seconds, 0);
}

/** Where the operator is told of a fault, and of which ones. */
export interface RadioAlerts {
  /** The bot's token; "set" is the saved one. */
  telegramToken?: string;
  telegramChat?: string;
  webhook?: string;
  /** How long a fault lasts before it is told (30 to 3600). */
  afterSec: number;
  down: boolean;
  silence: boolean;
}

export interface RadioAlertsView extends RadioAlerts {
  /** Unix seconds. */
  lastSent?: number;
  lastError?: string;
  errorAt?: number;
}

/** A station's public page on the radio port, with a player. */
export interface RadioPage {
  on?: boolean;
  /** Its accent, "#rrggbb"; PAGE_COLOR when absent. */
  color?: string;
  /** Leaves the last songs out. */
  hideSongs?: boolean;
  /** The uploaded logo's version; absent without one. The server keeps it. */
  logo?: string;
}

export const PAGE_COLOR = "#b8ff3d";

/** "#b8ff3d" out of what someone types ("B8FF3D", "#B8F"); "" when it is not a color. */
export function pageColor(text: string): string {
  const m = /^#?([0-9a-f]{3}|[0-9a-f]{6})$/i.exec(text.trim());
  if (!m?.[1]) return "";
  const hex = m[1].toLowerCase();
  return `#${hex.length === 3 ? hex.replace(/./g, "$&$&") : hex}`;
}

/** The code that puts the station's player in another website. */
export function embedCode(url: string, name: string, theme: "" | "claro" | "oscuro"): string {
  const title = name.replace(/&/g, "&amp;").replace(/"/g, "&quot;").replace(/</g, "&lt;");
  return `<iframe src="${url}/mini${theme ? `?tema=${theme}` : ""}" title="${title}" width="100%" height="96" style="border:0;border-radius:20px" allow="autoplay"></iframe>`;
}

/** How a station records what is on the air: files of one hour, the audio as it is. */
export interface RadioRecord {
  on: boolean;
  /** Days the files are kept; absent or 0 is RECORD_DAYS. */
  days?: number;
  /** The most they may take in GB, the oldest go first; 0 is no limit. */
  maxGB?: number;
  /** Records the waiting audio too. */
  hold?: boolean;
}

export const RECORD_DAYS = 30;

/** How a station's recording is doing. */
export interface RadioRecordState {
  active: boolean;
  /** The file being written, "2026-01-02/15-00-00.mp3", since `since`. */
  file?: string;
  since?: string;
  error?: string;
}

export interface RadioRecordedDay {
  /** "2026-01-02", in the server's time like every hour of the recordings. */
  day: string;
  files: number;
  seconds: number;
  bytes: number;
}

export interface RadioRecordings {
  days: RadioRecordedDay[];
  bytes: number;
  /** Free space of the disk; absent when the server does not know it. */
  free?: number;
  /** Free space recording leaves alone. */
  reserve: number;
  /** Goes in a recording's address, which works until `until`. */
  token: string;
  until: string;
}

export interface RadioRecordedFile {
  name: string;
  /** "15:00:00" */
  start: string;
  seconds: number;
  bytes: number;
  /** Being written now. */
  live?: boolean;
}

/** Bytes that recording takes at a bitrate, in days. */
export function recordedBytes(kbps: number, days: number): number {
  return kbps * 125 * 86400 * days;
}

/** "15:00" to "16:00": when a recording starts and ends on the server's clock. */
export function recordedSpan(f: Pick<RadioRecordedFile, "start" | "seconds">): { from: string; to: string } {
  const [h = 0, m = 0, s = 0] = f.start.split(":").map(Number);
  const end = Math.round((h * 3600 + m * 60 + s + f.seconds) / 60) % 1440;
  const two = (n: number) => String(n).padStart(2, "0");
  return { from: `${two(h)}:${two(m)}`, to: `${two(Math.floor(end / 60))}:${two(end % 60)}` };
}

/** Where a recording plays (by parts) or downloads; the token stands in for the session, which a player cannot send. */
export function recordingUrl(panelUrl: string, station: string, day: string, file: string, token: string, download = false): string {
  const path = [station, day, file].map(encodeURIComponent).join("/");
  return `${panelUrl}/api/v1/radio/recordings/${path}?${download ? "dl=1&" : ""}t=${encodeURIComponent(token)}`;
}

/** Why recording stopped, in the panel's language when it is a known reason. */
export function recordError(err: string | undefined): string {
  if (!err) return "";
  if (/disk is almost full|no space left/i.test(err)) return "el disco está casi lleno";
  if (/permission denied|read-only/i.test(err)) return "el agente no puede escribir en la carpeta de grabaciones";
  return err;
}

export type RadioFormat = "" | "mp3" | "aac" | "ogg" | "raw";

/** A source connected to a station (or the waiting audio). */
export interface RadioSource {
  input: string;
  name: string;
  addr?: string;
  agent?: string;
  since: string;
  bytes: number;
  /** Sending audio now. */
  alive: boolean;
  onAir: boolean;
  hold?: boolean;
  format?: RadioFormat;
  kbps?: number;
  title?: string;
  priority: number;
  /** Quiet for longer than the station allows, since silentSince. */
  silent?: boolean;
  silentSince?: string;
  /** Its format is read for silence (MP3 or AAC, with the detector on). */
  checked?: boolean;
}

/** Connected booths quiet for longer than the station allows. */
export function silentSources(sources: readonly RadioSource[]): RadioSource[] {
  return sources.filter((s) => s.silent && !s.hold);
}

export interface RadioLive {
  onAir: boolean;
  /** Input on the air; "hold" for the waiting audio. */
  input?: string;
  since?: string;
  title?: string;
  format?: RadioFormat;
  contentType?: string;
  kbps?: number;
  rate?: number;
  listeners: number;
  peak: number;
  sessions: number;
  bytesOut: number;
  switches: number;
  sources: RadioSource[];
}

export interface RadioStationView extends RadioStation {
  live: RadioLive;
  /** Relays by "in/<input>", forwards by "fw/<forward>" and outputs by "out/<output>". */
  links?: Record<string, RadioLinkState>;
  /** What each running output serves, by its mount point. */
  outputsLive?: Record<string, RadioLive>;
  /** Where listeners play the station on the radio port (/<name>-<key>); outputPaths the same per output. */
  listenPath: string;
  outputPaths?: Record<string, string>;
  /** Its public page on the radio port; absent when it is off. */
  pagePath?: string;
  /** Absent when the station does not record. */
  recording?: RadioRecordState;
}

export interface RadioSettings {
  /** The whole radio is off: no port, no station on the air. Left out, the agent keeps it as it is. */
  off?: boolean;
  port: number;
  /** 0: the radio port + 1; -1: off. */
  shoutcastPort: number;
  burstMs: number;
  metaInt: number;
  maxListeners: number;
  publicUrl?: string;
  /** SRT port (UDP) for booths that send MPEG-TS; 0: off. */
  srtPort?: number;
}

export interface RadioSettingsView extends RadioSettings {
  /** The SRT port this edition uses unless told otherwise; absent on agents that always use 8890. */
  srtDefault?: number;
  listening: string[];
  /** The SRT port's address; absent when it is off or could not open. */
  srt?: string;
  error?: string;
  /** FFmpeg is there for the outputs. */
  transcode?: boolean;
}

export interface RadioListener {
  addr: string;
  agent?: string;
  since: string;
  bytes: number;
  skips?: number;
}

const base = "/api/v1/radio";
const enc = encodeURIComponent;

export function radioApi(client: AgentClient) {
  const r = client.request.bind(client);
  return {
    settings: () => r<RadioSettingsView>("GET", `${base}/settings`),
    saveSettings: (s: RadioSettings) => r<RadioSettingsView>("PUT", `${base}/settings`, s),
    stations: async () => (await r<RadioStationView[] | null>("GET", `${base}/stations`)) ?? [],
    addStation: (s: RadioStation) => r<RadioStation>("POST", `${base}/stations`, s),
    saveStation: (s: RadioStation) => r<RadioStation>("PUT", `${base}/stations/${enc(s.id)}`, s),
    removeStation: (id: string) => r<void>("DELETE", `${base}/stations/${enc(id)}`),
    /** Disconnects the source of one input, or every source with input "". */
    kick: (id: string, input = "") => r<{ kicked: number }>("POST", `${base}/stations/${enc(id)}/kick`, { input }),
    /** New listeners' addresses for the station and its outputs: the old ones stop at once. */
    rekey: (id: string) => r<RadioStationView>("POST", `${base}/stations/${enc(id)}/rekey`),
    listeners: async (id: string) => (await r<RadioListener[] | null>("GET", `${base}/stations/${enc(id)}/listeners`)) ?? [],
    /** Adds a waiting audio at the end. data: the file in base64 (MP3, AAC or Ogg, up to 20 MiB). */
    addHold: (id: string, name: string, data: string) => r<RadioHoldFile[]>("POST", `${base}/stations/${enc(id)}/holds`, { name, data }, 180000),
    orderHolds: (id: string, order: string[]) => r<RadioHoldFile[]>("PUT", `${base}/stations/${enc(id)}/holds`, { order }),
    removeHold: (id: string, file: string) => r<void>("DELETE", `${base}/stations/${enc(id)}/holds/${enc(file)}`),
    alerts: () => r<RadioAlertsView>("GET", `${base}/alerts`),
    saveAlerts: (a: RadioAlerts) => r<RadioAlertsView>("PUT", `${base}/alerts`, a),
    testAlerts: () => r<void>("POST", `${base}/alerts/test`, undefined, 30000),
    cabina: () => r<RadioCabina>("GET", `${base}/cabina`),
    /** data: the installer in base64; the server reads its version from the file. */
    setCabina: (data: string) => r<RadioCabina>("PUT", `${base}/cabina`, { data }, 300000),
    removeCabina: () => r<void>("DELETE", `${base}/cabina`),
    /** data: the picture in base64 (PNG, JPEG or WebP, up to 2 MiB). */
    setLogo: (id: string, data: string) => r<{ logo: string }>("PUT", `${base}/stations/${enc(id)}/logo`, { data }, 60000),
    removeLogo: (id: string) => r<void>("DELETE", `${base}/stations/${enc(id)}/logo`),
    /** The audience of some days, "2026-01-02" to "2026-01-31" of the server's calendar (up to a year). */
    stats: (id: string, from: string, to: string) => r<RadioStats>("GET", `${base}/stations/${enc(id)}/stats?from=${enc(from)}&to=${enc(to)}`),
    recordings: (id: string) => r<RadioRecordings>("GET", `${base}/stations/${enc(id)}/recordings`),
    recordingDay: (id: string, day: string) => r<RadioRecordedFile[]>("GET", `${base}/stations/${enc(id)}/recordings/${enc(day)}`),
    /** One file, or the whole day without `file`. */
    removeRecordings: (id: string, day: string, file = "") =>
      r<{ deleted: number }>("DELETE", `${base}/stations/${enc(id)}/recordings/${enc(day)}${file ? `/${enc(file)}` : ""}`),
    license: () => r<RadioLicense>("GET", `${base}/license`),
    setLicense: (key: string) => r<RadioLicense>("PUT", `${base}/license`, { key }),
    removeLicense: () => r<RadioLicense>("DELETE", `${base}/license`),
    checkLicense: () => r<RadioLicense>("POST", `${base}/license/check`),
  };
}

/** The booth program's installer the server offers to its booths; empty when there is none. */
export interface RadioCabina {
  version?: string;
  size?: number;
  sha256?: string;
  uploaded?: number;
}

/** What a radio license allows; 0 is no limit. */
export interface RadioPlan {
  stations: number;
  listeners: number;
  outputs: number;
}

/** The radio license: demo without one, active while its plan holds, lapsed when it does not (nothing new until then). */
export interface RadioLicense {
  mode: "demo" | "active" | "lapsed";
  /** The key's last 4 characters. */
  hint?: string;
  plan?: RadioPlan;
  /** What applies now. */
  limits: RadioPlan;
  demo: RadioPlan;
  until?: number;
  checked?: number;
  /** The service's refusal: sin_radio, licencia_vencida, limite_nodos… */
  code?: string;
  message?: string;
  /** Why the last check got no answer. */
  error?: string;
  /** This build knows the Nodo service. */
  canCheck: boolean;
  used: RadioPlan;
}

/** Whether one more station fits the license now. */
export function canAddStation(l: RadioLicense | null): boolean {
  if (!l) return true;
  if (l.mode === "lapsed") return false;
  return !l.limits.stations || l.used.stations < l.limits.stations;
}

export type RadioApi = ReturnType<typeof radioApi>;

/** Where encoders and listeners reach the radio port: host and port, from the public address or the panel's. */
export interface RadioEndpoint {
  /** http(s)://host:port, no trailing slash. */
  url: string;
  host: string;
  port: number;
  shoutcastPort: number;
  /** 0 when SRT is off. */
  srtPort: number;
  /** Straight to the radio port, for the sources: a web proxy in front (https) does not pass them. */
  direct: string;
}

export function radioEndpoint(settings: Pick<RadioSettings, "port" | "shoutcastPort" | "publicUrl" | "srtPort">, panelUrl: string): RadioEndpoint {
  const sc = settings.shoutcastPort < 0 ? 0 : settings.shoutcastPort || settings.port + 1;
  const srtPort = settings.srtPort ?? 0;
  if (settings.publicUrl) {
    try {
      const u = new URL(settings.publicUrl);
      const port = u.port ? Number(u.port) : u.protocol === "https:" ? 443 : 80;
      return { url: `${u.protocol}//${u.host}`, host: u.hostname, port, shoutcastPort: sc, srtPort, direct: `http://${u.hostname}:${u.protocol === "https:" ? settings.port : port}` };
    } catch {
      // fall back to the panel's host
    }
  }
  let host = "localhost";
  try {
    host = new URL(panelUrl).hostname || host;
  } catch {
    // keep localhost
  }
  const shown = host.includes(":") ? `[${host}]` : host;
  const url = `http://${shown}:${settings.port}`;
  return { url, host, port: settings.port, shoutcastPort: sc, srtPort, direct: url };
}

/** The station's stream address, the one TuneIn, directories and players take: the radio port and the path the
 * server gives (/<name>-<key>). */
export function listenUrl(ep: RadioEndpoint, path: string): string {
  return `${ep.url}${path.startsWith("/") ? path : `/${path}`}`;
}

/** Whether the station can go out as HLS: MP3 or AAC, its own or one of its qualities (Ogg has no place there). */
export function hasHls(s: Pick<RadioStationView, "live" | "outputs">): boolean {
  return s.live.format !== "ogg" || Boolean(s.outputs?.some((o) => !o.disabled && o.codec !== "opus"));
}

/** What each encoder program asks for, in its own words. */
export type EncoderKind = "zara" | "butt" | "radioboss" | "mixxx" | "srt" | "ffmpeg";

export interface EncoderSetup {
  kind: EncoderKind;
  /** Server type as the program names it. */
  type: string;
  host: string;
  port: number;
  mount: string;
  user: string;
  password: string;
  /** A ready command line (FFmpeg and SRT). */
  command?: string;
  /** SRT only: the whole address, and the stream id on its own for programs that ask for it apart. */
  url?: string;
  streamId?: string;
}

/**
 * The settings for an encoder program. ZaraRadio speaks SHOUTcast v1 best (no mount point), so it gets the SHOUTcast
 * port when it is on; the others speak Icecast 2, straight to the radio port (a web proxy does not pass them).
 */
export function encoderSetup(kind: EncoderKind, ep: RadioEndpoint, station: string, input: RadioInput): EncoderSetup {
  const port = Number(new URL(ep.direct).port || 80);
  const icecast = { kind, type: "Icecast 2", host: ep.host, port, mount: `/${station}`, user: "source", password: input.password };
  switch (kind) {
    case "zara":
      return ep.shoutcastPort
        // A SHOUTcast v1 encoder is given the base port and sends its audio to the next one.
        ? { kind, type: "SHOUTcast", host: ep.host, port: ep.shoutcastPort - 1, mount: "", user: "", password: input.password }
        : { ...icecast, type: "Icecast 2" };
    case "srt": {
      const streamId = `${station}:${input.password}`;
      const shown = ep.host.includes(":") ? `[${ep.host}]` : ep.host;
      const url = `srt://${shown}:${ep.srtPort}?streamid=${streamId}`;
      return {
        kind, type: "SRT (MPEG-TS)", host: ep.host, port: ep.srtPort, mount: "", user: "", password: input.password, url, streamId,
        command: `ffmpeg -re -i entrada.mp3 -vn -c:a aac -b:a 128k -f mpegts "${url}"`,
      };
    }
    case "ffmpeg":
      return {
        ...icecast,
        command: `ffmpeg -re -i entrada.mp3 -c:a libmp3lame -b:a 128k -content_type audio/mpeg -f mp3 icecast://source:${input.password}@${ep.host}:${port}/${station}`,
      };
    default:
      return icecast;
  }
}

/** What the phone app (apps/radio-android) reads to transmit as an input of the station: the QR of the guide. The booth's
 * id and name let the app keep several booths of one station apart; apps before 0.4.0 ignore them. */
export function phoneLink(ep: RadioEndpoint, station: Pick<RadioStationView, "id" | "name">, input: RadioInput): string {
  const q = new URLSearchParams({ v: "1", u: ep.direct, m: station.id, k: input.password, n: station.name || station.id, i: input.id, b: input.name || input.id });
  return `nodocabina://emisora?${q}`;
}

/** How long ago an ISO time was, short: "3 min", "2 h", "5 d". */
export function since(iso: string | undefined, now = Date.now()): string {
  if (!iso) return "";
  const s = Math.max(0, (now - Date.parse(iso)) / 1000);
  if (s < 60) return `${Math.floor(s)} s`;
  if (s < 3600) return `${Math.floor(s / 60)} min`;
  if (s < 86400) return `${Math.floor(s / 3600)} h`;
  return `${Math.floor(s / 86400)} d`;
}

/** The inputs from the highest priority down: the order they take the air in. */
export function byPriority(inputs: readonly RadioInput[]): RadioInput[] {
  return inputs.map((x, i) => ({ x, i })).sort((a, b) => b.x.priority - a.x.priority || a.i - b.i).map(({ x }) => x);
}

/** A source password that is easy to type into an encoder (the agent makes one when left empty). */
export function newPassword(random: (n: number) => Uint8Array = (n) => crypto.getRandomValues(new Uint8Array(n))): string {
  const alphabet = "abcdefghijkmnpqrstuvwxyzACDEFGHJKLMNPQRTUVWXY34679";
  return [...random(16)].map((b) => alphabet[b % alphabet.length]).join("");
}

/** A mount point from a name: "Radio Ejemplo FM" → "radio-ejemplo-fm". */
export function mountOf(name: string): string {
  return name
    .normalize("NFD")
    .replace(/[\u0300-\u036f]/g, "")
    .toLowerCase()
    .replace(/[^a-z0-9._-]+/g, "-")
    .replace(/^[-.]+|-+$/g, "")
    .slice(0, 64);
}
