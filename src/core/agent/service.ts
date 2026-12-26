import type { AgentClient } from "./api";

/** A server of the catalog the Nodo pick from for «Otro servidor». */
export interface ServiceEntry {
  id: string;
  name: string;
  /** http(s)://host[:port]: only the service and the Nodo know it, never the TVs. */
  server: string;
  /** MIME type of the uploaded logo; empty when there is none. */
  logo?: string;
  blocked?: boolean;
  /** Offered to the packaged LG and Samsung apps, which open it without a Nodo. */
  apps?: boolean;
  created: number;
  /** Licenses that see it and Nodo that have it authorized now. */
  licenses: number;
  nodos: number;
}

export interface ServiceLicense {
  id: string;
  client: string;
  /** Last 4 characters of the key, to tell licenses apart. */
  hint: string;
  /** Catalog ids it sees; empty is the whole catalog. */
  servers?: string[];
  maxServers?: number;
  maxNodos?: number;
  /** Unix seconds; 0 or absent never expires. */
  until?: number;
  suspended?: boolean;
  note?: string;
  created: number;
  nodos: number;
  /** The key, only right after it is made or rotated. */
  key?: string;
  /** The Nodo Radio plan; absent when the license does not include the radio. */
  radio?: ServiceRadioPlan;
  /** Streams it may receive by several connections at once (0 is no limit); absent when it is not included. */
  bonding?: ServiceBondingPlan;
}

export interface ServiceBondingPlan { streams: number }

/** What a license allows a Nodo Radio; 0 is no limit. */
export interface ServiceRadioPlan {
  stations: number;
  listeners: number;
  outputs: number;
}

export interface ServiceLicenseInput {
  client: string;
  servers: string[];
  maxServers: number;
  maxNodos: number;
  until: number;
  suspended: boolean;
  note: string;
  radio: ServiceRadioPlan | null;
  bonding: ServiceBondingPlan | null;
}

export interface ServiceSeen {
  license: string;
  nodo: string;
  version?: string;
  first: number;
  last: number;
  /** Authorized server id → until (Unix seconds). */
  servers?: Record<string, number>;
  /** What a Nodo Radio reported in its last check: its stations and the listeners' peak. */
  radio?: { stations: number; listeners: number; until?: number };
  bonding?: { streams: number; until?: number };
}

export interface ServiceUsage {
  day: string;
  license: string;
  nodo: string;
  server: string;
  bytes: number;
  sessions: number;
}

export interface ServiceSettings {
  publicUrl?: string;
  authDays?: number;
  /** The key every Nodo build carries (NODO_SERVICE_KEY). */
  publicKey: string;
}

const base = "/api/v1/service";
const enc = encodeURIComponent;

/** A list answer, empty when the service sent null (v0.8.0 did for a service with no Nodo yet). */
export async function list<V>(p: Promise<V[] | null>): Promise<V[]> {
  return (await p) ?? [];
}

export function serviceApi(client: AgentClient) {
  const r = client.request.bind(client);
  return {
    settings: () => r<ServiceSettings>("GET", `${base}/settings`),
    saveSettings: (s: { publicUrl: string; authDays: number }) => r<ServiceSettings>("PUT", `${base}/settings`, s),
    catalog: () => list(r<ServiceEntry[] | null>("GET", `${base}/catalog`)),
    addEntry: (e: { id?: string; name: string; server: string; blocked: boolean; apps: boolean }) => r<ServiceEntry>("POST", `${base}/catalog`, e),
    saveEntry: (id: string, e: { name: string; server: string; blocked: boolean; apps: boolean }) => r<ServiceEntry>("PUT", `${base}/catalog/${enc(id)}`, e),
    removeEntry: (id: string) => r<void>("DELETE", `${base}/catalog/${enc(id)}`),
    /** data: the image in base64 (up to 128 KiB). */
    setLogo: (id: string, data: string) => r<ServiceEntry>("PUT", `${base}/catalog/${enc(id)}/logo`, { data }),
    removeLogo: (id: string) => r<ServiceEntry>("DELETE", `${base}/catalog/${enc(id)}/logo`),
    /** The public logo the Nodo copy: no sign-in needed. */
    logoPath: (id: string) => `/api/v1/relay/logos/${enc(id)}`,
    licenses: () => list(r<ServiceLicense[] | null>("GET", `${base}/licenses`)),
    addLicense: (l: ServiceLicenseInput) => r<ServiceLicense>("POST", `${base}/licenses`, l),
    saveLicense: (id: string, l: ServiceLicenseInput) => r<ServiceLicense>("PUT", `${base}/licenses/${enc(id)}`, l),
    removeLicense: (id: string) => r<void>("DELETE", `${base}/licenses/${enc(id)}`),
    rotateLicense: (id: string) => r<ServiceLicense>("POST", `${base}/licenses/${enc(id)}/rotate`),
    nodos: () => list(r<ServiceSeen[] | null>("GET", `${base}/nodos`)),
    forgetNodo: (license: string, nodo: string) => r<void>("DELETE", `${base}/nodos/${enc(license)}/${enc(nodo)}`),
    usage: (days = 31) => list(r<ServiceUsage[] | null>("GET", `${base}/usage?days=${days}`)),
    /** What an LG or Samsung app would find for an address typed by a viewer; counts no use. */
    checkAddress: (server: string) => r<{ disponible: boolean; id?: string; nombre?: string; url?: string }>("GET", `${base}/apps/check?server=${encodeURIComponent(server)}`),
  };
}

export type ServiceApi = ReturnType<typeof serviceApi>;

/** Bytes as people read them: 1,5 GB. */
export function humanBytes(n: number): string {
  const units = ["B", "KB", "MB", "GB", "TB", "PB"];
  let v = n;
  let i = 0;
  while (v >= 1000 && i < units.length - 1) {
    v /= 1000;
    i++;
  }
  return `${v.toLocaleString("es", { maximumFractionDigits: v < 10 && i > 0 ? 1 : 0 })} ${units[i]}`;
}

/** Sums the use by one key (license, server or Nodo), biggest first. */
/** The license the LG and Samsung apps' connections are counted under (they open servers without a Nodo). */
export const APPS_LICENSE = "apps";

export function usageBy(rows: ServiceUsage[], key: "license" | "server" | "nodo"): Array<{ id: string; bytes: number; sessions: number }> {
  const m = new Map<string, { id: string; bytes: number; sessions: number }>();
  for (const u of rows) {
    const id = u[key];
    const x = m.get(id) ?? { id, bytes: 0, sessions: 0 };
    x.bytes += u.bytes;
    x.sessions += u.sessions;
    m.set(id, x);
  }
  return [...m.values()].sort((a, b) => b.bytes - a.bytes || a.id.localeCompare(b.id));
}
