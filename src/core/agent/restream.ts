import { AgentError, type AgentClient } from "./api";

export interface RestreamSource { kind: "service" | "path"; id: string }

export interface RestreamQuality {
  mode: "auto" | "encode" | "copy";
  /** Lines of the picture; 0 or absent: the channel's, up to 1080. */
  height?: number;
  kbps?: number;
  fps?: number;
  vertical?: boolean;
  audioTrack?: number;
  gpu?: boolean;
}

export interface RestreamTarget {
  id: string;
  off?: boolean;
  /** Its own quality; absent, the broadcast's. */
  quality?: RestreamQuality;
  title?: string;
  description?: string;
}

export interface RestreamSlot { days?: number[]; date?: string; from: string; to: string }

export interface RestreamBackup {
  source: RestreamSource;
  /** "card", an uploaded picture or video, or "" for none. */
  clip?: string;
  text?: string;
}

export type RestreamPrivacy = "public" | "unlisted" | "private";

export interface RestreamBroadcast {
  id: string;
  name: string;
  source: RestreamSource;
  targets: RestreamTarget[];
  quality: RestreamQuality;
  backup: RestreamBackup;
  title?: string;
  description?: string;
  privacy?: RestreamPrivacy | "";
  schedule?: RestreamSlot[];
}

export interface RestreamVideo { codec: string; width?: number; height?: number; fps?: number; interlaced?: boolean }
export interface RestreamAudio { codec: string; rate?: number; channels?: string; lang?: string }
export interface RestreamMedia { video?: RestreamVideo; audio: RestreamAudio[] | null }

export interface RestreamPlan {
  copy: boolean;
  /** Why it is converted: codec, format, interlaced or vertical. */
  why?: string;
  video: RestreamVideo;
  kbps?: number;
  audioCopy: boolean;
  silent?: boolean;
}

export interface RestreamOutput {
  plan: RestreamPlan;
  live: boolean;
  kbps?: number;
  keyframe?: number;
  slow?: boolean;
  noGpu?: boolean;
  error?: string;
  detail?: string;
  targets: string[];
}

/** What a platform says of the live video, when its account is connected. */
export interface RestreamLook {
  watch?: string;
  viewers?: number;
  health?: string;
  issues?: string[];
  crossed?: string[];
  error?: string;
}

export interface RestreamTargetState {
  state: "off" | "busy" | "waiting" | "connecting" | "live" | "retrying";
  since?: string;
  kbps?: number;
  bytes?: number;
  retries?: number;
  error?: string;
  detail?: string;
  nextTry?: string;
  look?: RestreamLook;
}

export interface RestreamStatus {
  state: "off" | "starting" | "live" | "backup" | "failing";
  by?: "manual" | "schedule";
  since?: string;
  until?: string;
  next?: string;
  skipped?: boolean;
  from?: "main" | "spare" | "clip" | "";
  media?: RestreamMedia;
  error?: string;
  detail?: string;
  outputs: RestreamOutput[];
  targets: Record<string, RestreamTargetState>;
}

export interface RestreamBroadcastView extends RestreamBroadcast {
  status: RestreamStatus;
  /** Whose it is, when it is of another person. */
  owner?: string;
}

export interface CrossPage { id: string; name: string; post?: boolean }

export interface RestreamDestination {
  id: string;
  name: string;
  platform: string;
  url: string;
  hasKey: boolean;
  keyHint?: string;
  usedBy: string[];
  /** How many broadcasts of other people send to it, besides `usedBy`. */
  others?: number;
  account?: string;
  crosspost?: CrossPage[];
  /** Whose it is, when it is lent by another person: then it can be used and nothing more. */
  owner?: string;
  /** Who else may use it, for its owner. */
  shared?: string[];
}

/** What is sent to save a destination. Without `key` the saved one stays. */
export interface DestinationInput { name: string; platform: string; url: string; key?: string; account?: string; crosspost?: CrossPage[] }

export interface RestreamAccount { id: string; platform: string; name: string; broken?: boolean }

/** Something of another person, as an administrator sees it. */
export interface RestreamForeign { kind: "account" | "destination" | "broadcast"; id: string; name: string; platform?: string; owner: string; on?: boolean }

