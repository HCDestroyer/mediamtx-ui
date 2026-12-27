// The booth's local API (apps/radio-encoder/booth): what the window and the cloud booth ask the program.

export type Codec = "mp3" | "aac" | "opus";

export interface Output {
  id: string;
  name?: string;
  url: string;
  codec: Codec;
  kbps: number;
  mono?: boolean;
  disabled?: boolean;
}

export interface Station {
  name?: string;
  genre?: string;
  description?: string;
  url?: string;
  public?: boolean;
}

export interface Settings {
  input: string;
  station: Station;
  outputs: Output[];
  title?: string;
  titleFile?: string;
  /** The typed title stays whatever plays; without it the title follows the music. */
  titleFixed?: boolean;
  process?: Process;
}

/** What is done to the sound on its way to the air: the leveller towards `target` LUFS, and the limiter. */
export interface Process { level?: boolean; target?: number; noLimit?: boolean }

/** The sound the outputs get. */
export interface Air {
  levels: Level[] | null;
  /** dB the leveller adds now. */
  gain: number;
  /** Loudness over the last seconds; -70 is silence. */
  lufs: number;
  /** The most dB the limiter took off since the last look. */
  limited: number;
}

/** How the booth's window behaves on its computer; not supported in the cloud booth. */
export interface WindowView { supported: boolean; closeExits: boolean; autostart: boolean }

export interface Level { peak: number; rms: number }

export interface LinkStats { rttMs: number; lossPct: number; retransPct: number; bufferMs: number; mbps: number }

export interface OutputStatus {
  id: string;
  name?: string;
  target: string;
  codec: Codec;
  kbps: number;
  state: "off" | "connecting" | "on air" | "retrying";
  error?: string;
  since?: string;
  retry?: string;
  bytes: number;
  drops: number;
  reconnects: number;
  link?: LinkStats;
}

export interface BoothState {
  version: string;
  onAir: boolean;
  error?: string;
  voice: VoiceStatus;
  status: {
    onAir: boolean;
    title: string;
    input: { id: string; name: string; format: { rate: number; channels: number }; levels: Level[] | null; clip: boolean; error?: string; running: boolean };
    air: Air;
    outputs: OutputStatus[] | null;
  };
}

export interface Device { id: string; name: string; loopback: boolean; default: boolean }

export interface ProbeStep { id: "dns" | "connect" | "password" | "speed"; ok: boolean; skipped?: boolean; ms: number; error?: string }

export interface ProbeResult { output: string; steps: ProbeStep[]; rttMs: number; upKbps?: number; needKbps: number }

export interface Session { cloud: boolean; in: boolean; password: boolean; /** A phone of the remote control. */ remote?: boolean }

/** Who speaks on the air from a phone; peak in dBFS. */
export interface VoiceStatus { on: boolean; who?: string; mine?: boolean; peak: number }

export interface PhoneView { id: string; name: string; added: string; /** Since the booth opened. */ seen?: string }
export interface PairView { code: string; link: string; until: string }

/** The remote control; not supported in the cloud booth. */
export interface RemoteView {
  supported: boolean;
  on: boolean;
  running: boolean;
  error?: string;
  port: number;
  addresses: string[];
  phones: PhoneView[];
  pair?: PairView;
}

export interface TunnelStatus {
  address: string;
  server: string;
  endpoint: string;
  networks: string[];
  registered: boolean;
  connected: boolean;
  handshakeAgoS: number;
  rxBytes: number;
  txBytes: number;
  notice?: string;
}

export interface TunnelView { joined: boolean; error?: string; status?: TunnelStatus }

