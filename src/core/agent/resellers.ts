import type { AgentClient } from "./api";
import { csvText, type ListLinks } from "./iptv";

/** A package a reseller may sell and what one month of it costs in credits. */
export interface ResellerPackage {
  id: number;
  credits: number;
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
  packages: Array<{ id: number; name: string; credits: number; screens?: number }>;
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
  months: number;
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
  app: string;
}

/**
 * The message a reseller sends its client (WhatsApp, SMS): how to connect, ready to paste. Without the password
 * (only known right after the sale) it says to use the one already given; without an expiry that line is left out.
 */
export function clientMessage(v: { server: string; username: string; password?: string; expires?: string }, t: ClientMessageText): string {
  const line = (tpl: string, value: string) => tpl.replace("{value}", value);
  return [
    t.title,
    line(t.server, v.server),
    line(t.username, v.username),
    v.password ? line(t.password, v.password) : t.passwordKept,
    v.expires ? line(t.expires, v.expires) : "",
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
    sell: (s: ResellerSale) => r<ResellerLine>("POST", `${base}/reseller/lines`, s),
    /** A free 24-hour line; months is ignored. */
    trial: (s: ResellerSale) => r<ResellerLine>("POST", `${base}/reseller/trials`, s),
    edit: (id: number, v: { name: string; contact: string; note: string; state: "activo" | "corte" }) => r<ResellerLine>("PUT", `${base}/reseller/lines/${id}`, v),
    extend: (id: number, months: number) => r<ResellerLine>("POST", `${base}/reseller/lines/${id}/extend`, { months }),
    password: (id: number, password: string) => r<void>("POST", `${base}/reseller/lines/${id}/password`, { password }),
    remove: (id: number) => r<void>("DELETE", `${base}/reseller/lines/${id}`),
    links: (id: number) => r<ListLinks>("GET", `${base}/reseller/lines/${id}/lists`),
  };
}
