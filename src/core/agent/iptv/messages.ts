import type { IptvSubscriber } from "./subscribers";

// Messages on the TVs. Part of the IPTV module of the agent (src/core/agent/iptv.ts).

export type MessageKind = "evento" | "banner" | "recordatorio" | "anuncio";
export type MessageTarget = "todos" | "paquete" | "zona" | "estado" | "abonado";
/** A message on the TVs (plan §4.11), to whom and when, and how it went. */
/** Where a banner or a reminder shows: a side, a corner or the middle. */
export type MessagePosition =
  | "arriba-izquierda" | "arriba" | "arriba-derecha"
  | "izquierda" | "centro" | "derecha"
  | "abajo-izquierda" | "abajo" | "abajo-derecha";

/** The screen's places in reading order, as the 3 × 3 picker lays them out. */
export const MESSAGE_POSITIONS: MessagePosition[] = [
  "arriba-izquierda", "arriba", "arriba-derecha",
  "izquierda", "centro", "derecha",
  "abajo-izquierda", "abajo", "abajo-derecha",
];

export interface IptvMessage {
  id: number;
  kind: MessageKind;
  title: string;
  text?: string;
  /** The live event's channel (service id) and when it begins (unix). */
  channel?: string;
  eventAt?: number;
  starts?: number;
  ends?: number;
  /** Hours of the day, "HH:MM", both or none. */
  from?: string;
  to?: string;
  maxPerDay?: number;
  target: MessageTarget;
  targetValue?: string;
  kids?: boolean;
  /** A banner: seconds it stays up (0 or absent: the TV's own, 10). */
  seconds?: number;
  /** A banner or a reminder: where it shows; absent, the kind's own place. */
  position?: MessagePosition;
  /** Hash of its picture, when it has one. */
  image?: string;
  /** Shown a single time on each TV: at once on those that are on, and on the others when they start. */
  once?: boolean;
  /** How many TVs saw a single-time message. */
  reach?: number;
  active: boolean;
  created: number;
  updated: number;
  shown: number;
  closed: number;
  watched: number;
}

/** Whether a message is meant for a subscriber: the server's rule, for the subscriber's sheet. */
export function messageFor(m: Pick<IptvMessage, "target" | "targetValue">, s: Pick<IptvSubscriber, "id" | "username" | "zone" | "state" | "overdue" | "packageId">): boolean {
  const v = m.targetValue ?? "";
  switch (m.target) {
    case "todos": return true;
    case "paquete": return String(s.packageId ?? "") === v;
    case "zona": return (s.zone ?? "").trim().toLowerCase() === v.toLowerCase();
    case "estado": return (s.state === "corte" ? "corte" : s.overdue ? "moroso" : s.state) === v;
    case "abonado": return String(s.id) === v || s.username === v;
  }
  return false;
}

/** Whether a message is on now: active, between its dates and hours; a live event until an hour after it begins. */
export function messageLive(m: Pick<IptvMessage, "active" | "kind" | "starts" | "ends" | "eventAt" | "from" | "to">, now = new Date()): boolean {
  const u = now.getTime() / 1000;
  if (!m.active || (m.starts && u < m.starts) || (m.ends && u >= m.ends)) return false;
  if (m.kind === "evento" && u > (m.eventAt ?? 0) + 3600) return false;
  if (m.from && m.to) {
    const hm = `${String(now.getHours()).padStart(2, "0")}:${String(now.getMinutes()).padStart(2, "0")}`;
    return m.from <= m.to ? hm >= m.from && hm < m.to : hm >= m.from || hm < m.to;
  }
  return true;
}
