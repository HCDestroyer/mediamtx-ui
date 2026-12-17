import type { AgentClient } from "./api";

/** Subscriber IPTV server of the agent (module `iptv`): lines, packages, bouquets, categories and the Xtream API. */

export type IptvState = "pendiente" | "activo" | "corte" | "baja";
export type IptvKind = "hogar" | "sitio";

export interface IptvCategory { id: number; name: string; sort: number }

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
}

export interface IptvSession { subscriberId: number; username: string; channel: string; ip: string; kind: "ts" | "hls"; since: number }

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

export interface IptvConfig { listen: string; serverName?: string; supportPhone?: string; argos: IptvArgos }

export interface IptvImportReport {
  dryRun: boolean;
  categories: number;
  bouquets: number;
  channelsMatched: number;
  lines: number;
  linesSkipped: number;
  unmatched: Array<{ id: string; name: string }>;
  matches: Record<string, string>;
  errors: string[];
}

const enc = encodeURIComponent;
const base = "/api/v1/iptv";

export function iptvApi(client: AgentClient) {
  const r = client.request.bind(client);
  return {
    config: () => r<IptvConfig>("GET", `${base}/config`),
    saveConfig: (c: IptvConfig) => r<IptvConfig>("PUT", `${base}/config`, c),
    /** New token and secret for Argos → Nodo, returned this once. */
    rotateArgos: () => r<{ token: string; secret: string }>("POST", `${base}/argos/secrets`),
    summary: () => r<IptvSummary>("GET", `${base}/summary`),
    sessions: () => r<IptvSession[]>("GET", `${base}/sessions`),
    kick: (subscriberId: number) => r<void>("DELETE", `${base}/sessions/${subscriberId}`),
    channels: () => r<IptvChannel[]>("GET", `${base}/channels`),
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
    subscribers: (q = "", state = "", limit = 500) => r<IptvSubscriber[]>("GET", `${base}/subscribers?q=${enc(q)}&state=${enc(state)}&limit=${limit}`),
    createSubscriber: (s: Partial<IptvSubscriber> & { username: string; password: string }) => r<IptvSubscriber>("POST", `${base}/subscribers`, s),
    updateSubscriber: (s: IptvSubscriber) => r<IptvSubscriber>("PUT", `${base}/subscribers/${s.id}`, s),
    setPassword: (id: number, password: string, username?: string) => r<void>("POST", `${base}/subscribers/${id}/password`, { password, ...(username ? { username } : {}) }),
    deleteSubscriber: (id: number) => r<void>("DELETE", `${base}/subscribers/${id}`),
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