/** An audio file of the automation's library, with what was measured in it. */
export interface Track {
  path: string;
  title?: string;
  artist?: string;
  album?: string;
  /** The category it was put in by hand, or the first folder under the library's folder it is in. */
  category?: string;
  /** The one it was put in by hand. */
  own?: string;
  /** Seconds. */
  duration: number;
  analyzed?: boolean;
  lufs?: number;
  cueIn?: number;
  cueOut?: number;
  mix?: number;
  gain?: number;
  /** dBFS of its highest sample. */
  peak?: number;
  /** The cue points set by hand, which win over the measured ones. */
  marks?: Marks;
}

/** Where a track starts and ends on the air and where the next one comes in (seconds), and its volume change (dB). */
export interface Marks { in: number; mix: number; out: number; trim?: number }

/** A track's waveform: the highest sample of every `step` seconds, a byte each, in base64. */
export interface Wave { track: Track; length: number; step: number; peaks: string }

export interface QueueItem { id: string; track: Track; eta: number; auto?: boolean; event?: string; ad?: AdRef }
export interface PlayingTrack { track: Track; pos: number; left: number; fading?: boolean; ad?: AdRef }
export interface Played { name: string; path: string; at: string; kind?: "cart" | "mic" | "ad" | "time" | "relay" | "ident"; advertiser?: string; result?: "cut" | "off" }

/** Which spot a queued track is. */
export interface AdRef { advertiser: string; name: string; break?: string }

/** A file of a saved list; `missing` when it is not there now. */
export interface ListTrack extends Track { missing?: boolean }
export interface SavedList { id: string; name: string; length: number; tracks: ListTrack[] }
export interface ListsView { lists: SavedList[] }

/** An advert; `from` and `to` are YYYY-MM-DD, both days included. */
export interface AdSpot { id: string; advertiser: string; name: string; path: string; from?: string; to?: string; disabled?: boolean }

/** An advertising break; `max` is how many of its spots play each time, taking turns (0: all). */
export interface AdBreak {
  id: string;
  name: string;
  times: string[];
  days?: number[];
  spots: string[];
  max?: number;
  open?: string;
  close?: string;
  cut?: boolean;
  disabled?: boolean;
}
export interface Ads { spots: AdSpot[]; breaks: AdBreak[] }
export interface AdsView extends Ads { running: string[]; next?: { id: string; name: string; at: string } }

export interface AdPlay { at: string; advertiser: string; name: string; break?: string; secs: number; result?: "cut" | "off" }
export interface AdReport {
  from: string;
  to: string;
  advertisers: string[];
  totals: { advertiser: string; name: string; plays: number; failed: number }[];
  plays: AdPlay[];
}

export interface CartKey { label?: string; path?: string; duck?: boolean; /** It repeats until it is pressed again. */ loop?: boolean }
export interface CartPage { name: string; keys: CartKey[] }
export interface CartsView { pages: CartPage[]; sounding: { page: number; key: number; left: number }[] }

/** The microphone's levels: dB on the voice, dB of the music under it, and how the announcer hears it (percent). */
export interface MicLevels { gain: number; duck: number; listen: boolean; listenDevice?: string; listenVolume: number }

export interface MicStatus extends MicLevels {
  /** On the air. */
  on: boolean;
  /** Open to set its level, with nothing of it on the air. */
  test?: boolean;
  muted?: boolean;
  /** Its sound got to the top a moment ago. */
  clip?: boolean;
  device: string;
  name?: string;
  error?: string;
  peak: number;
  /** The straight listening: its device, or why it does not play; `air` when the monitor of the air has the voice already. */
  ear?: { name?: string; error?: string; air?: boolean };
}

/** Another station, saved to connect with it again. */
export interface RelayStation { id: string; name: string; url: string }

export type EventAction = "play" | "playlist" | "relay" | "time" | "start" | "stop" | "mode";

