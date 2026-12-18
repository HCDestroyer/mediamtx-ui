import type { IptvSession } from "./agent/iptv";
import type { ServiceConn, ServiceConnKind } from "./agent/serviceConnections";
import type { Rate } from "./mediamtx/bitrate";
import type { Connection, Proto, Role } from "./mediamtx/connections";

/** Where a connection comes from: MediaMTX routes, the services of the Nodo agent itself, or subscribers watching IPTV. */
export type ConnOrigin = "mediamtx" | "nodo" | "iptv";

/** How a subscriber watches: an M3U/Xtream list (TS) or the Nodo app (HLS). */
export type IptvKind = "iptv-ts" | "iptv-hls";

/** A MediaMTX protocol, one of the agent's own kinds or a subscriber's; the filter and the chip use it. */
export type ProtoKey = Proto | ServiceConnKind | IptvKind;

/** One line of the unified connections list, whatever its source. */
export interface ConnRow {
  key: string;
  testid: string;
  origin: ConnOrigin;
  proto: ProtoKey;
  role: Role;
  /** Channel (agent service) or route (MediaMTX path) the client is attached to; empty when it has none yet. */
  group: string;
  groupNumber?: number;
  address: string;
  user?: string;
  transport?: string;
  /** Epoch milliseconds; 0 when unknown. */
  since: number;
  inMbps?: number | null;
  outMbps?: number | null;
  rttMs?: number;
  lossPct?: number;
  /** Bytes served so far; Play viewers have no live rate. */
  bytes?: number;
  /** A MediaMTX connection, kicked through MediaMTX. */
  kick?: Connection;
  /** A subscriber watching: kicking closes all of that subscriber's streams. */
  kickSubscriber?: { id: number; name: string };
}

/** A player's name from its User-Agent: "IPTVSmartersPlayer/3.1 (Linux; Android 9)" -> "IPTVSmartersPlayer/3.1". */
export function playerName(agent: string): string {
  const head = agent.split(" (")[0]?.trim() || agent.trim();
  return head.length > 40 ? `${head.slice(0, 39)}…` : head;
}

/** Subscribers watching now; [channel] names a service id (and gives its number) for the grouping. */
export function iptvRows(list: IptvSession[], channel: (id: string) => { name: string; number?: number }): ConnRow[] {
  return list.map((s) => {
    const ch = channel(s.channel);
    return {
      key: `iptv:${s.subscriberId}:${s.channel}:${s.ip}:${s.since}`,
      testid: `iptv-conn-${s.subscriberId}`,
      origin: "iptv",
      proto: s.kind === "hls" ? "iptv-hls" : "iptv-ts",
      role: "reader",
      group: ch.name,
      groupNumber: ch.number,
      address: s.ip,
      user: s.username,
      ...(s.agent ? { transport: playerName(s.agent) } : {}),
      since: s.since * 1000,
      kickSubscriber: { id: s.subscriberId, name: s.username },
    } satisfies ConnRow;
  });
}

export function mediaRows(list: Connection[], rates: Map<string, Rate | null>): ConnRow[] {
  return list.map((c) => {
    const rate = rates.get(c.key) ?? null;
    return {
      key: c.key,
      testid: `conn-${c.key}`,
      origin: "mediamtx",
      proto: c.proto,
      role: c.role,
      group: c.path,
      address: c.remoteAddr,
      user: c.user || undefined,
      transport: c.transport,
      since: c.created,
      inMbps: rate?.inMbps ?? null,
      outMbps: rate?.outMbps ?? null,
      rttMs: c.rttMs,
      lossPct: c.lossPct,
      kick: c,
    };
  });
}

export function nodoRows(list: ServiceConn[]): ConnRow[] {
  return list.map((c) => ({
    key: `nodo:${c.key}`,
    testid: `svc-conn-${c.key}`,
    origin: "nodo",
    proto: c.kind,
    // An SRT peer that sends to a listener input publishes; one that pulls an output, or watches Play, reads.
    role: c.kind === "srt-in" ? "publisher" : "reader",
    group: c.serviceName,
    groupNumber: c.serviceNumber,
    address: c.remote,
    user: c.user,
    since: c.since,
    inMbps: c.kind === "srt-in" ? (c.mbps ?? null) : undefined,
    outMbps: c.kind === "srt-out" ? (c.mbps ?? null) : undefined,
    rttMs: c.rttMs,
    lossPct: c.lossPct,
    bytes: c.bytes,
  }));
}

/** The quick views of the list: everyone, one role, or only the connections with poor quality. */
export type ConnView = "all" | Role | "issues";

export interface ConnFilters {
  query: string;
  proto: "all" | ProtoKey;
  view: ConnView;
  origin: "all" | ConnOrigin;
}

export const NO_FILTERS: ConnFilters = { query: "", proto: "all", view: "all", origin: "all" };

function inView(r: ConnRow, view: ConnView): boolean {
  if (view === "all") return true;
  if (view === "issues") return health(r) !== "ok";
  return r.role === view;
}

export function filterRows(rows: ConnRow[], f: ConnFilters): ConnRow[] {
  const q = f.query.trim().toLowerCase();
  return rows.filter(
    (r) =>
      (f.proto === "all" || r.proto === f.proto) &&
      inView(r, f.view) &&
      (f.origin === "all" || r.origin === f.origin) &&
      (!q || [r.group, String(r.groupNumber ?? ""), r.address, r.user ?? ""].some((v) => v.toLowerCase().includes(q))),
  );
}

