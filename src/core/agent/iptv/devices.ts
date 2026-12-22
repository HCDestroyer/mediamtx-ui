// TV devices: deliveries, network reports and their quality, the Android app. Part of the IPTV module of the agent (src/core/agent/iptv.ts).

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
