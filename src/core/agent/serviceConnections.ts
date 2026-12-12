import type { AgentView, PlayClient } from "./types";

export type ServiceConnKind = "srt-in" | "srt-out" | "play";

/** One network connection that belongs to a service (not to MediaMTX). */
export interface ServiceConn {
  key: string;
  kind: ServiceConnKind;
  serviceId: string;
  serviceName: string;
  serviceNumber?: number;
  remote: string;
  user?: string;
  /** Epoch milliseconds. */
  since: number;
  mbps?: number;
  rttMs?: number;
  lossPct?: number;
  bytes?: number;
}

/** Flattens every SRT peer and HTTP Play viewer of the services into one list for auditing. */
export function collectServiceConnections(views: AgentView[], viewers: PlayClient[]): ServiceConn[] {
  const byId = new Map(views.map((v) => [v.service.id, v.service]));
  const out: ServiceConn[] = [];
  for (const { service, status } of views) {
    const base = { serviceId: service.id, serviceName: service.name, serviceNumber: service.number };
    status.inputs.forEach((input, i) =>
      (input.link?.conns ?? []).forEach((c) =>
        out.push({ ...base, key: `${service.id}:in${i}:${c.remote}`, kind: "srt-in", remote: c.remote, since: c.since * 1000, mbps: c.mbps, rttMs: c.rttMs, lossPct: c.lossPct }),
      ),
    );
    status.outputs.forEach((output, i) =>
      (output.link?.conns ?? []).forEach((c) =>
        out.push({ ...base, key: `${service.id}:out${i}:${c.remote}`, kind: "srt-out", remote: c.remote, since: c.since * 1000, mbps: c.mbps, rttMs: c.rttMs, lossPct: c.lossPct }),
      ),
    );
  }
  for (const v of viewers) {
    const svc = byId.get(v.service);
    out.push({
      key: `play:${v.id}`, kind: "play", serviceId: v.service, serviceName: svc?.name ?? v.service, serviceNumber: svc?.number,
      remote: v.ip, user: v.user, since: v.since * 1000, bytes: v.bytes,
    });
  }
  return out.sort((a, b) => (a.serviceNumber ?? 1e9) - (b.serviceNumber ?? 1e9) || a.serviceName.localeCompare(b.serviceName) || a.kind.localeCompare(b.kind) || a.remote.localeCompare(b.remote));
}

/** The address part of "ip:port" / "[v6]:port", for matching against a known list. */
export function remoteHost(remote: string): string {
  const m = /^\[(.+)\]:\d+$/.exec(remote);
  if (m) return m[1]!;
  const i = remote.lastIndexOf(":");
  return i > 0 && remote.indexOf(":") === i ? remote.slice(0, i) : remote;
}

/** A refused SRT attempt, tied to the service and direction that refused it. */
export interface ServiceRejection {
  key: string;
  serviceId: string;
  serviceName: string;
  serviceNumber?: number;
  host: string;
  reason: string;
  count: number;
  /** Epoch milliseconds. */
  last: number;
}

/** Recent refused SRT attempts of every service, newest first. */
export function collectRejections(views: AgentView[]): ServiceRejection[] {
  const out: ServiceRejection[] = [];
  for (const { service, status } of views) {
    for (const [side, links] of [["in", status.inputs], ["out", status.outputs]] as const) {
      links.forEach((x, i) =>
        (x.link?.rejected ?? []).forEach((r) =>
          out.push({ key: `${service.id}:${side}${i}:${r.host}:${r.reason}`, serviceId: service.id, serviceName: service.name, serviceNumber: service.number, host: r.host, reason: r.reason, count: r.count, last: r.last * 1000 }),
        ),
      );
    }
  }
  return out.sort((a, b) => b.last - a.last);
}
