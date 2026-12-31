import type { AgentClient } from "./api";
import { csvText, type ListLinks } from "./iptv";

/** A package a reseller may sell and what one month of it costs in credits. */
export interface ResellerPackage {
  id: number;
  credits: number;
  /** One-time price of a line of this package that never ends; absent or 0: not offered. */
  forever?: number;
}

/** A reseller as the operator sees it. Its user is the user of its panel account (role «Revendedor»). */
export interface Reseller {
  username: string;
  name?: string;
  credits: number;
  /** 0: no limit. */
  maxLines: number;
  /** Free 24-hour lines it may open in any 24 hours; 0: none. Older agents omit it. */
  trialsPerDay?: number;
  /** Trial lines opened in the last 24 hours. */
  trialsUsed?: number;
  packages: ResellerPackage[];
  disabled: boolean;
  note?: string;
  created: number;
  lines: number;
}

export interface ResellerMove {
  id: number;
  at: number;
  delta: number;
  balance: number;
  /** recarga, venta, renovacion, traspaso or prueba. */
  reason: string;
  line?: string;
  actor?: string;
}

/** What the reseller knows of itself. */
export interface ResellerMe {
  name?: string;
  credits: number;
  maxLines: number;
  lines: number;
  disabled: boolean;
  trialsPerDay?: number;
  trialsUsed?: number;
  packages: Array<{ id: number; name: string; credits: number; forever?: number; screens?: number }>;
}

/** A line as its reseller sees it. */
export interface ResellerLine {
  id: number;
  username: string;
  name?: string;
  contact?: string;
  note?: string;
  /** activo, corte (paused), pendiente or baja. */
  state: string;
  packageId?: number;
  expiresAt?: number;
  created: number;
  lastSeen?: number;
  /** A free 24-hour line not renewed yet; Nodo removes it 3 days after it ends. */
  trial?: boolean;
}

export interface ResellerSale {
  username: string;
  password: string;
  name: string;
  contact: string;
  note: string;
  packageId: number;
}

/** How long a sale or a renewal lasts: whole months, up to a date (unix, end of that day), or for good. */
export type Term = { months: number } | { until: number } | { forever: true };

/** The longest a reseller sells or renews a line for in one go. */
export const MAX_MONTHS = 36;

/** Months begun from base (unix) to until, as the agent counts them: 1 for any part of the first month. */
export function monthsUntil(base: number, until: number): number {
  const from = new Date(base * 1000);
  let n = 1;
  const at = (m: number) => { const d = new Date(from); d.setMonth(d.getMonth() + m); return d.getTime() / 1000; };
  while (at(n) < until && n <= MAX_MONTHS) n++;
  return n;
}

/**
 * What a term costs for a package of the reseller, for a line ending at expires (0: a new one), and when the line will
 * end (0: never). null when it cannot be sold: no price for good, a date already past or past the longest term.
 */
export function termPrice(p: Price, term: Term, now: number, expires = 0): { cost: number; ends: number; months: number } | null {
  const q = plainPrice(p, term, now, expires);
  return q && !("forever" in term) ? { ...q, cost: q.cost + upgradePrice(p.was, p.credits, now, expires) } : q;
}

/** The price of a package; was, when renewing onto another one, is the price per month of the one the line has. */
export interface Price { credits: number; forever?: number; was?: number }

function plainPrice(p: Price, term: Term, now: number, expires: number): { cost: number; ends: number; months: number } | null {
  const base = expires > now ? expires : now;
  if ("forever" in term) return p.forever ? { cost: p.forever, ends: 0, months: 0 } : null;
  if ("until" in term) {
    if (term.until <= base) return null;
    const months = monthsUntil(base, term.until);
    return months > MAX_MONTHS ? null : { cost: p.credits * months, ends: term.until, months };
  }
  if (!Number.isInteger(term.months) || term.months < 1 || term.months > MAX_MONTHS) return null;
  const d = new Date(base * 1000);
  d.setMonth(d.getMonth() + term.months);
  return { cost: p.credits * term.months, ends: Math.floor(d.getTime() / 1000), months: term.months };
}

/**
 * What moving a line to a dearer package adds for the time it already has paid: the difference for each month begun,
 * as the agent charges it. was is the price of the package it has; without one (no longer sold) nothing is added.
 */
export function upgradePrice(was: number | undefined, is: number, now: number, expires: number): number {
  if (was === undefined || is <= was || expires <= now) return 0;
  let n = 1;
  const at = (m: number) => { const d = new Date(now * 1000); d.setMonth(d.getMonth() + m); return d.getTime() / 1000; };
  while (at(n) < expires && n < 1200) n++;
  return (is - was) * n;
}

/** A password easy to read out over the phone: no look-alike characters, 12 long, from the browser's random source. */
export function newPassword(random: (n: number) => Uint8Array = (n) => crypto.getRandomValues(new Uint8Array(n))): string {
  const chars = "abcdefghjkmnpqrstuvwxyzABCDEFGHJKMNPQRSTUVWXYZ23456789";
  return [...random(12)].map((b) => chars[b % chars.length]).join("");
}

/** Older agents wrote "3 mes(es)" in the history: said properly. */
export function moveLine(line: string): string {
  return line.replace(/\b1 mes\(es\)/, "1 mes").replace(/(\d+) mes\(es\)/, "$1 meses");
}

const base = "/api/v1/iptv";
const enc = encodeURIComponent;

/**
 * A reseller's lines as a spreadsheet (CSV that Excel and LibreOffice open as is): user, name, contact, package,
 * expiry, state, whether it is a trial, note and last connection. Text a spreadsheet would run as a formula stays text.
 */
