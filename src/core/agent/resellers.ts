import type { AgentClient } from "./api";
import type { ListLinks } from "./iptv";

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