export interface RestreamOverview {
  broadcasts: RestreamBroadcastView[];
  destinations: RestreamDestination[];
  /** `crosspost`: Facebook is also asked for the permissions to publish on several pages at once. */
  accounts: { list: RestreamAccount[]; ready: string[]; crosspost?: boolean };
  foreign?: RestreamForeign[];
  gpu: boolean;
  now: string;
  /** Seconds east of UTC of the server's clock: the schedule is in its time. */
  utcOffset: number;
}

export interface RestreamSources {
  services: { id: string; name: string; running: boolean; signal: boolean }[];
  paths: boolean;
  clips: string[];
}

export interface RestreamPoint { t: number; k: number; v?: number; d: number; b?: boolean }

export interface RestreamSessionTarget { dest: string; name: string; platform: string; peak: number; seconds: number; bytes: number; retries: number; error?: string }

export interface RestreamSession {
  id: string;
  broadcast: string;
  name: string;
  by: string;
  from: string;
  to: string;
  backup: number;
  lost: number;
  switches: number;
  peak: number;
  points: RestreamPoint[] | null;
  targets: RestreamSessionTarget[] | null;
  on?: boolean;
}

export interface ConnectFlow { id: string; code: string; url: string; until: string; every: number }
export interface AppView { id: string; hasSecret: boolean; crosspost?: boolean }
export type AppsView = Record<"youtube" | "facebook", AppView>;

/** A program on another computer that handles one broadcast. */
export interface RestreamStudio {
  id: string; name: string; broadcast: string; since: string; seen?: string;
  /** Somebody signed in from it: it handles all the broadcasts of that person, not only this one. */
  whole?: boolean;
}
export interface StudioInvite { code: string; until: string }

/** The license to receive by several connections at once: how many streams may do it, 0 is no limit. */
export interface BondingLicense {
  mode: "none" | "active" | "lapsed";
  hint?: string;
  plan?: { streams: number };
  until?: number;
  checked?: number;
  code?: string;
  message?: string;
  error?: string;
  canCheck: boolean;
  used: number;
  /** When a stream was last kept to one connection, in Unix seconds. */
  refused?: number;
}

const base = "/api/v1/restream";
const enc = encodeURIComponent;

/** The broadcast alone, as the API takes it: a view also has the state and what start and stop decide. */
export function bodyOf(b: RestreamBroadcast): Omit<RestreamBroadcast, "id"> {
  const { name, source, targets, quality, backup, title, description, privacy, schedule } = b;
  return { name, source, targets, quality, backup, title, description, privacy, schedule };
}