export interface BoothEvent {
  id: string;
  name?: string;
  /** HH:MM */
  time: string;
  /** Minutes after which it repeats through the day (15, 30 or 60); none is once a day. */
  every?: number;
  /** 0 is Sunday; none is every day. */
  days?: number[];
  action: EventAction;
  /** For "time", none is the booth's own voice. */
  path?: string;
  /** A saved list, instead of a list file in path. */
  list?: string;
  mode?: AutoMode;
  /** For "relay": another station's address, and for how many minutes (none: with no end). */
  url?: string;
  minutes?: number;
  cut?: boolean;
  /** Says the time over the song on the air, at once. */
  over?: boolean;
  disabled?: boolean;
}

export interface EventsView {
  events: BoothEvent[] | null;
  next?: { id: string; name: string; at: string };
  last?: { id: string; name: string; at: string; error?: string };
}

export type AutoMode = "auto" | "assisted";

export interface AutoStatus {
  mode: AutoMode;
  playing: boolean;
  /** It stops when the song on the air ends. */
  stopAfter?: boolean;
  now?: PlayingTrack;
  /** The track coming in while the current one fades. */
  next?: PlayingTrack;
  queue: QueueItem[];
  log: Played[] | null;
  /** Why the last track could not play. */
  error?: string;
}

export interface LibraryStatus {
  folders: string[] | null;
  total: number;
  analyzed: number;
  scanning: boolean;
  scanned: number;
  error?: string;
  tracks: Track[] | null;
  matches: number;
  categories: Category[] | null;
}

/** A category of the library. */
export interface Category {
  name: string;
  count: number;
  /** How many are there for the folder they are in. */
  folder?: number;
  /** Made here: it stays while empty, and it can be removed. */
  made?: boolean;
}

/** A rotation clock: the order of categories the auto mode follows, at some hours of the day. */
export interface Clock {
  id: string;
  name: string;
  /** 0 to 23; none is the hours no other clock takes. */
  hours?: number[];
  slots: string[];
}

/** The identification over the songs: after how many (0 is never), of which category, how many seconds in. */
export interface Ident { every: number; category: string; after: number }

/** Who says the time, of the voices the booth has. */
export type VoiceName = "hombre" | "mujer";
export interface TimeVoice { voice: VoiceName; voices?: VoiceName[] }

export interface ClocksView { clocks: Clock[] | null; now?: string }

export interface MonitorSettings { on: boolean; device?: string; keepOnMic?: boolean }
export interface MonitorStatus extends MonitorSettings { name?: string; muted: boolean; error?: string }

/** How people know a track: «Artist - Title», or the file's name. */
export function trackName(t: Track): string {
  if (t.artist && t.title) return `${t.artist} - ${t.title}`;
  if (t.title) return t.title;
  const file = t.path.split(/[\\/]/).pop() ?? t.path;
  return file.replace(/\.[^.]+$/, "");
}

/** m:ss of a number of seconds. */
/** Whether a time is that of a station that stays with no end. */
export const noEnd = (secs: number) => secs > 1e8;

export function minutes(secs: number): string {
  const s = Math.max(0, Math.round(secs));
  return `${Math.floor(s / 60)}:${String(s % 60).padStart(2, "0")}`;
}

export class BoothError extends Error {
  constructor(public status: number, message: string) {
    super(message);
  }
}

function call<T>(method: string, path: string, body?: unknown): Promise<T> {
  return send<T>(method, path, body === undefined ? undefined : JSON.stringify(body));
}

/** send is call with the JSON already as text. */
async function send<T>(method: string, path: string, body?: string): Promise<T> {
  const res = await fetch(path, {
    method,
    headers: body === undefined ? undefined : { "Content-Type": "application/json" },
    body,
    credentials: "same-origin",
  });
  if (!res.ok) throw new BoothError(res.status, (await res.text()).trim());
  return (await res.json()) as T;
}

/** The program's versions, as the booth knows them. */
export interface UpdateView {
  version: string;
  /** The newest a server offers, only when it is newer than this one. */
  latest?: string;
  size?: number;
  checked?: string;
  error?: string;
  /** Only in the window, on the computer the installer is for. */
  canDownload: boolean;
  downloading?: boolean;
  got?: number;
  file?: string;
}