export function resellerLinesCsv(lines: ResellerLine[], labels: {
  header: readonly string[]; states: Record<string, string>; pkgName: (id?: number) => string; yes: string;
}): string {
  const day = (at?: number) => {
    if (!at) return "";
    const d = new Date(at * 1000);
    const p = (n: number) => String(n).padStart(2, "0");
    return `${d.getFullYear()}-${p(d.getMonth() + 1)}-${p(d.getDate())}`;
  };
  const rows = lines.map((l) => [
    csvText(l.username), csvText(l.name ?? ""), csvText(l.contact ?? ""), csvText(labels.pkgName(l.packageId)), day(l.expiresAt),
    labels.states[l.state] ?? l.state, l.trial ? labels.yes : "", csvText(l.note ?? ""), day(l.lastSeen),
  ].join(","));
  return "\uFEFF" + [labels.header.join(","), ...rows].join("\r\n") + "\r\n";
}

/** The wording of the message a reseller sends its client; each field line has a {value}. */
export interface ClientMessageText {
  title: string;
  server: string;
  username: string;
  password: string;
  passwordKept: string;
  expires: string;
  /** The expiry line of a line that never ends. */
  never: string;
  app: string;
}

/**
 * The message a reseller sends its client (WhatsApp, SMS): how to connect, ready to paste. Without the password
 * (only known right after the sale) it says to use the one already given; without an expiry that line is left out.
 */
export function clientMessage(v: { server: string; username: string; password?: string; expires?: string; never?: boolean }, t: ClientMessageText): string {
  const line = (tpl: string, value: string) => tpl.replace("{value}", value);
  return [
    t.title,
    line(t.server, v.server),
    line(t.username, v.username),
    v.password ? line(t.password, v.password) : t.passwordKept,
    v.never ? t.never : v.expires ? line(t.expires, v.expires) : "",
    t.app,
  ].filter(Boolean).join("\n");
}

/** The operator's side: the resellers and their credits. */
export function resellersApi(client: AgentClient) {
  const r = client.request.bind(client);
  return {
    list: async () => (await r<Reseller[] | null>("GET", `${base}/resellers`)) ?? [],
    save: (username: string, v: Pick<Reseller, "name" | "maxLines" | "trialsPerDay" | "packages" | "disabled" | "note">) => r<Reseller>("PUT", `${base}/resellers/${enc(username)}`, v),
    remove: (username: string) => r<void>("DELETE", `${base}/resellers/${enc(username)}`),
    /** Negative takes credits away. */
    topUp: (username: string, credits: number, note: string) => r<Reseller>("POST", `${base}/resellers/${enc(username)}/credits`, { credits, note }),
    moves: async (username: string) => (await r<ResellerMove[] | null>("GET", `${base}/resellers/${enc(username)}/moves`)) ?? [],
  };
}

/** The reseller's own side: the caller is the reseller. */
export function myResellerApi(client: AgentClient) {
  const r = client.request.bind(client);
  return {
    me: () => r<ResellerMe>("GET", `${base}/reseller`),
    moves: async () => (await r<ResellerMove[] | null>("GET", `${base}/reseller/moves`)) ?? [],
    lines: async (q = "") => (await r<ResellerLine[] | null>("GET", `${base}/reseller/lines${q ? `?q=${enc(q)}` : ""}`)) ?? [],
    sell: (s: ResellerSale, term: Term) => r<ResellerLine>("POST", `${base}/reseller/lines`, { months: 0, ...s, ...term }),
    /** A free 24-hour line. */
    trial: (s: ResellerSale) => r<ResellerLine>("POST", `${base}/reseller/trials`, s),
    edit: (id: number, v: { name: string; contact: string; note: string; state: "activo" | "corte" }) => r<ResellerLine>("PUT", `${base}/reseller/lines/${id}`, v),
    /** Renews for a term; with packageId the line moves to that package, charged at its price. */
    extend: (id: number, term: Term, packageId?: number) => r<ResellerLine>("POST", `${base}/reseller/lines/${id}/extend`, { months: 0, ...term, ...(packageId ? { packageId } : {}) }),
    /** Another user, password or both for the line: what is not given stays. */
    access: (id: number, v: { username?: string; password?: string }) => r<void>("POST", `${base}/reseller/lines/${id}/password`, v),
    remove: (id: number) => r<void>("DELETE", `${base}/reseller/lines/${id}`),
    links: (id: number) => r<ListLinks>("GET", `${base}/reseller/lines/${id}/lists`),
    screens: async (id: number) => (await r<ResellerScreens>("GET", `${base}/reseller/lines/${id}/screens`)) ?? { screens: [], max: 0 },
    /** Enables the waiting TV that shows code for the line: it starts with the line, no user or password typed. */
    activateScreen: (id: number, code: string, label: string) => r<ResellerScreen>("POST", `${base}/reseller/lines/${id}/screens`, { code, label }),
    removeScreen: (id: number, screen: number) => r<void>("DELETE", `${base}/reseller/lines/${id}/screens/${screen}`),
  };
}

/** A screen (TV or player) of a reseller's line. */
export interface ResellerScreen {
  id: number;
  label?: string;
  kind: string;
  model?: string;
  appVersion?: string;
  state: string;
  lastSeen?: number;
  enabledAt?: number;
}

/** The screens of a line and how many it may have. */
export interface ResellerScreens {
  screens: ResellerScreen[];
  max: number;
}