export function restreamApi(client: AgentClient) {
  const r = client.request.bind(client);
  return {
    overview: () => r<RestreamOverview>("GET", base),
    sources: () => r<RestreamSources>("GET", `${base}/sources`),
    /** Reads some seconds of a channel: what it carries and how it would go out. */
    check: (source: RestreamSource, quality: RestreamQuality) => r<{ media: RestreamMedia; plan: RestreamPlan }>("POST", `${base}/check`, { source, quality }, 60000),
    history: async () => (await r<{ sessions: RestreamSession[] | null }>("GET", `${base}/history`)).sessions ?? [],
    addDestination: (d: DestinationInput) => r<RestreamDestination>("POST", `${base}/destinations`, d),
    saveDestination: (id: string, d: DestinationInput) => r<RestreamDestination>("PUT", `${base}/destinations/${enc(id)}`, d),
    removeDestination: (id: string) => r<void>("DELETE", `${base}/destinations/${enc(id)}`),
    /** Who else may send to it: the whole list, by their name in the panel. */
    lendDestination: (id: string, people: string[]) => r<RestreamDestination>("PUT", `${base}/destinations/${enc(id)}/people`, { people }),
    addBroadcast: (b: RestreamBroadcast) => r<RestreamBroadcastView>("POST", `${base}/broadcasts`, bodyOf(b)),
    saveBroadcast: (b: RestreamBroadcast) => r<RestreamBroadcastView>("PUT", `${base}/broadcasts/${enc(b.id)}`, bodyOf(b)),
    removeBroadcast: (id: string) => r<void>("DELETE", `${base}/broadcasts/${enc(id)}`),
    start: (id: string) => r<RestreamBroadcastView>("POST", `${base}/broadcasts/${enc(id)}/start`),
    stop: (id: string) => r<RestreamBroadcastView>("POST", `${base}/broadcasts/${enc(id)}/stop`),
    setTarget: (id: string, dest: string, off: boolean) => r<RestreamBroadcastView>("PUT", `${base}/broadcasts/${enc(id)}/targets/${enc(dest)}`, { off }),
    /** A data: URL of what goes out now; empty when there is no picture. */
    picture: async (id: string) => {
      const p = await r<{ contentType: string; data: string | null }>("GET", `${base}/broadcasts/${enc(id)}/picture`, undefined, 20000);
      return p.data ? `data:${p.contentType};base64,${p.data}` : "";
    },
    stats: async (id: string) => (await r<{ points: RestreamPoint[] | null }>("GET", `${base}/broadcasts/${enc(id)}/stats`)).points ?? [],
    apps: () => r<AppsView>("GET", `${base}/apps`),
    /** Without `secret` the saved one stays. */
    saveApps: (a: Partial<Record<"youtube" | "facebook", { id: string; secret?: string; crosspost?: boolean }>>) => r<AppsView>("PUT", `${base}/apps`, a),
    connect: (platform: string) => r<ConnectFlow>("POST", `${base}/connect`, { platform }, 30000),
    connectState: (id: string) => r<{ state: "pending" | "done" | "expired"; accounts?: RestreamAccount[] }>("GET", `${base}/connect/${enc(id)}`, undefined, 45000),
    connectToken: (token: string) => r<{ accounts: RestreamAccount[] }>("POST", `${base}/accounts/token`, { token }, 30000),
    accountPages: async (id: string) => (await r<{ pages: CrossPage[] | null }>("GET", `${base}/accounts/${enc(id)}/pages`, undefined, 30000)).pages ?? [],
    studios: async () => (await r<{ studios: RestreamStudio[] | null }>("GET", `${base}/studios`)).studios ?? [],
    inviteStudio: (id: string) => r<StudioInvite>("POST", `${base}/broadcasts/${enc(id)}/studios`),
    removeStudio: (id: string) => r<void>("DELETE", `${base}/studios/${enc(id)}`),
    license: () => r<BondingLicense>("GET", `${base}/license`),
    setLicense: (key: string) => r<BondingLicense>("PUT", `${base}/license`, { key }, 30000),
    checkLicense: () => r<BondingLicense>("POST", `${base}/license/check`, undefined, 30000),
    removeLicense: () => r<BondingLicense>("DELETE", `${base}/license`),
    removeAccount: (id: string) => r<void>("DELETE", `${base}/accounts/${enc(id)}`),
  };
}

export type RestreamApi = ReturnType<typeof restreamApi>;

// ---- platforms ----

export interface Platform {
  id: string;
  label: string;
  /** One or two letters and a colour for its tile: no logos of others. */
  mark: string;
  color: string;
  /** Its server; empty when it gives one with each key. */
  url: string;
  /** The most it takes, in kbps, when it says so. */
  maxKbps?: number;
  /** Nodo can connect an account of it. */
  account?: boolean;
}

export const PLATFORMS: readonly Platform[] = [
  { id: "youtube", label: "YouTube", mark: "Y", color: "#c4302b", url: "rtmps://a.rtmps.youtube.com:443/live2", maxKbps: 51000, account: true },
  { id: "facebook", label: "Facebook", mark: "f", color: "#1463cc", url: "rtmps://live-api-s.facebook.com:443/rtmp", account: true },
  { id: "twitch", label: "Twitch", mark: "T", color: "#7040c8", url: "rtmp://live.twitch.tv/app", maxKbps: 6000 },
  { id: "instagram", label: "Instagram", mark: "I", color: "#b8306a", url: "rtmps://live-upload.instagram.com:443/rtmp" },
  { id: "tiktok", label: "TikTok", mark: "tk", color: "#2b2b33", url: "" },
  { id: "kick", label: "Kick", mark: "K", color: "#1c7a2c", url: "" },
  { id: "x", label: "X", mark: "X", color: "#3b4452", url: "", maxKbps: 12000 },
  { id: "linkedin", label: "LinkedIn", mark: "in", color: "#0a5ea8", url: "", maxKbps: 6000 },
  { id: "trovo", label: "Trovo", mark: "tr", color: "#17705a", url: "rtmp://livepush.trovo.live/live" },
  { id: "custom", label: "Otro servidor", mark: "↗", color: "#565c66", url: "" },
];

