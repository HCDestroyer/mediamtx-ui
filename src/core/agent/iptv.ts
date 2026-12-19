import type { AgentClient } from "./api";

/** Subscriber IPTV server of the agent (module `iptv`): lines, packages, bouquets, categories and the Xtream API. */

export type IptvState = "pendiente" | "activo" | "corte" | "baja";
export type IptvKind = "hogar" | "sitio";
export type IptvAccess = "" | "fibra" | "inalambrico";

export interface IptvCategory { id: number; name: string; sort: number; kids?: boolean }

export type MessageKind = "evento" | "banner" | "recordatorio" | "anuncio";
export type MessageTarget = "todos" | "paquete" | "zona" | "estado" | "abonado";
/** A message on the TVs (plan §4.11), to whom and when, and how it went. */
/** Where a banner or a reminder shows: a side, a corner or the middle. */
export type MessagePosition =
  | "arriba-izquierda" | "arriba" | "arriba-derecha"
  | "izquierda" | "centro" | "derecha"
  | "abajo-izquierda" | "abajo" | "abajo-derecha";

/** The screen's places in reading order, as the 3 × 3 picker lays them out. */
export const MESSAGE_POSITIONS: MessagePosition[] = [
  "arriba-izquierda", "arriba", "arriba-derecha",
  "izquierda", "centro", "derecha",
  "abajo-izquierda", "abajo", "abajo-derecha",
];

export interface IptvMessage {
  id: number;
  kind: MessageKind;
  title: string;
  text?: string;
  /** The live event's channel (service id) and when it begins (unix). */
  channel?: string;
  eventAt?: number;
  starts?: number;
  ends?: number;
  /** Hours of the day, "HH:MM", both or none. */
  from?: string;
  to?: string;
  maxPerDay?: number;
  target: MessageTarget;
  targetValue?: string;
  kids?: boolean;
  /** A banner: seconds it stays up (0 or absent: the TV's own, 10). */
  seconds?: number;
  /** A banner or a reminder: where it shows; absent, the kind's own place. */
  position?: MessagePosition;
  /** Hash of its picture, when it has one. */
  image?: string;
  /** Shown a single time on each TV: at once on those that are on, and on the others when they start. */
  once?: boolean;
  /** How many TVs saw a single-time message. */
  reach?: number;
  active: boolean;
  created: number;
  updated: number;
  shown: number;
  closed: number;
  watched: number;
}

/** Whether a message is meant for a subscriber: the server's rule, for the subscriber's sheet. */
export function messageFor(m: Pick<IptvMessage, "target" | "targetValue">, s: Pick<IptvSubscriber, "id" | "username" | "zone" | "state" | "overdue" | "packageId">): boolean {
  const v = m.targetValue ?? "";
  switch (m.target) {
    case "todos": return true;
    case "paquete": return String(s.packageId ?? "") === v;
    case "zona": return (s.zone ?? "").trim().toLowerCase() === v.toLowerCase();
    case "estado": return (s.state === "corte" ? "corte" : s.overdue ? "moroso" : s.state) === v;
    case "abonado": return String(s.id) === v || s.username === v;
  }
  return false;
}

/** Whether a message is on now: active, between its dates and hours; a live event until an hour after it begins. */
export function messageLive(m: Pick<IptvMessage, "active" | "kind" | "starts" | "ends" | "eventAt" | "from" | "to">, now = new Date()): boolean {
  const u = now.getTime() / 1000;
  if (!m.active || (m.starts && u < m.starts) || (m.ends && u >= m.ends)) return false;
  if (m.kind === "evento" && u > (m.eventAt ?? 0) + 3600) return false;
  if (m.from && m.to) {
    const hm = `${String(now.getHours()).padStart(2, "0")}:${String(now.getMinutes()).padStart(2, "0")}`;
    return m.from <= m.to ? hm >= m.from && hm < m.to : hm >= m.from || hm < m.to;
  }
  return true;
}

export interface IptvChannel {
  serviceId: string;
  streamId: number;
  categoryId?: number;
  epgId?: string;
  logo?: string;
  name: string;
  number?: number;
  running: boolean;
  hidden: boolean;
}

export interface IptvBouquet { id: number; name: string; sort: number; channels: string[] }

export interface IptvPackage {
  id: number;
  name: string;
  screens: number;
  /** 0 means screens + 2. */
  maxDevices: number;
  bouquets: number[];
  active: boolean;
  /** Set for plans that come from Argos: read only in the panel. */
  argosPlanId?: string;
  companyId?: string;
  version?: number;
  /** Service a TV of this package opens when switched on, unless the TV has its own. Set with setPackageStart. */
  startChannel?: string;
  /** The start channel wins over the viewer's last channel at every switch-on. */
  startAlways?: boolean;
  /** Price per cycle in cents, for the subscribers Nodo bills. Set with setPackagePrice. */
  price?: number;
}

export type BillingStatus = "al_dia" | "moroso" | "corte";
export type PayMethod = "efectivo" | "deposito" | "transferencia" | "tarjeta" | "otro";

/** A line of a subscriber's ledger; amounts in cents. */
export interface IptvMovement {
  id: number;
  kind: "cargo" | "pago" | "ajuste";
  amount: number;
  period?: string;
  method?: PayMethod;
  note?: string;
  at: number;
  actor?: string;
}

/** A subscriber's billing by Nodo (Argos bills the linked ones). */
export interface IptvBilling {
  enabled: boolean;
  day?: number;
  grace?: number;
  since?: number;
  price: number;
  balance: number;
  status: BillingStatus;
  dueAt?: number;
  cutAt?: number;
  nextChargeAt?: number;
  autoCut?: boolean;
  movements: IptvMovement[];
}

