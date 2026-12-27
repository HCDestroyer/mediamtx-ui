import type { HttpResponse } from "../http";
import type { LoopVideo, VideoQuality } from "./videos";

const ok = (data: unknown, status = 200): HttpResponse => ({ status, ok: true, data });
const fail = (status: number, error: string): HttpResponse => ({ status, ok: false, data: { error } });
const SHAPE: Record<VideoQuality, { width: number; height: number; kbps: number }> = {
  light: { width: 854, height: 480, kbps: 1238 }, normal: { width: 1280, height: 720, kbps: 2404 }, high: { width: 1920, height: 1080, kbps: 5301 },
};
const POSTER = btoa(`<svg xmlns="http://www.w3.org/2000/svg" width="320" height="180"><rect width="320" height="180" fill="#1e3a8a"/><polygon points="145,70 145,110 182,90" fill="#e5e7eb"/></svg>`);
const CONVERTS_MS = 8000;

type Stored = LoopVideo & { since?: number };

/** The videos in a loop of the demo agent: they take a few seconds to convert, whatever they are. */
export function createDemoVideos(now: () => number, inUse: (path: string) => string | undefined) {
  let next = 1;
  const path = (id: string) => `file:///etc/nodo/nodo/videos/${id}.ts`;
  const finish = (v: Stored): Stored => {
    const shape = SHAPE[v.quality];
    const finalSize = Math.min(Math.round(v.size * 0.8), Math.max(1 << 20, Math.round(v.size * 0.24)));
    return { ...v, ...shape, state: "ready", percent: undefined, since: undefined, finalSize, durationSec: Math.round((finalSize * 8) / shape.kbps / 1000), url: `${path(v.id)}#rate=${shape.kbps}` };
  };
  let list: Stored[] = [finish({ id: "a10000000000", name: "Promoción de temporada", state: "ready", quality: "normal", size: 412 << 20, received: 412 << 20, at: Math.floor(now() / 1000) - 86400 })];
  const turn = () => {
    list = list.map((v) => {
      if (!v.since) return v;
      const done = ((now() - v.since) / CONVERTS_MS) * 100;
      return done >= 100 ? finish(v) : { ...v, percent: Math.floor(done) };
    });
  };
  const view = ({ since: _, ...v }: Stored): LoopVideo => v;

  const routes = (method: string, at: string, query: URLSearchParams, body: unknown): HttpResponse => {
    turn();
    const [id, what] = at.slice("/api/v1/videos".length).split("/").filter(Boolean);
    if (!id) {
      if (method === "GET") return ok({ videos: [...list].reverse().map(view), available: true, maxBytes: 8 * 2 ** 30, freeMB: 182_000 });
      const b = body as { name: string; quality: VideoQuality; size: number };
      if (!SHAPE[b.quality] || !(b.size > 0)) return fail(422, "invalid video");
      const v: Stored = { id: `b${String(next++).padStart(11, "0")}`, name: b.name.replace(/\.[^.]+$/, "") || "Video", state: "uploading", quality: b.quality, size: b.size, received: 0, at: Math.floor(now() / 1000) };
      list.push(v);
      return ok(view(v), 201);
    }
    const i = list.findIndex((v) => v.id === id);
    const v = list[i];
    if (!v) return fail(404, "no such video");
    if (what === "poster") return v.state === "ready" ? ok({ contentType: "image/svg+xml", data: POSTER }) : fail(404, "no such picture");
    if (what === "data" && method === "PUT") {
      if (v.state !== "uploading" || Number(query.get("offset")) !== v.received) return fail(409, "this piece does not follow the last one");
      const received = Math.min(v.size, v.received + ((body as { size?: number })?.size ?? 0));
      list[i] = { ...v, received, ...(received === v.size ? { state: "converting" as const, percent: 0, since: now() } : {}) };
      return ok(view(list[i]!));
    }
    if (method === "DELETE") {
      const channel = v.url && inUse(path(id));
      if (channel) return fail(409, `the channel ${channel} plays this video; change its input first`);
      list.splice(i, 1);
      return { status: 204, ok: true, data: null };
    }
    return fail(405, "method not allowed");
  };
  /** Takes a converted video out of the list, as the waiting screen does. */
  const take = (id: string) => {
    turn();
    const found = list.some((v) => v.id === id && v.state === "ready");
    if (found) list = list.filter((v) => v.id !== id);
    return found;
  };
  return { routes, take };
}