export const platformOf = (id: string): Platform => PLATFORMS.find((p) => p.id === id) ?? PLATFORMS[PLATFORMS.length - 1]!;

// ---- what the panel says ----

/** The quality a destination really gets. */
export const qualityOf = (b: RestreamBroadcast, t: RestreamTarget): RestreamQuality => t.quality ?? b.quality;

export const isOn = (s: RestreamStatus): boolean => s.state !== "off";

/** The people watching everywhere, and whether any platform says so. */
export function viewersOf(s: RestreamStatus): { total: number; known: boolean } {
  const looks = Object.values(s.targets).filter((x) => x.look && !x.look.error);
  return { total: looks.reduce((n, x) => n + (x.look?.viewers ?? 0), 0), known: looks.length > 0 };
}

export const upKbps = (s: RestreamStatus): number => Object.values(s.targets).reduce((n, x) => n + (x.kbps ?? 0), 0);

export type HintCode =
  | "source" | "encoder" | "slow" | "noGpu" | "keyframe" | "silent" | "tooMuch" | "platformBad" | "noBackup" | "uhdLowered" | "copyInterlaced";

/** Something to look at in a broadcast that is on. `what` fills the text's holes. */
export interface Hint { code: HintCode; level: "bad" | "warn" | "tip"; what: Record<string, string | number> }

/** What is wrong or could be better, the worst first. The texts are in the panel's language, elsewhere. */
export function hintsOf(b: RestreamBroadcastView, dests: readonly RestreamDestination[]): Hint[] {
  const s = b.status;
  if (!isOn(s)) return [];
  const out: Hint[] = [];
  const name = (id: string) => dests.find((d) => d.id === id)?.name ?? id;
  const names = (ids: string[]) => ids.map(name).join(", ");
  if (s.error) out.push({ code: "source", level: "bad", what: { error: s.error } });
  for (const o of s.outputs) {
    const to = names(o.targets);
    if (o.error) out.push({ code: "encoder", level: "bad", what: { to } });
    if (o.slow) out.push({ code: "slow", level: "bad", what: { to } });
    if (o.noGpu) out.push({ code: "noGpu", level: "warn", what: {} });
    if (o.live && (o.keyframe ?? 0) > 4) out.push({ code: "keyframe", level: "warn", what: { s: Math.round(o.keyframe ?? 0), to } });
    if (o.live && o.plan.silent) out.push({ code: "silent", level: "tip", what: {} });
    if (o.plan.copy && o.plan.video.interlaced) out.push({ code: "copyInterlaced", level: "warn", what: { to } });
    const src = s.media?.video?.height ?? 0;
    if (!o.plan.copy && src > 1080 && (o.plan.video.height ?? 0) === 1080 && s.from === "main"
      && o.targets.some((id) => { const t = b.targets.find((x) => x.id === id); return t && !qualityOf(b, t).height; })) {
      out.push({ code: "uhdLowered", level: "tip", what: { src, to } });
    }
    for (const id of o.targets) {
      const p = platformOf(dests.find((d) => d.id === id)?.platform ?? "");
      if (p.maxKbps && (o.kbps ?? 0) > p.maxKbps * 1.1) out.push({ code: "tooMuch", level: "warn", what: { to: name(id), kbps: o.kbps ?? 0, max: p.maxKbps } });
    }
  }
  for (const [id, t] of Object.entries(s.targets)) {
    if (t.look?.health === "bad") out.push({ code: "platformBad", level: "warn", what: { to: name(id), why: (t.look.issues ?? []).join(", ") } });
  }
  if (!b.backup.source.id && !b.backup.clip) out.push({ code: "noBackup", level: "tip", what: {} });
  const rank = { bad: 0, warn: 1, tip: 2 };
  return out.sort((x, y) => rank[x.level] - rank[y.level]);
}

const CODE_RE = /^([a-z]+)(?:: ([\s\S]*))?$/;

/** The server's code for a failed platform request ("account", "api", "quota"…) and its detail. */
export function faultOf(e: unknown): { code: string; detail: string } | null {
  if (!(e instanceof AgentError) || !e.detail) return null;
  return splitFault(e.detail);
}