/** Cents as the panel writes money: "Q 150.00". */
export function formatMoney(cents: number, currency = "GTQ"): string {
  const sym = ({ GTQ: "Q", USD: "US$", MXN: "$", EUR: "€" } as Record<string, string>)[currency] ?? currency;
  const sign = cents < 0 ? "-" : "";
  const abs = Math.abs(Math.round(cents));
  const whole = Math.floor(abs / 100).toString().replace(/\B(?=(\d{3})+(?!\d))/g, ",");
  return `${sign}${sym} ${whole}.${String(abs % 100).padStart(2, "0")}`;
}

/** A ledger line in the month's collections, with its subscriber. */
export interface IptvReportLine extends IptvMovement {
  subscriberId: number;
  username: string;
  name?: string;
}

/** The month's collections of the subscribers Nodo bills. Amounts in cents; billed, overdue, cut and owed are now. */
export interface IptvReport {
  from: string;
  to: string;
  currency: string;
  charged: number;
  paid: number;
  adjusted: number;
  byMethod: Partial<Record<PayMethod, number>>;
  billed: number;
  overdue: number;
  cut: number;
  owed: number;
  lines: IptvReportLine[];
}

/** What a line does to the balance: a charge adds, a payment takes away, an adjustment goes with its sign. */
export function effectOf(line: Pick<IptvMovement, "kind" | "amount">): number {
  return line.kind === "pago" ? -Math.abs(line.amount) : line.amount;
}

const cents = (n: number) => `${n < 0 ? "-" : ""}${Math.floor(Math.abs(n) / 100)}.${String(Math.abs(n) % 100).padStart(2, "0")}`;

