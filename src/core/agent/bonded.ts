/** Receiving one signal by several network links at once (Wi-Fi, mobile data, a satellite): a service's input srtla://. */
import { readOptions } from "../addressOptions";
import type { AgentService, AgentView, LinkPeer, LinkStats } from "./types";

export const BONDED_PORT = 5000;
/** Milliseconds there are to put the packets of all the links in order. */
export const BONDED_DELAYS = [2000, 4000, 8000] as const;

export interface BondedInput { port: number; latency: number; streamid: string; passphrase: string }

/** What a srtla:// address says; null for any other. */
export function readBonded(url: string): BondedInput | null {
  const m = /^srtla:\/\/[^#?]*:(\d+)/i.exec(url.trim());
  if (!m) return null;
  const o = readOptions(url);
  return { port: Number(m[1]), latency: Number(o.latency) || 2000, streamid: o.streamid ?? "", passphrase: o.passphrase ?? "" };
}

export function bondedUrl(b: BondedInput): string {
  const opts = [`latency=${b.latency}`, ...(b.streamid ? [`streamid=${b.streamid}`] : []), ...(b.passphrase ? [`passphrase=${b.passphrase}`] : [])];
  return `srtla://:${b.port}#${opts.join("&")}`;
}

/** The address for the phone or the encoder that sends. */
export function senderUrl(b: BondedInput, host: string): string {
  const q = new URLSearchParams({ ...(b.streamid ? { streamid: b.streamid } : {}), ...(b.passphrase ? { passphrase: b.passphrase } : {}), latency: String(b.latency) });
  return `srtla://${host.includes(":") && !host.startsWith("[") ? `[${host}]` : host}:${b.port}?${q}`;
}

export interface Reception { view: AgentView; index: number; input: BondedInput; peer: LinkPeer | null; link: LinkStats | null }

/** The services that receive by several links, each with the sender it has now. */
export function receptions(views: AgentView[]): Reception[] {
  return views.flatMap((view) => {
    const index = view.service.inputs.findIndex((i) => readBonded(i.url));
    const input = index < 0 ? null : readBonded(view.service.inputs[index]!.url);
    if (!input) return [];
    const link = view.status.inputs[index]?.link ?? null;
    return [{ view, index, input, link, peer: link?.conns?.[0] ?? null }];
  });
}

/** Demo: the link of a bonded input with a phone's Wi-Fi and mobile data and a satellite dish, each with its ups and downs. */
export function demoBondedLink(since: number, at: number): LinkStats {
  const wave = (i: number, of: number, by: number) => Math.round((of + by * Math.sin(i / 4 + of)) * 100) / 100;
  const step = Math.floor(at / 5000);
  const part = (of: number, by: number) => Array.from({ length: 60 }, (_, i) => wave(step - 59 + i, of, by));
  const rows = [["203.0.113.20:41000", part(3.1, 0.6)], ["198.51.100.44:52311", part(1.9, 0.5)], ["192.0.2.77:33018", part(0.8, 0.2)]] as const;
  const total = rows.reduce((n, [, h]) => n + h[59]!, 0);
  const secs = Math.floor(since / 1000);
  const win = { lossPct: 1.4, retransPct: 1.4, droppedPkts: 0, droppedPct: 0, pkts: 33000 };
  const peer: LinkPeer = {
    remote: rows[0][0], since: secs, mbps: Math.round(total * 100) / 100, rttMs: 64, lossPct: 1.1, win60: win, latencyMs: 2000, bufferMs: 1900,
    history: part(0, 0).map((_, i) => ({ lossPct: 1.2, dropped: 0, mbps: rows.reduce((n, [, h]) => n + h[i]!, 0), rttMs: 64 })),
    links: rows.map(([remote, history]) => ({ remote, since: secs, mbps: history[59]!, share: Math.round((history[59]! / total) * 100), bytes: Math.round(((at - since) / 1000) * history[59]! * 125000), active: true, history })),
  };
  return { peers: 1, rttMs: 64, mbps: peer.mbps, lost: 210, retransmitted: 210, dropped: 0, lossPct: 1.1, win60: win, latencyMs: 2000, conns: [peer] };
}

/** The first port from 5000 that no input or output of the server names. */
export function freePort(views: AgentView[]): number {
  const used = new Set(views.flatMap((v) => [...v.service.inputs, ...v.service.outputs].map((x) => Number(/:(\d+)(?=[/?#]|$)/.exec(x.url)?.[1] ?? 0))));
  let port = BONDED_PORT;
  while (used.has(port)) port++;
  return port;
}

/** A random word for a key: letters and digits that are not mistaken for others. */
export function newWord(length: number): string {
  const from = "abcdefghjkmnpqrstuvwxyz23456789"; // 31
  const out: string[] = [];
  while (out.length < length) for (const b of crypto.getRandomValues(new Uint8Array(length))) if (b < 248 && out.length < length) out.push(from[b % 31]!);
  return out.join("");
}

/** A channel that gives on what comes, as it comes. */
export function newReception(name: string, b: BondedInput): Omit<AgentService, "id"> {
  return {
    name, enabled: true, inputs: [{ url: bondedUrl(b) }], outputs: [], passthrough: true, backup: { mode: "active" },
    profile: { serviceId: 1, pmtPid: 4096, streams: [] },
  };
}