export function splitFault(text: string): { code: string; detail: string } | null {
  const m = CODE_RE.exec(text);
  return m?.[1] ? { code: m[1], detail: m[2] ?? "" } : null;
}

// ---- statistics ----

export interface Totals { sessions: number; seconds: number; bytes: number; retries: number; peak: number; backup: number }

const secondsOf = (s: RestreamSession) => Math.max(0, (Date.parse(s.to) - Date.parse(s.from)) / 1000);

export function sessionsSince(list: readonly RestreamSession[], days: number, now: number): RestreamSession[] {
  return days <= 0 ? [...list] : list.filter((s) => Date.parse(s.to) > now - days * 86400000);
}

export function totalsOf(list: readonly RestreamSession[]): Totals {
  const t: Totals = { sessions: list.length, seconds: 0, bytes: 0, retries: 0, peak: 0, backup: 0 };
  for (const s of list) {
    t.seconds += secondsOf(s);
    t.backup += s.backup;
    t.peak = Math.max(t.peak, s.peak);
    for (const x of s.targets ?? []) {
      t.bytes += x.bytes;
      t.retries += x.retries;
    }
  }
  return t;
}

export interface PlatformTotals { platform: string; seconds: number; bytes: number; retries: number; peak: number }

/** What each platform got, the one with the most time first. */
export function byPlatform(list: readonly RestreamSession[]): PlatformTotals[] {
  const all = new Map<string, PlatformTotals>();
  for (const x of list.flatMap((s) => s.targets ?? [])) {
    const id = platformOf(x.platform).id;
    const t = all.get(id) ?? { platform: id, seconds: 0, bytes: 0, retries: 0, peak: 0 };
    t.seconds += x.seconds;
    t.bytes += x.bytes;
    t.retries += x.retries;
    t.peak = Math.max(t.peak, x.peak);
    all.set(id, t);
  }
  return [...all.values()].sort((a, b) => b.seconds - a.seconds);
}

/** Hours on the air of each of the last days: a session over midnight counts in both. */
export function hoursByDay(list: readonly RestreamSession[], days: number, now: Date): { day: Date; hours: number }[] {
  return Array.from({ length: days }, (_, i) => {
    const day = new Date(now.getFullYear(), now.getMonth(), now.getDate() - (days - 1 - i));
    const end = new Date(day.getFullYear(), day.getMonth(), day.getDate() + 1).getTime();
    const ms = list.reduce((n, s) => n + Math.max(0, Math.min(end, Date.parse(s.to)) - Math.max(day.getTime(), Date.parse(s.from))), 0);
    return { day, hours: ms / 3600000 };
  });
}

/** "2 h 05 min", "14 min", "40 s" */
export function duration(seconds: number): string {
  const s = Math.max(0, Math.round(seconds));
  if (s < 60) return `${s} s`;
  const m = Math.floor(s / 60);
  if (m < 60) return `${m} min`;
  return `${Math.floor(m / 60)} h ${String(m % 60).padStart(2, "0")} min`;
}

export function bytesText(n: number): string {
  const units = ["B", "kB", "MB", "GB", "TB"];
  let i = 0;
  let v = n;
  for (; v >= 1000 && i < units.length - 1; i++) v /= 1000;
  return `${v.toLocaleString("es", { maximumFractionDigits: v >= 100 || i < 2 ? 0 : 1 })} ${units[i]}`;
}

/** "4,5 Mbps", "800 kbps" */
export const rateText = (kbps: number): string =>
  kbps >= 1000 ? `${(kbps / 1000).toLocaleString("es", { maximumFractionDigits: 1 })} Mbps` : `${Math.round(kbps)} kbps`;

/** "1080p", "720p50", "720×1280" for a vertical one. */
export function sizeText(v: RestreamVideo | undefined): string {
  if (!v?.height) return "—";
  if (v.width && v.width < v.height) return `${v.width}×${v.height}`;
  const fps = Math.round(v.fps ?? 0);
  return `${v.height}p${fps > 30 ? fps : ""}`;
}

export function emptyBroadcast(): RestreamBroadcast {
  return {
    id: "", name: "", source: { kind: "service", id: "" }, targets: [], quality: { mode: "auto" },
    backup: { source: { kind: "service", id: "" }, clip: "card", text: "" }, title: "", description: "", privacy: "public", schedule: [],
  };
}
