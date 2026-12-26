/**
 * Receiving a signal that somebody sends here: by several network links at once (Wi-Fi, mobile data, a satellite), an
 * input srtla://, or by one, an input srt:// or rtmp:// that waits.
 */
import { applyOptions, readOptions, splitAddress } from "../addressOptions";
import type { AgentService, AgentView, LinkPeer, LinkStats } from "./types";

/** How it comes: by several links, or by one with SRT or RTMP. */
export type Via = "srtla" | "srt" | "rtmp";
export const VIAS: readonly Via[] = ["srtla", "srt", "rtmp"];
/** 1935 is the usual one of RTMP, which the media server of the node has. */
export const FIRST_PORT: Record<Via, number> = { srtla: 5000, srt: 5000, rtmp: 1945 };
/** Milliseconds there are to put the packets in order and to ask again for the lost ones. RTMP goes over TCP. */
export const DELAYS: Record<Via, readonly number[]> = { srtla: [2000, 4000, 8000], srt: [500, 1000, 2000, 4000], rtmp: [] };

/** With RTMP the key is `streamid`, the last part of the address, and there is no passphrase. */
export interface BondedInput { via: Via; port: number; latency: number; streamid: string; passphrase: string }

/** What the address of an input that waits for a sender says; null for any other. */
export function readBonded(url: string): BondedInput | null {
  const m = /^(srtla|srt|rtmp):\/\/([^#?/]*):(\d+)(?:\/([^#?]*))?/i.exec(url.trim());
  if (!m) return null;
  const via = m[1]!.toLowerCase() as Via;
  const o = readOptions(url);
  const waits = o.mode === "listener" || (o.mode !== "caller" && ["", "@", "0.0.0.0"].includes(m[2]!));
  if (via !== "srtla" && !waits) return null;
  if (via === "rtmp") {
    const key = /^[^/]+\/(.+)$/.exec(m[4] ?? "")?.[1];
    return key ? { via, port: Number(m[3]), latency: 0, streamid: key, passphrase: "" } : null;
  }
  return { via, port: Number(m[3]), latency: Number(o.latency) || (via === "srt" ? 120 : 2000), streamid: o.streamid ?? "", passphrase: o.passphrase ?? "" };
}

/** The address of the input. `old`: the one it has, whose other options stay. */
export function bondedUrl(b: BondedInput, old = ""): string {
  const { options } = splitAddress(old);
  const rest = options.length ? `#${options.map((o) => (o.value === null ? o.key : `${o.key}=${o.value}`)).join("&")}` : "";
  if (b.via === "rtmp") return `rtmp://:${b.port}/live/${b.streamid}${rest}`;
  return applyOptions(`${b.via}://:${b.port}${rest}`, {
    ...(b.via === "srt" ? { mode: "listener" } : {}), latency: String(b.latency), streamid: b.streamid || undefined, passphrase: b.passphrase || undefined,
  });
}

const inUrl = (host: string) => (host.includes(":") && !host.startsWith("[") ? `[${host}]` : host);

/**
 * The address for the program, the phone or the encoder that sends. In a srt:// one the latency goes in microseconds, as
 * the programs that take it (all with FFmpeg inside) read it.
 */
export function senderUrl(b: BondedInput, host: string): string {
  if (b.via === "rtmp") return `${rtmpServer(b, host)}/${b.streamid}`;
  const keys = { ...(b.streamid ? { streamid: b.streamid } : {}), ...(b.passphrase ? { passphrase: b.passphrase } : {}) };
  const q = new URLSearchParams(b.via === "srt" ? { mode: "caller", ...keys, latency: String(b.latency * 1000) } : { ...keys, latency: String(b.latency) });
  return `${b.via}://${inUrl(host)}:${b.port}?${q}`;
}

/** The part of an RTMP address before the key: programs ask for them apart. */
export const rtmpServer = (b: BondedInput, host: string) => `rtmp://${inUrl(host)}:${b.port}/live`;

/** Whether two receptions cannot be on their ports at once. RTMP uses TCP, and several share a port with a key each. */
export const clash = (a: BondedInput, b: BondedInput) => a.port === b.port && a.via !== "rtmp" && b.via !== "rtmp";

export interface Reception { view: AgentView; index: number; input: BondedInput; peer: LinkPeer | null; link: LinkStats | null }

/** The services with an input that waits for a sender, each with the one it has now. */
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

/** The first port from the usual one that no input or output of the server names. */
export function freePort(views: AgentView[], via: Via = "srtla"): number {
  if (via === "rtmp") return FIRST_PORT.rtmp; // all of them share it
  const used = new Set(views.flatMap((v) => [...v.service.inputs, ...v.service.outputs].map((x) => Number(/:(\d+)(?=[/?#]|$)/.exec(x.url)?.[1] ?? 0))));
  let port = FIRST_PORT[via];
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