/** The address that downloads the copy of the settings. */
export const BACKUP_URL = "/api/backup";

declare global {
  interface Window {
    /** True while the cabina's window is hidden in the notification area. */
    __cabinaHidden?: boolean;
    /** Only in the cabina's window on Windows: its file dialog; "" when nothing was chosen. */
    cabinaPickFile?: (current: string) => Promise<string>;
    /** Only in the cabina's window on Windows: its folder dialog; "" when nothing was chosen. */
    cabinaPickFolder?: () => Promise<string>;
    /** Only in the cabina's window on Windows: an audio file or a playlist; "" when nothing was chosen. */
    cabinaPickAudio?: (current: string) => Promise<string>;
    /** Only in the Nodo Radio app for phones. */
    cabinaApp?: { keepAwake: (on: boolean) => void; /** The booth stopped answering: the app looks for it. */ lost?: () => void };
    /** Set by the page for the app's back button: true when it had somewhere to go back to. */
    cabinaBack?: () => boolean;
  }
}

/** pickFile opens the window's file dialog, or answers null where there is none (the cloud booth's browser). */
export function pickFile(current: string): Promise<string> | null {
  return window.cabinaPickFile ? window.cabinaPickFile(current) : null;
}

export const api = {
  session: () => call<Session>("GET", "/api/session"),
  login: (password: string) => call<{ ok: boolean }>("POST", "/api/login", { password }),
  logout: () => call<{ ok: boolean }>("POST", "/api/logout"),
  state: () => call<BoothState>("GET", "/api/state"),
  // A booth never saved yet has no outputs: the list comes as null from an older cabina.
  settings: () => call<Settings>("GET", "/api/settings").then((s) => ({ ...s, outputs: s.outputs ?? [] })),
  save: (s: Settings) => call<{ ok: boolean }>("PUT", "/api/settings", s),
  onAir: (on: boolean) => call<{ ok: boolean }>("POST", "/api/onair", { on }),
  /** `fixed` changes whether the title is the typed one (true) or follows the music (false); left out, it stays. */
  title: (title: string, fixed?: boolean) => call<{ ok: boolean }>("POST", "/api/title", { title, fixed }),
  devices: () => call<{ devices: Device[] | null; supported: boolean }>("GET", "/api/devices"),
  probe: (output: Output, speed: boolean) => call<ProbeResult>("POST", "/api/probe", { output, speed }),
  window: () => call<WindowView>("GET", "/api/window"),
  setWindow: (w: WindowView) => call<WindowView>("PUT", "/api/window", w),
  password: (current: string, password: string) => call<{ ok: boolean }>("POST", "/api/password", { current, password }),
  update: () => call<UpdateView>("GET", "/api/update"),
  updateAction: (action: "check" | "download" | "show") => call<UpdateView>("POST", "/api/update", { action }),
  /** copy: the file's text as it was saved. */
  restore: (copy: string) => send<{ before: string }>("POST", "/api/backup", copy),
  remote: () => call<RemoteView>("GET", "/api/remote"),
  setRemote: (on: boolean) => call<RemoteView>("PUT", "/api/remote", { on }),
  remotePair: () => call<RemoteView>("POST", "/api/remote/pair", {}),
  remotePairClose: () => call<RemoteView>("DELETE", "/api/remote/pair", {}),
  removePhone: (id: string) => call<RemoteView>("DELETE", "/api/remote/phones", { id }),
  /** From a phone, which may not change the other settings. */
  inputAuto: () => call<{ ok: boolean }>("POST", "/api/input/auto", {}),
  talk: () => call<VoiceStatus>("GET", "/api/talk"),
  talkStart: () => call<{ session: string; rate: number }>("POST", "/api/talk", {}),
  talkStop: (session: string) => call<{ ok: boolean }>("DELETE", "/api/talk", { session }),
  talkAudio: async (session: string, body: Uint8Array<ArrayBuffer>) => {
    const res = await fetch("/api/talk/audio", {
      method: "POST", headers: { "Content-Type": "application/octet-stream", "X-Talk": session }, body, credentials: "same-origin",
      signal: AbortSignal.timeout(2000),
    });
    if (!res.ok) throw new BoothError(res.status, (await res.text()).trim());
  },
  tunnel: () => call<TunnelView>("GET", "/api/tunnel"),
  joinTunnel: (code: string) => call<TunnelView>("POST", "/api/tunnel", { code }),
  leaveTunnel: () => call<{ ok: boolean }>("DELETE", "/api/tunnel", {}),
  auto: () => call<AutoStatus>("GET", "/api/auto"),
  autoAction: (action: "play" | "stop" | "after" | "next" | "time") => call<AutoStatus>("POST", "/api/auto", { action }),
  autoMode: (mode: AutoMode) => call<AutoStatus>("POST", "/api/auto", { action: "mode", mode }),
  /** at: 0 plays it next; absent, after the operator's other tracks. */
  queueAdd: (path: string, at?: number) => call<AutoStatus>("POST", "/api/auto/queue", at === undefined ? { path } : { path, at }),
  queueMove: (id: string, to: number) => call<AutoStatus>("PUT", "/api/auto/queue", { id, to }),
  queueRemove: (id: string) => call<AutoStatus>("DELETE", "/api/auto/queue", { id }),
  library: (q: string, limit: number, cat = "") =>
    call<LibraryStatus>("GET", `/api/library?q=${encodeURIComponent(q)}&cat=${encodeURIComponent(cat)}&limit=${limit}`),
  wave: (path: string) => call<Wave>("GET", `/api/library/wave?path=${encodeURIComponent(path)}`),
  saveMarks: (path: string, marks: Marks | null) => call<Track>("PUT", "/api/library/marks", { path, marks }),
  clocks: () => call<ClocksView>("GET", "/api/clocks"),
  saveClocks: (clocks: Clock[]) => call<ClocksView>("PUT", "/api/clocks", { clocks }),
  ident: () => call<Ident>("GET", "/api/ident"),
  saveIdent: (v: Ident) => call<Ident>("PUT", "/api/ident", v),
  timeVoice: () => call<TimeVoice>("GET", "/api/time"),
  saveTimeVoice: (voice: VoiceName) => call<TimeVoice>("PUT", "/api/time", { voice }),
  relays: () => call<RelayStation[]>("GET", "/api/relays"),
  saveRelay: (s: RelayStation) => call<RelayStation[]>("PUT", "/api/relays", s),
  deleteRelay: (id: string) => call<RelayStation[]>("DELETE", "/api/relays", { id }),
  /** Another station on the air for some minutes (0: with no end): now, or when the song ends. */
  relay: (url: string, minutes: number, now: boolean) => call<AutoStatus>("POST", "/api/auto/relay", { url, minutes, now }),
  monitor: () => call<MonitorStatus>("GET", "/api/monitor"),
  setMonitor: (m: MonitorSettings) => call<MonitorStatus>("PUT", "/api/monitor", m),
  setFolders: (folders: string[]) => call<LibraryStatus>("PUT", "/api/library", { folders }),
  addCategory: (name: string) => call<LibraryStatus>("POST", "/api/library/categories", { name }),
  removeCategory: (name: string) => call<LibraryStatus>("DELETE", "/api/library/categories", { name }),
  putInCategory: (name: string, add: string[], remove: string[]) => call<LibraryStatus>("PUT", "/api/library/category", { name, add, remove }),
  rescan: () => call<{ ok: boolean }>("POST", "/api/library/scan", {}),
  carts: () => call<CartsView>("GET", "/api/carts"),
  saveCarts: (pages: CartPage[]) => call<CartsView>("PUT", "/api/carts", { pages }),
  playCart: (page: number, key: number) => call<CartsView>("POST", "/api/carts/play", { page, key }),
  stopCarts: () => call<CartsView>("POST", "/api/carts/stop", {}),
  mic: () => call<MicStatus>("GET", "/api/mic"),
  /** `test` opens it without putting it on the air. */
  setMic: (on: boolean, device?: string, test = false) => call<MicStatus>("POST", "/api/mic", { on, test, device: device ?? "" }),
  muteMic: (muted: boolean) => call<MicStatus>("POST", "/api/mic/mute", { muted }),
  micLevels: (levels: Partial<MicLevels>) => call<MicStatus>("POST", "/api/mic/levels", levels),
  events: () => call<EventsView>("GET", "/api/events"),
  saveEvents: (events: BoothEvent[]) => call<EventsView>("PUT", "/api/events", { events }),
  lists: () => call<ListsView>("GET", "/api/lists"),
  saveList: (id: string, name: string, paths: string[]) => call<ListsView>("PUT", "/api/lists", { id, name, paths }),
  /** What the operator queued, as a new list. */
  saveQueue: (name: string) => call<ListsView>("PUT", "/api/lists", { name, queue: true }),
  deleteList: (id: string) => call<ListsView>("DELETE", "/api/lists", { id }),
  importList: (path: string) => call<ListsView>("POST", "/api/lists/import", { path }),
  queueList: (id: string, next: boolean) => call<AutoStatus>("POST", "/api/lists/queue", { id, next }),
  queueClear: () => call<AutoStatus>("DELETE", "/api/auto/queue/all", {}),
  ads: () => call<AdsView>("GET", "/api/ads"),
  saveAds: (a: Ads) => call<AdsView>("PUT", "/api/ads", { spots: a.spots, breaks: a.breaks }),
  playBreak: (id: string) => call<AdsView>("POST", "/api/ads/play", { id }),
  adReport: (from: string, to: string, advertiser: string) => call<AdReport>("GET", `/api/ads/report?${new URLSearchParams({ from, to, advertiser })}`),
  logDays: () => call<{ days: string[] | null }>("GET", "/api/auto/log"),
};

