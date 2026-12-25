// Subscribers, the server's settings and summary, credentials, dates and player addresses. Part of the IPTV module of the agent (src/core/agent/iptv.ts).

export type IptvState = "pendiente" | "activo" | "corte" | "baja";
export type IptvKind = "hogar" | "sitio";
export type IptvAccess = "" | "fibra" | "inalambrico";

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
  /** Reverse proxies in front of this server whose word about the caller's address is believed. */
  proxies?: string[];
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

const enc = encodeURIComponent;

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