/** One CSV cell of free text: quoted when needed, and kept as text when a spreadsheet would run it as a formula. */
export function csvText(v: string): string {
  const safe = /^[=+\-@\t\r]/.test(v) ? `'${v}` : v;
  return /[",\n\r;]/.test(safe) ? `"${safe.replace(/"/g, '""')}"` : safe;
}

/**
 * The month's collections as a spreadsheet (CSV that Excel and LibreOffice open as is): one row per movement, the
 * amount with its effect on the balance. Text that a spreadsheet would run as a formula is kept as text.
 */
export function reportCsv(rep: IptvReport, labels: { kinds: Record<string, string>; methods: Record<string, string>; header: readonly string[] }): string {
  const text = csvText;
  const when = (at: number) => {
    const d = new Date(at * 1000);
    const p = (n: number) => String(n).padStart(2, "0");
    return `${d.getFullYear()}-${p(d.getMonth() + 1)}-${p(d.getDate())} ${p(d.getHours())}:${p(d.getMinutes())}`;
  };
  const rows = rep.lines.map((l) => [
    when(l.at), text(l.name || l.username), text(l.username), labels.kinds[l.kind] ?? l.kind, l.period ?? "",
    l.method ? labels.methods[l.method] ?? l.method : "", cents(effectOf(l)), text(l.note ?? ""), text(l.actor || "Nodo"),
  ].join(","));
  return "\uFEFF" + [labels.header.join(","), ...rows].join("\r\n") + "\r\n";
}

/** Reads "150", "150.5", "1,500.50" or "150,50" as cents; null when it is not an amount. */
export function parseMoney(text: string): number | null {
  let v = text.trim().replace(/^(Q|US\$|\$|€)\s*/i, "");
  if (/^\d+,\d{1,2}$/.test(v)) v = v.replace(",", ".");
  v = v.replace(/,/g, "");
  if (!/^\d+(\.\d{1,2})?$/.test(v)) return null;
  const [whole, frac = ""] = v.split(".");
  return Number(whole) * 100 + Number(frac.padEnd(2, "0"));
}

export interface IptvSubscriber {
  id: number;
  username: string;
  password?: string;
  name?: string;
  contact?: string;
  zone?: string;
  note?: string;
  kind: IptvKind;
  /** How it reaches the network; empty = by the network its equipment calls from. */
  access?: IptvAccess;
  /** How a device starts when nobody chooses (password shortcut, pairing); empty = automatic. */
  deviceDefaults?: { mode?: "stb" | "app"; delivery?: string; fallback?: string };
  state: IptvState;
  overdue: boolean;
  packageId?: number;
  bouquets: number[];
  /** 0 or absent: the package's. */
  screens?: number;
  /** Unix seconds; 0 or absent: never. */
  expiresAt?: number;
  argosServiceId?: string;
  argosClientId?: string;
  /** The reseller that holds the line; absent for the operator's own. */
  owner?: string;
  /** A reseller's trial line not renewed yet. */
  trial?: boolean;
  version?: number;
  created: number;
  updated: number;
  firstLogin?: number;
  lastSeen?: number;
  lastIp?: string;
}

export interface IptvSummary {
  subscribers: number;
  active: number;
  overdue: number;
  cut: number;
  pending: number;
  linked: number;
  streams: number;
  listening: boolean;
  /** The listener's ports and whether each opened. */
  ports?: Array<{ port: number; main?: boolean; up: boolean; error?: string }>;
  devicesPending?: number;
  devices?: number;
  /** Zones whose TVs look worse in the last two days than in the week before. */
  zonesWorse?: number;
}

export interface IptvSession { subscriberId: number; username: string; channel: string; ip: string; agent?: string; kind: "ts" | "hls"; since: number }

/** How often a block turned someone away since the agent started. */
export interface BlockHit { rule: string; kind: "ip" | "agent"; hits: number; last: number; from?: string }

export interface IptvArgos {
  enabled: boolean;
  /** "set" when the agent has one; the values are never sent to the panel. */
  token?: string;
  secret?: string;
  allowIps?: string[];
  url?: string;
  outToken?: string;
  outSecret?: string;
  companyId?: string;
}

/** An account subscribers pay into, shown on the TV's payment screen. */
export interface IptvPayAccount { bank: string; kind?: string; number: string; holder?: string }
/** How subscribers pay: Argos's own data wins for its subscribers, field by field. */
export interface IptvPayment { instructions?: string; accounts?: IptvPayAccount[]; qr?: string; qrImage?: string; currency?: string }

export interface IptvConfig { listen: string;
  /** More ports of the same listener (players behind a network that allows only 80, an old panel's port). */
  extraPorts?: number[];
  /** How subscribers reach this server from outside (reverse proxy, NAT): lists and links are built with them. */
  publicUrls?: string[];
  /** Catalog ids of the servers «Otro servidor» may open through this Nodo (each authorized by the Nodo service). */
  xtreamRelay?: string[];
  /** What the Nodo service said about each relay server (answers only). */
  xtreamRelayState?: { id: string; name?: string; allowed: boolean; until?: number; code?: string; message?: string; checkedAt?: number }[];
  /** This Nodo's license from the Nodo service; "set" when there is one, "-" to remove it. */
  license?: string;
  /** Addresses (or networks) and players (pieces of the User-Agent) kept out of the subscribers' listener. */
  blocks?: { ips?: string[]; agents?: string[] }; serverName?: string; supportPhone?: string;
  /** Logos in black and white for every player: Nodo greys its gallery's, its apps the outside ones. */
  monoLogos?: boolean;
  /** Stream id of the operator's channel a subscriber cut for not paying can still watch; absent or 0: none. */
  cutChannel?: number; payment?: IptvPayment; multicastNetworks?: string[]; wirelessNetworks?: string[]; argos: IptvArgos;
  /** XMLTV addresses (plain or .gz) for the guide of the days ahead; the EIT gives now and next. */
  guideSources?: string[];
  /** Alerts outside the panel; the bot token reads "set" ("-" takes it away). */
  alerts?: IptvAlerts }

export interface IptvAlerts { telegramToken?: string; telegramChat?: string; webhook?: string; zones: boolean; devices: boolean; channels?: boolean }

/** How the last import of the XMLTV guides went (GET /api/v1/iptv/guide). */
export interface GuideState {
  fetched?: number;
  programmes: number;
  channels: number;
  /** Channels with no imported guide that take the days ahead from their own signal (EIT schedule). */
  signal?: number;
  unmatched: string[];
  /** In order: the first is the base; each next one gives only the channels the ones before lack (`channels`). */
  sources: Array<{ url: string; programmes: number; channels?: number; error?: string }>;
  running?: boolean;
}

export type DeviceState = "pendiente" | "habilitado" | "preasignado";
export type Delivery = "multicast" | "http-ts" | "hls";
export const DELIVERIES: Delivery[] = ["multicast", "http-ts", "hls"];

export interface IptvDevice {
  id: number;
  code: string;
  mac?: string;
  serial?: string;
  installId?: string;
  kind: string;
  model?: string;
  appVersion?: string;
  mode: "stb" | "app";
  state: DeviceState;
  subscriberId?: number;
  username?: string;
  subscriberName?: string;
  label?: string;
  delivery?: Delivery | "";
  fallback?: Delivery | "";
  startChannel?: string;
  kids: boolean;
  tests: Partial<Record<Delivery, boolean>>;
  ip?: string;
  lastIp?: string;
  lastSeen?: number;
  created: number;
  enabledAt?: number;
  conflicts?: number;
  conflictIp?: string;
  conflictAt?: number;
  /** Room number when the device belongs to a site (hotel). */
  room?: string;
  /** "inalambrico" when the device is on a wireless link. */
  link?: string;
  /** The TV's last network report. */
  net?: IptvNetReport;
}

/** What a TV measures on its link to Nodo and while it plays; counters are since the app started. */
export interface IptvNetReport {
  downMbps: number;
  rttMs: number;
  jitterMs: number;
  segMbps?: number;
  openMs?: number;
  opens?: number;
  stalls?: number;
  recoveries?: number;
  watchedMin?: number;
  steady?: boolean;
  /** What plays the picture on the TV: its own player, hls.js or the browser's. */
  player?: "nativo" | "hlsjs" | "sistema";
  at: number;
}

export type NetQuality = "good" | "fair" | "bad";

/**
 * netQuality sums a report up for the panel. Bad: the picture stops often (more than 6 times an hour watched), the
 * app had to reopen channels 3 times, the link is slow (under 6 Mbps), shaky (over 80 ms of jitter) or a channel
 * takes over 6 s to open. Fair: some of that, milder.
 */
export function netQuality(n: IptvNetReport): NetQuality {
  const hours = Math.max((n.watchedMin ?? 0) / 60, 1);
  const stallsPerHour = (n.stalls ?? 0) / hours;
  const slow = n.downMbps > 0 && n.downMbps < 6;
  if (stallsPerHour > 6 || (n.recoveries ?? 0) >= 3 || slow || n.jitterMs > 80 || (n.openMs ?? 0) > 6000) return "bad";
  if (stallsPerHour > 1 || (n.recoveries ?? 0) > 0 || (n.downMbps > 0 && n.downMbps < 15) || n.jitterMs > 30 || (n.openMs ?? 0) > 3000) return "fair";
  return "good";
}

/** Why a TV's report is not good, worst first: the words the panel shows. */
export type NetIssue = "stalls" | "reopens" | "slow" | "shaky" | "slowOpen";

export function netIssues(n: IptvNetReport): NetIssue[] {
  const hours = Math.max((n.watchedMin ?? 0) / 60, 1);
  const out: NetIssue[] = [];
  if ((n.stalls ?? 0) / hours > 1) out.push("stalls");
  if ((n.recoveries ?? 0) > 0) out.push("reopens");
  if (n.downMbps > 0 && n.downMbps < 15) out.push("slow");
  if (n.jitterMs > 30) out.push("shaky");
  if ((n.openMs ?? 0) > 3000) out.push("slowOpen");
  return out;
}

/** What to do about a TV's link, in one line: by its issues and whether it is on a wireless link. */
export type NetAdvice = "none" | "radio" | "wifi" | "plan" | "line" | "delivery";

export function netAdvice(n: IptvNetReport, wireless: boolean): NetAdvice {
  const issues = netIssues(n);
  if (issues.length === 0) return "none";
  const slow = issues.includes("slow");
  const shaky = issues.includes("shaky") || issues.includes("stalls") || issues.includes("reopens");
  if (wireless && shaky) return "radio"; // the subscriber's radio link drops packets
  if (slow && n.downMbps < 6) return "plan"; // not enough bandwidth for TV on this link
  if (shaky && n.rttMs > 0 && n.rttMs < 15 && !slow) return "wifi"; // a short path that still shakes: the home Wi-Fi
  if (shaky) return "line";
  return issues.includes("slowOpen") ? "delivery" : "plan";
}

export interface QualityRow { device: IptvDevice; quality: NetQuality | "none"; stale: boolean; score: number }

/** The TVs from worst to best: bad, fair, good, then those with no report; inside each, the most stalls first. */
/** The Android app the node offers to its TVs (GET /api/v1/iptv/app); versionCode 0 when none was uploaded. */
export interface AppRelease {
  package: string;
  versionCode: number;
  versionName: string;
  size: number;
  sha256: string;
  uploaded: number;
}

/** The device kinds that run Nodo's Android app, the ones an uploaded APK updates. */
export const ANDROID_KINDS: ReadonlySet<string> = new Set(["android_tv", "fire_tv", "android_movil"]);

/** How many Android TVs run each app version, and how many are not on the offered one yet. */
export function appVersions(devices: IptvDevice[], release: AppRelease | null): { versions: Array<[string, number]>; behind: number } {
  const counts = new Map<string, number>();
  let behind = 0;
  for (const d of devices) {
    if (!ANDROID_KINDS.has(d.kind) || !d.appVersion) continue;
    counts.set(d.appVersion, (counts.get(d.appVersion) ?? 0) + 1);
    if (release?.versionCode && d.appVersion !== release.versionName) behind++;
  }
  const versions = [...counts].sort((a, b) => b[0].localeCompare(a[0], undefined, { numeric: true }));
  return { versions, behind };
}

export function qualityRows(devices: IptvDevice[], nowSec = Date.now() / 1000): QualityRow[] {
  const rank = { bad: 0, fair: 1, good: 2, none: 3 } as const;
  return devices
    .filter((d) => d.state === "habilitado")
    .map((d): QualityRow => {
      const n = d.net;
      const quality: QualityRow["quality"] = n ? netQuality(n) : "none";
      const hours = n ? Math.max((n.watchedMin ?? 0) / 60, 1) : 1;
      return { device: d, quality, stale: !!n && nowSec - n.at > 86_400, score: n ? (n.stalls ?? 0) / hours + (n.recoveries ?? 0) * 2 + n.jitterMs / 40 : 0 };
    })
    .sort((a, b) => rank[a.quality] - rank[b.quality] || b.score - a.score);
}

/** Each day, the TVs that reported counted by their worst report; each zone, its TVs by their worst day. */
export interface QualityDay { day: string; good: number; fair: number; bad: number }
export interface QualityZone { zone: string; tvs: number; good: number; fair: number; bad: number }
/** A zone whose TVs look worse in the last two days than in the week before; shares are 0–1. */
export interface ZoneTrend { zone: string; badTvs: number; tvs: number; recent: number; before: number; beforeTvs: number }
export interface QualityHistory { days: QualityDay[]; zones: QualityZone[]; worse?: ZoneTrend[] }

/** A channel's signal in the last days: minutes with and without it, the cuts, and one entry per day. */
export interface ChannelAvailability {
  channel: string;
  name: string;
  up: number;
  down: number;
  cuts: number;
  available: number;
  days: Array<{ day: string; up: number; down: number }>;
}
export interface AvailabilityReport { days: number; from: string; available: number; channels: ChannelAvailability[] }

/** Who watches now: everyone, how many homes, and by channel with how each one gets it (ts, hls, multicast). */
export interface LiveAudience {
  viewers: number;
  subscribers: number;
  at: number;
  channels: Array<{ channel: string; name: string; viewers: number; kinds: Record<string, number> }>;
}

/** A channel in the audience report: hours watched by everyone together, its share of all, the most at once. */
export interface AudienceChannel { channel: string; name: string; hours: number; share: number; peak: number; peakAt?: number }
/** Who watched what in the last days; byHour is the average viewers at each hour of the day. */
export interface AudienceReport {
  days: number;
  from: string;
  since?: string;
  hours: number;
  peak: number;
  channels: AudienceChannel[];
  byHour: number[];
  daily: Array<{ day: string; hours: number }>;
  unwatched: string[];
}

export interface ArgosNotice {
  id: number;
  path: string;
  what: string;
  created: number;
  attempts: number;
  nextAt?: number;
  doneAt?: number;
  failed: boolean;
  lastError?: string;
}

export interface ArgosSync {
  started?: number;
  finished?: number;
  full: boolean;
  read: number;
  applied: number;
  error?: string;
  unknown: string[];
  missing: string[];
  problems: string[];
}

export interface ArgosOutbox { pending: number; failed: number; sentDay: number; items: ArgosNotice[] }

export interface PackageGroups {
  package: string;
  groups: Array<{ channel: string; name: string; streamId?: number; ip: string; port: number; rtp?: boolean }>;
  /** Addresses merged where they follow each other: 239.10.0.1-239.10.0.20. */
  ranges: string[];
  /** Channels of the package with no multicast group. */
  missing: string[];
  /** Most groups an ONT of the package may join at once: its screens. */
  maxGroups: number;
  /** Subscribers of the package with their own screens: their ONT needs that maximum. */
  exceptions: Array<{ username: string; name?: string; screens: number }>;
}

/** CSV of a package's groups for the OLT: canal,stream_id,grupo,puerto,protocolo. */
export function groupsCsv(g: PackageGroups): string {
  const q = (s: string) => (/[",\n]/.test(s) ? `"${s.replace(/"/g, '""')}"` : s);
  return ["canal,stream_id,grupo,puerto,protocolo", ...g.groups.map((x) => [q(x.name), x.streamId ?? "", x.ip, x.port, x.rtp ? "rtp" : "udp"].join(","))].join("\n") + "\n";
}

export interface IptvSite {
  subscriberId: number;
  username: string;
  name?: string;
  state: IptvState;
  networks: string[];
  autoEnable: boolean;
  welcome?: string;
  rooms: number;
  waiting: number;
}

/** A device counts as on when it called in the last 10 minutes (the app checks in every 5). */
export function isOnline(d: Pick<IptvDevice, "lastSeen">, nowSec = Date.now() / 1000): boolean {
  return Boolean(d.lastSeen && nowSec - d.lastSeen < 600);
}

/** Rooms in the order a hotel reads them: 101, 102, 201, Suite 1. */
export function byRoom<T extends Pick<IptvDevice, "room" | "label" | "code">>(list: T[]): T[] {
  const key = (d: T) => d.room || "\uffff" + (d.label || d.code);
  return [...list].sort((a, b) => key(a).localeCompare(key(b), "es", { numeric: true }));
}

export interface DeviceConfig {
  subscriberId: number;
  mode?: "stb" | "app";
  label?: string;
  delivery?: Delivery | "";
  fallback?: Delivery | "";
  startChannel?: string;
  kids?: boolean;
  room?: string;
}

/** Whether a device may use a delivery: Apple and Roku only HLS; when it tested them, only one that worked (same rule as the agent). */
export function canDeliver(d: Pick<IptvDevice, "kind" | "tests">, delivery: Delivery): boolean {
  if ((d.kind === "ios" || d.kind === "roku") && delivery !== "hls") return false;
  const tested = Object.keys(d.tests ?? {}).length > 0;
  return tested ? d.tests[delivery] === true : true;
}

/** The delivery an operator starts from: multicast only when the device proved it reaches it and is not on a wireless link (same rule as the agent). */
export function defaultDelivery(d: Pick<IptvDevice, "kind" | "tests" | "link">): Delivery {
  const multicastOk = d.tests?.multicast === true && d.link !== "inalambrico";
  return DELIVERIES.find((x) => (x !== "multicast" || multicastOk) && canDeliver(d, x)) ?? (d.kind === "ios" || d.kind === "roku" ? "hls" : "http-ts");
}

/** Spaced pairing codes are easier to read out over the phone. */
export function normalizeCode(s: string): string {
  const c = s.toUpperCase().replace(/[^A-Z0-9]/g, "");
  return c.length === 8 ? `${c.slice(0, 4)}-${c.slice(4)}` : s.trim().toUpperCase();
}

export interface IptvImportReport {
  dryRun: boolean;
  categories: number;
  bouquets: number;
  channelsMatched: number;
  lines: number;
  linesSkipped: number;
  unmatched: Array<{ id: string; name: string }>;
  matches: Record<string, string>;
  /** Every old live stream not matched exactly: by a similar name, by hand, or with no service. Older agents omit it. */
  review?: IptvReviewStream[];
  /** The panel users of the dump that own lines, with their credits; they become resellers. Older agents omit it. */
  resellers?: Array<{ username: string; credits: number; lines: number; exists?: boolean }>;
  errors: string[];
}

export interface IptvReviewStream {
  id: string;
  name: string;
  /** The service it goes to; absent: left out. */
  service?: string;
  why?: "similar" | "manual";
  /** How alike the names are, in percent, for why = "similar". */
  score?: number;
}

/** What the operator chose for a stream to review: a service id, "-" to leave it out, or nothing (as reported). */
export function reviewChoice(row: IptvReviewStream, map: Record<string, string>): string {
  return map[row.id] ?? row.service ?? "";
}

/**
 * The services already given to a stream: matched exactly, or chosen for a review row. A row may still take any
 * other service, or keep its own.
 */
export function takenServices(rows: IptvReviewStream[], matches: Record<string, string>, map: Record<string, string>): Set<string> {
  const reviewed = new Set(rows.map((r) => r.id));
  const taken = new Set<string>();
  for (const [old, svc] of Object.entries(matches)) if (!reviewed.has(old)) taken.add(svc);
  for (const r of rows) {
    const c = reviewChoice(r, map);
    if (c && c !== "-") taken.add(c);
  }
  return taken;
}

/** Counts of one kind of item in a catalog import. */
export interface CatalogCounts {
  created: number;
  updated: number;
  unchanged: number;
  skipped: number;
  removed: number;
}

/** What importing a catalog file did, or would do (dryRun). */
export interface CatalogReport {
  dryRun: boolean;
  mode: "merge" | "replace";
  categories: CatalogCounts;
  channels: CatalogCounts;
  bouquets: CatalogCounts;
  packages: CatalogCounts;
  logos: CatalogCounts;
  /** Channels whose service id is not here, given to the service of the most similar name. */
  matched: Array<{ serviceId: string; name: string; service: string; serviceName: string; score: number }>;
  /** Channels whose service is not here: left out. */
  missing: Array<{ serviceId: string; name: string }>;
  warnings: string[];
}

/** The parts of a catalog file the panel reads before sending it. */
export interface CatalogFile {
  format?: string;
  categories?: unknown[];
  channels?: unknown[];
  bouquets?: unknown[];
  packages?: unknown[];
  logos?: unknown[];
}

export const CATALOG_KINDS = ["categories", "channels", "bouquets", "packages", "logos"] as const;

/** How many items a report would add, change or remove. */
export function catalogChanges(rep: CatalogReport): number {
  return CATALOG_KINDS.reduce((n, k) => n + rep[k].created + rep[k].updated + rep[k].removed, 0);
}

const enc = encodeURIComponent;
const base = "/api/v1/iptv";

export function iptvApi(client: AgentClient) {
  const r = client.request.bind(client);
  return {
    config: () => r<IptvConfig>("GET", `${base}/config`),
    saveConfig: (c: IptvConfig) => r<IptvConfig>("PUT", `${base}/config`, c),
    /** The Nodo service's catalog for the saved license: names and logos, never addresses. */
    relayCatalog: () => r<{ servers: { id: string; name: string; logo?: string }[]; error?: string }>("GET", `${base}/relay-catalog`),
    /** New token and secret for Argos → Nodo, returned this once. */
    rotateArgos: () => r<{ token: string; secret: string }>("POST", `${base}/argos/secrets`),
    summary: () => r<IptvSummary>("GET", `${base}/summary`),
    sessions: () => r<IptvSession[]>("GET", `${base}/sessions`),
    kick: (subscriberId: number) => r<void>("DELETE", `${base}/sessions/${subscriberId}`),
    channels: () => r<IptvChannel[]>("GET", `${base}/channels`),
    /** A subscriber's playlist links, with the list key in place of the password (made the first time). */
    blockHits: () => r<BlockHit[]>("GET", `${base}/blocks/hits`),
    lists: (id: number, origin = 0) => r<ListLinks>("GET", `${base}/subscribers/${id}/lists?origin=${origin}`),
    /** A new list key: lists downloaded before stop working. */
    rotateListKey: (id: number, origin = 0) => r<ListLinks>("POST", `${base}/subscribers/${id}/lists/key?origin=${origin}`),
    /** The playlist itself, as text. */
    listFile: (id: number, type: "m3u_plus" | "m3u", output: "ts" | "m3u8" = "ts", origin = 0) => r<string>("GET", `${base}/subscribers/${id}/lists/file?type=${type}&output=${output}&origin=${origin}`),
    logos: () => r<IptvLogo[]>("GET", `${base}/logos`),
    /** Uploads up to 40 pictures (base64 or data: URLs); each answers with its logo or why it was refused. */
    uploadLogos: (files: Array<{ name: string; data: string }>) => r<Array<{ name: string; logo?: IptvLogo; error?: string }>>("POST", `${base}/logos`, { files }, 120_000),
    renameLogo: (id: number, name: string) => r<void>("PUT", `${base}/logos/${id}`, { name }),
    deleteLogo: (id: number) => r<void>("DELETE", `${base}/logos/${id}`),
    autoLogos: (o: { template?: string; overwrite?: boolean; dryRun: boolean; exclude?: string[] }) => r<AutoLogoReport>("POST", `${base}/logos/auto`, o, 150_000),
    saveChannel: (c: Pick<IptvChannel, "serviceId" | "streamId" | "categoryId" | "epgId" | "logo">) => r<IptvChannel>("PUT", `${base}/channels/${enc(c.serviceId)}`, c),
    categories: () => r<IptvCategory[]>("GET", `${base}/categories`),
    saveCategory: (c: Partial<IptvCategory> & { name: string }) => (c.id ? r<IptvCategory>("PUT", `${base}/categories/${c.id}`, c) : r<IptvCategory>("POST", `${base}/categories`, c)),
    deleteCategory: (id: number) => r<void>("DELETE", `${base}/categories/${id}`),
    bouquets: () => r<IptvBouquet[]>("GET", `${base}/bouquets`),
    saveBouquet: (b: Partial<IptvBouquet> & { name: string; channels: string[] }) => (b.id ? r<IptvBouquet>("PUT", `${base}/bouquets/${b.id}`, b) : r<IptvBouquet>("POST", `${base}/bouquets`, b)),
    deleteBouquet: (id: number) => r<void>("DELETE", `${base}/bouquets/${id}`),
    packages: () => r<IptvPackage[]>("GET", `${base}/packages`),
    savePackage: (p: Partial<IptvPackage> & { name: string }) => (p.id ? r<IptvPackage>("PUT", `${base}/packages/${p.id}`, p) : r<IptvPackage>("POST", `${base}/packages`, p)),
    deletePackage: (id: number) => r<void>("DELETE", `${base}/packages/${id}`),
    /** Allowed on Argos packages too: the start channel belongs to Nodo. */
    setPackageStart: (id: number, startChannel: string, startAlways: boolean) => r<IptvPackage>("PUT", `${base}/packages/${id}/start`, { startChannel, startAlways }),
    setPackagePrice: (id: number, price: number) => r<IptvPackage>("PUT", `${base}/packages/${id}/price`, { price }),
    billing: (id: number) => r<IptvBilling>("GET", `${base}/subscribers/${id}/billing`),
    /** The month's collections; month is YYYY-MM, empty for this month. */
    report: (month = "") => r<IptvReport>("GET", `${base}/billing/report${month ? `?month=${enc(month)}` : ""}`),
    /** day 1 to 28 turns billing on; 0 turns it off (the ledger stays). */
    setBilling: (id: number, day: number, grace: number) => r<IptvBilling>("PUT", `${base}/subscribers/${id}/billing`, { day, grace }),
    addMovement: (id: number, m: { kind: "pago" | "ajuste"; amount: number; method?: PayMethod; note?: string }) => r<IptvBilling>("POST", `${base}/subscribers/${id}/movements`, m),
    /** owner: a reseller's user, "@operador" (the operator's own lines) or "@revendedores" (any reseller's); "" for all. */
    subscribers: (q = "", state = "", limit = 500, owner = "") =>
      r<IptvSubscriber[]>("GET", `${base}/subscribers?q=${enc(q)}&state=${enc(state)}&limit=${limit}${owner ? `&owner=${enc(owner)}` : ""}`),
    createSubscriber: (s: Partial<IptvSubscriber> & { username: string; password: string }) => r<IptvSubscriber>("POST", `${base}/subscribers`, s),
    updateSubscriber: (s: IptvSubscriber) => r<IptvSubscriber>("PUT", `${base}/subscribers/${s.id}`, s),
    /** Gives a line to a reseller, or back to the operator with "" (no credits move). */
    handOver: (id: number, owner: string) => r<IptvSubscriber>("PUT", `${base}/subscribers/${id}/owner`, { owner }),
    /** The resellers a line can go to. */
    resellerChoices: async () => (await r<Array<{ username: string; name?: string; disabled: boolean; maxLines: number; lines: number }> | null>("GET", `${base}/resellers`)) ?? [],
    setPassword: (id: number, password: string, username?: string) => r<void>("POST", `${base}/subscribers/${id}/password`, { password, ...(username ? { username } : {}) }),
    deleteSubscriber: (id: number) => r<void>("DELETE", `${base}/subscribers/${id}`),
    devices: (state = "") => r<IptvDevice[]>("GET", `${base}/devices${state ? `?state=${enc(state)}` : ""}`),
    presetDevice: (mac: string, c: DeviceConfig) => r<IptvDevice>("POST", `${base}/devices`, { mac, ...c }),
    importDevices: (data: string) => r<{ added: number; errors: string[] }>("POST", `${base}/devices/import`, { data }, 60_000),
    configureDevice: (id: number, c: DeviceConfig) => r<IptvDevice>("PUT", `${base}/devices/${id}`, c),
    deleteDevice: (id: number) => r<void>("DELETE", `${base}/devices/${id}`),
    linkSubscriber: (id: number, service: string) => r<IptvSubscriber>("POST", `${base}/subscribers/${id}/link`, { service }),
    askArgosPassword: (id: number) => r<{ queued: boolean }>("POST", `${base}/subscribers/${id}/argos-password`),
    argosSync: () => r<ArgosSync>("GET", `${base}/argos/sync`),
    syncArgosNow: () => r<ArgosSync>("POST", `${base}/argos/sync`),
    argosOutbox: () => r<ArgosOutbox>("GET", `${base}/argos/outbox`),
    retryArgosOutbox: () => r<{ retried: number }>("POST", `${base}/argos/outbox/retry`),
    packageGroups: (id: number) => r<PackageGroups>("GET", `${base}/packages/${id}/groups`),
    messages: () => r<IptvMessage[]>("GET", `${base}/messages`),
    qualityHistory: (days = 14) => r<QualityHistory>("GET", `${base}/quality?days=${days}`),
    availability: (days = 7) => r<AvailabilityReport>("GET", `${base}/availability?dias=${days}`),
    liveAudience: () => r<LiveAudience>("GET", `${base}/audience/now`),
    audience: (days = 7) => r<AudienceReport>("GET", `${base}/audience?dias=${days}`),
    saveMessage: (m: Partial<IptvMessage> & Pick<IptvMessage, "kind" | "title" | "target" | "active">) => (m.id ? r<IptvMessage>("PUT", `${base}/messages/${m.id}`, m) : r<IptvMessage>("POST", `${base}/messages`, m)),
    deleteMessage: (id: number) => r<void>("DELETE", `${base}/messages/${id}`),
    /** A message's picture as a data: URL, for the preview. */
    messageImage: (id: number) => r<{ image: string }>("GET", `${base}/messages/${id}/image`).then((v) => v.image),
    /** Uploads a JPEG, PNG or WebP (up to 1 MB) as a data: URL or base64. */
    saveMessageImage: (id: number, data: string) => r<{ image: string }>("PUT", `${base}/messages/${id}/image`, { data }),
    deleteMessageImage: (id: number) => r<void>("DELETE", `${base}/messages/${id}/image`),
    guide: () => r<GuideState>("GET", `${base}/guide`),
    alerts: () => r<{ lastSent?: number; lastError?: string; errorAt?: number }>("GET", `${base}/alerts`),
    /** Sends a test message with the saved settings. */
    testAlert: () => r<void>("POST", `${base}/alerts/test`),
    /** Imports the guides now; read guide() again to see it finish. */
    refreshGuide: () => r<void>("POST", `${base}/guide/refresh`),
    /** The APK on offer; versionCode 0 when there is none. */
    app: async () => ({ package: "", versionCode: 0, versionName: "", size: 0, sha256: "", uploaded: 0, ...(await r<Partial<AppRelease>>("GET", `${base}/app`)) }) as AppRelease,
    /** Uploads an APK (base64 or a data: URL); the node reads its package and version. Large: a long timeout. */
    saveApp: (data: string) => r<AppRelease>("PUT", `${base}/app`, { data }, 300_000),
    deleteApp: () => r<void>("DELETE", `${base}/app`),
    sites: () => r<IptvSite[]>("GET", `${base}/sites`),
    saveSite: (s: Pick<IptvSite, "subscriberId" | "networks" | "autoEnable" | "welcome">) => r<IptvSite>("PUT", `${base}/sites/${s.subscriberId}`, s),
    siteKey: () => r<{ publicKey: string; keyId: string }>("GET", `${base}/site-key`),
    saveSiteKey: (privateKey: string) => r<{ publicKey: string; keyId: string }>("PUT", `${base}/site-key`, { privateKey }),
    /** The catalog file: categories, channels, bouquets, packages and logos with their pictures. Admins only. */
    exportCatalog: () => r<CatalogFile>("GET", `${base}/catalog/export`, undefined, 120_000),
    importCatalog: (file: unknown, o: { replace: boolean; dryRun: boolean; byName: boolean; packages: boolean }) =>
      r<CatalogReport>("POST", `${base}/catalog/import?mode=${o.replace ? "replace" : "merge"}&dryRun=${o.dryRun ? 1 : 0}&byName=${o.byName ? 1 : 0}&packages=${o.packages ? 1 : 0}${o.replace && !o.dryRun ? "&confirm=1" : ""}`, file, 300_000),
    importLines: (data: string, dryRun: boolean, map?: Record<string, string>, format?: "sql" | "csv") =>
      r<IptvImportReport>("POST", `${base}/import`, { data, dryRun, ...(map ? { map } : {}), ...(format ? { format } : {}) }, 120_000),
  };
}

export type IptvApi = ReturnType<typeof iptvApi>;

/** Credentials as the Argos contract wants them; the panel uses the same rules for Nodo-only subscribers. */
export const USERNAME_RE = /^[a-z0-9._-]{4,32}$/;
export function validPassword(p: string): boolean {
  return p.length >= 8 && p.length <= 64 && /^[\x21-\x7e]+$/.test(p);
}

/** A readable password without look-alike characters (no 0/O, 1/l/I). */
export function generatePassword(length = 10, random: (n: number) => number = (n) => crypto.getRandomValues(new Uint32Array(1))[0]! % n): string {
  const chars = "abcdefghijkmnpqrstuvwxyzABCDEFGHJKLMNPQRSTUVWXYZ23456789";
  let out = "";
  for (let i = 0; i < length; i++) out += chars[random(chars.length)];
  return out;
}

/** A free username from a name: "María López" → "maria.lopez", then "maria.lopez2"… */
export function suggestUsername(name: string, taken: (u: string) => boolean): string {
  const root = name.normalize("NFD").replace(/[̀-ͯ]/g, "").toLowerCase().trim()
    .replace(/[^a-z0-9]+/g, ".").replace(/^\.+|\.+$/g, "").slice(0, 28) || "abonado";
  const stem = root.length < 4 ? `${root}.tv` : root;
  if (!taken(stem)) return stem;
  for (let i = 2; i < 1000; i++) if (!taken(`${stem}${i}`)) return `${stem}${i}`;
  return `${stem}${Date.now() % 10000}`;
}

/** What the subscriber sees, as one word for the list: cut and pending first, then expired, then overdue. */
export type IptvStatus = "activo" | "moroso" | "vencido" | "corte" | "pendiente" | "baja";
export function statusOf(s: Pick<IptvSubscriber, "state" | "overdue" | "expiresAt">, nowSec = Date.now() / 1000): IptvStatus {
  if (s.state !== "activo") return s.state;
  if (s.expiresAt && s.expiresAt < nowSec) return "vencido";
  return s.overdue ? "moroso" : "activo";
}

/** Date input value (yyyy-mm-dd, local) for a Unix time, and back (end of that day). Empty means never. */
export function toDateInput(unix?: number): string {
  if (!unix) return "";
  const d = new Date(unix * 1000);
  return `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, "0")}-${String(d.getDate()).padStart(2, "0")}`;
}
export function fromDateInput(v: string): number {
  const m = /^(\d{4})-(\d{2})-(\d{2})$/.exec(v.trim());
  if (!m) return 0;
  return Math.floor(new Date(Number(m[1]), Number(m[2]) - 1, Number(m[3]), 23, 59, 59).getTime() / 1000);
}

/**
 * The addresses a subscriber types into a player. `host` is the panel's host; the listener's own port replaces the
 * panel's. Listen ":8080" or "0.0.0.0:8080" → that port on the same host.
 */
export function playerUrls(listen: string, host: string, username: string, password: string) {
  const port = /:(\d+)$/.exec(listen.trim())?.[1] ?? "";
  // "[v6]:port", "[v6]", "name:port", "name" or a bare v6 address.
  const name = host.startsWith("[") ? host.slice(1, host.indexOf("]")) : host.split(":").length === 2 ? host.replace(/:\d+$/, "") : host;
  const shown = name.includes(":") ? `[${name}]` : name;
  const server = `http://${shown}${port && port !== "80" ? `:${port}` : ""}`;
  const u = enc(username), p = enc(password);
  return {
    server,
    m3u: `${server}/get.php?username=${u}&password=${p}&type=m3u_plus&output=ts`,
    epg: `${server}/xmltv.php?username=${u}&password=${p}`,
  };
}

/** Moves an item of a list up or down (for bouquet channel order). */
export function move<T>(list: T[], index: number, delta: number): T[] {
  const to = index + delta;
  if (to < 0 || to >= list.length) return list;
  const next = list.slice();
  const [item] = next.splice(index, 1);
  next.splice(to, 0, item!);
  return next;
}

/** A picture of the logo gallery. `path` is what a channel's logo holds. */
export interface IptvLogo {
  id: number;
  name: string;
  mime: string;
  hash: string;
  size: number;
  path: string;
  created: number;
  used: number;
}

export interface AutoLogoReport {
  dryRun: boolean;
  matched: Array<{ serviceId: string; channel: string; logo: string; logoName: string; source?: string; score?: number }>;
  missing: string[];
  kept: number;
  imported: number;
}

export const GALLERY_PREFIX = "/nodo/v1/logos/";

let logoBase = "";
/** Set by the IPTV page to the active agent's address, so a gallery logo shows from the panel's own server. */
export function setLogoBase(base: string) {
  logoBase = base.replace(/\/+$/, "");
}

/** What an <img> loads for a channel's logo: a gallery logo from the agent, an outside one as it is. */
export function logoSrc(logo: string | undefined): string {
  if (!logo) return "";
  if (logo.startsWith(GALLERY_PREFIX)) return `${logoBase}/api/v1/iptv/logo-files/${logo.slice(GALLERY_PREFIX.length)}`;
  return logo;
}

/** The addresses a player takes for one subscriber, carrying the list key (k_…) instead of the password. */
export interface ListLinks {
  /** The addresses to build with: the public ones of the settings, then this server as the panel sees it. */
  origins: string[];
  server: string;
  username: string;
  key: string;
  m3uPlus: string;
  m3u: string;
  hls: string;
  epg: string;
}