/** The address of a piece of a track as a WAV; with `marks` it fades as on the air. */
export function previewUrl(path: string, from: number, len: number, trim: number, marks?: Marks): string {
  const q = new URLSearchParams({ path, from: String(from), len: String(len), trim: String(trim) });
  if (marks) {
    q.set("mix", String(marks.mix));
    q.set("out", String(marks.out));
  }
  return `/api/library/preview?${q}`;
}

/** The address that downloads a day's broadcast log. */
export function logUrl(day: string): string {
  return `/api/auto/log/${encodeURIComponent(day)}`;
}

/** The address that downloads a saved list as M3U8. */
export function listUrl(id: string): string {
  return `/api/lists/file?id=${encodeURIComponent(id)}`;
}

/** The address that downloads the advertising report as CSV. */
export function reportUrl(from: string, to: string, advertiser: string): string {
  return `/api/ads/report.csv?${new URLSearchParams({ from, to, advertiser })}`;
}

/** The host an output's address points at ("" when it is not one). */
export function outputHost(url: string): string {
  try {
    return new URL(url.trim()).hostname.replace(/^\[|\]$/g, "");
  } catch {
    return "";
  }
}

/** Whether an IPv4 address is inside one of the networks (a.b.c.d/n). */
export function inNetworks(ip: string, networks: string[]): boolean {
  const num = (s: string): number | null => {
    const p = s.split(".");
    if (p.length !== 4 || p.some((x) => !/^\d{1,3}$/.test(x) || Number(x) > 255)) return null;
    return p.reduce((n, x) => n * 256 + Number(x), 0);
  };
  const a = num(ip);
  if (a === null) return false;
  return networks.some((net) => {
    const [base, bits] = net.split("/");
    const b = num(base ?? "");
    const n = Number(bits);
    if (b === null || !Number.isInteger(n) || n < 0 || n > 32) return false;
    const size = 2 ** (32 - n);
    return Math.floor(a / size) === Math.floor(b / size);
  });
}

