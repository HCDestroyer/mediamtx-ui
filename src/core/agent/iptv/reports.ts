import type { IptvState } from "./subscribers";

// Reports: quality history, availability, audience, Argos sync and outbox, multicast groups, sites. Part of the IPTV module of the agent (src/core/agent/iptv.ts).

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