export interface ConnSummary {
  total: number;
  publishers: number;
  readers: number;
  /** Connections whose loss or round trip is above the warning thresholds. */
  issues: number;
  inMbps: number;
  outMbps: number;
  byProto: Map<ProtoKey, number>;
  byOrigin: Record<ConnOrigin, number>;
}

/** The figures of the cards and the counts of the filters, over the whole list (not the filtered one). */
export function summarize(rows: ConnRow[]): ConnSummary {
  const s: ConnSummary = { total: rows.length, publishers: 0, readers: 0, issues: 0, inMbps: 0, outMbps: 0, byProto: new Map(), byOrigin: { mediamtx: 0, nodo: 0, iptv: 0 } };
  for (const r of rows) {
    if (r.role === "publisher") s.publishers++;
    else s.readers++;
    if (health(r) !== "ok") s.issues++;
    s.inMbps += r.inMbps ?? 0;
    s.outMbps += r.outMbps ?? 0;
    s.byProto.set(r.proto, (s.byProto.get(r.proto) ?? 0) + 1);
    s.byOrigin[r.origin]++;
  }
  return s;
}

export type SortKey = "time" | "rate" | "address";
export interface Sort {
  key: SortKey;
  dir: "asc" | "desc";
}

/** Click cycle of a column header: ascending, descending, then back to the default order. */
export function nextSort(current: Sort | null, key: SortKey): Sort | null {
  if (!current || current.key !== key) return { key, dir: "asc" };
  return current.dir === "asc" ? { key, dir: "desc" } : null;
}

const total = (r: ConnRow) => (r.inMbps ?? 0) + (r.outMbps ?? 0);

function compareBy(sort: Sort | null): (a: ConnRow, b: ConnRow) => number {
  const sign = sort?.dir === "desc" ? -1 : 1;
  return (a, b) => {
    let c = 0;
    if (sort?.key === "time") {
      if (!a.since !== !b.since) return a.since ? -1 : 1; // an unknown start time always goes last
      c = a.since - b.since;
    }
    else if (sort?.key === "rate") c = total(a) - total(b);
    else if (sort?.key === "address") c = a.address.localeCompare(b.address, "es", { numeric: true });
    if (c !== 0) return c * sign;
    // Ties (and the default order) are stable and predictable: protocol, then address, then key.
    return a.proto.localeCompare(b.proto) || a.address.localeCompare(b.address, "es", { numeric: true }) || a.key.localeCompare(b.key);
  };
}

export function sortRows(rows: ConnRow[], sort: Sort | null): ConnRow[] {
  return [...rows].sort(compareBy(sort));
}

/** Loss and round trip above these values colour a connection as degraded. */
export const LOSS_WARN_PCT = 1;
export const LOSS_BAD_PCT = 5;
export const RTT_WARN_MS = 150;

export type Health = "ok" | "warn" | "bad";

export function health(x: { rttMs?: number; lossPct?: number }): Health {
  if ((x.lossPct ?? 0) >= LOSS_BAD_PCT) return "bad";
  if ((x.lossPct ?? 0) >= LOSS_WARN_PCT || (x.rttMs ?? 0) >= RTT_WARN_MS) return "warn";
  return "ok";
}

export interface ConnGroup {
  /** Stable id for expanded/collapsed state. */
  id: string;
  name: string;
  number?: number;
  rows: ConnRow[];
  inMbps: number;
  outMbps: number;
  /** Worst measured loss and round trip among the SRT connections of the group. */
  worstLossPct?: number;
  worstRttMs?: number;
  health: Health;
}

const worse = (a: number | undefined, b: number | undefined) => (b === undefined ? a : a === undefined ? b : Math.max(a, b));

/** Groups by channel/route (a route and a service with the same name share one group), numbered channels first. */
export function groupRows(rows: ConnRow[], sort: Sort | null): ConnGroup[] {
  const by = new Map<string, ConnGroup>();
  for (const r of sortRows(rows, sort)) {
    let g = by.get(r.group);
    if (!g) {
      g = { id: r.group, name: r.group, number: r.groupNumber, rows: [], inMbps: 0, outMbps: 0, health: "ok" };
      by.set(r.group, g);
    }
    g.number ??= r.groupNumber;
    g.rows.push(r);
    g.inMbps += r.inMbps ?? 0;
    g.outMbps += r.outMbps ?? 0;
    g.worstLossPct = worse(g.worstLossPct, r.lossPct);
    g.worstRttMs = worse(g.worstRttMs, r.rttMs);
  }
  const out = [...by.values()];
  for (const g of out) g.health = health({ rttMs: g.worstRttMs, lossPct: g.worstLossPct });
  return out.sort((a, b) => (a.number ?? 1e9) - (b.number ?? 1e9) || a.name.localeCompare(b.name, "es", { numeric: true }));
}

/** What the page shows when there is nothing to list. Never "empty" while any source has rows. */
export type EmptyKind = "loading" | "none" | "no-match" | null;

export function emptyKind(opts: { settled: boolean; total: number; shown: number }): EmptyKind {
  if (!opts.settled) return opts.total === 0 ? "loading" : null;
  if (opts.shown > 0) return null;
  return opts.total === 0 ? "none" : "no-match";
}

/** Protocols present in the list, in a fixed order, for the filter. */
export function protosPresent(rows: ConnRow[], order: readonly ProtoKey[]): ProtoKey[] {
  const seen = new Set(rows.map((r) => r.proto));
  return order.filter((p) => seen.has(p));
}