/** The address with its host changed (the rest, password and options included, as it was). */
export function withHost(url: string, from: string, to: string): string {
  const esc = from.replace(/[.*+?^${}()|[\]\\]/g, "\\$&");
  return url.replace(new RegExp(`^([a-z]+://(?:[^@/?#]*@)?)${esc}(?=[:/?#]|$)`, "i"), `$1${to}`);
}

/** An output's server as the form edits it. */
export interface Target {
  protocol: "srt" | "icecast" | "icecasts";
  host: string;
  port: string;
  mount: string;
  password: string;
  /** SRT only: the station's web port, where its titles go (Nodo Radio's radio port); "0" for none. */
  meta?: string;
}

/** The web port SRT titles go to unless the output says another (Nodo Radio's radio port by default). */
export const defaultMetaPort = "8000";

export const defaultPort: Record<Target["protocol"], string> = { srt: "8890", icecast: "8000", icecasts: "443" };

/** The address the program takes for a target. */
export function targetUrl(t: Target): string {
  const host = t.host.trim();
  const port = t.port.trim() || defaultPort[t.protocol];
  const mount = t.mount.trim().replace(/^\/+/, "");
  if (t.protocol === "srt") {
    const meta = (t.meta ?? "").trim();
    const extra = meta && meta !== defaultMetaPort ? `&meta=${meta}` : "";
    return `srt://${host}:${port}?streamid=${encodeURIComponent(`${mount}:${t.password}`)}${extra}`;
  }
  return `${t.protocol}://source:${encodeURIComponent(t.password)}@${host}:${port}/${mount}`;
}

