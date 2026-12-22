// Lineup: categories, channels, bouquets, packages and the logo gallery. Part of the IPTV module of the agent (src/core/agent/iptv.ts).

export interface IptvCategory { id: number; name: string; sort: number; kids?: boolean }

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