/** The form's fields for an address; null when it is not one the booth sends to. */
export function parseTarget(raw: string): Target | null {
  let u: URL;
  try {
    u = new URL(raw.trim());
  } catch {
    return null;
  }
  const scheme = u.protocol.replace(/:$/, "").toLowerCase();
  const protocol = scheme === "srt" ? "srt" : scheme === "icecast" || scheme === "http" ? "icecast" : scheme === "icecasts" || scheme === "https" ? "icecasts" : null;
  if (!protocol || !u.hostname) return null;
  const t: Target = { protocol, host: u.hostname, port: u.port || defaultPort[protocol], mount: "", password: "" };
  if (protocol === "srt") {
    // Nodo Radio splits the stream id at its first colon: the mount has none, the password may.
    const id = (u.searchParams.get("streamid") ?? "").replace(/^publish:/, "");
    const at = id.indexOf(":");
    t.mount = at >= 0 ? id.slice(0, at) : id;
    t.password = at >= 0 ? id.slice(at + 1) : "";
    t.meta = u.searchParams.get("meta") ?? defaultMetaPort;
    if (!id && u.password) {
      t.mount = u.pathname.replace(/^\/+/, "");
      t.password = decodeURIComponent(u.password);
    }
  } else {
    t.mount = decodeURIComponent(u.pathname.replace(/^\/+/, ""));
    t.password = decodeURIComponent(u.password);
  }
  return t;
}

/** The name an address copied from the server's «Conectar» screen carries: the station and its booth; "" without one. */
export function nameInAddress(raw: string): string {
  try {
    return (new URL(raw.trim()).searchParams.get("name") ?? "").trim().slice(0, 80);
  } catch {
    return "";
  }
}

/** Kilobits per second of every output that is on. */
export function totalKbps(outputs: Output[]): number {
  return outputs.filter((o) => !o.disabled).reduce((n, o) => n + o.kbps, 0);
}

/** A level in dBFS as a share of a meter that shows the last 60 dB. */
export function meterShare(db: number): number {
  return Math.max(0, Math.min(1, (db + 60) / 60));
}
