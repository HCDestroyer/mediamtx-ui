import { AgentError, UNREACHABLE, type AgentClient } from "./api";
import { DEMO_AGENT_URL } from "./demo";

export type VideoState = "uploading" | "queued" | "converting" | "ready" | "failed";
export type VideoQuality = "light" | "normal" | "high";

/** A video that channels can play in a loop: uploaded in any common format, converted once by the agent. */
export interface LoopVideo {
  id: string;
  name: string;
  state: VideoState;
  quality: VideoQuality;
  /** Bytes of the file as it was uploaded, and how many have arrived. */
  size: number;
  received: number;
  /** Of the conversion. */
  percent?: number;
  why?: string;
  finalSize?: number;
  durationSec?: number;
  width?: number;
  height?: number;
  kbps?: number;
  at: number;
  /** The input address that plays it, once it is ready. */
  url?: string;
}

export interface VideosState {
  videos: LoopVideo[];
  available: boolean;
  error?: string;
  maxBytes: number;
  freeMB?: number;
}

const base = "/api/v1/videos";
/** One request each: a cut costs only the last one. */
export const PIECE = 4 << 20;
/** For a proxy in the way that takes no more than a megabyte. */
export const SMALL_PIECE = 900 << 10;
const PIECE_TIMEOUT = 180000;
const TRIES = 8;

const wait = (ms: number) => new Promise((r) => setTimeout(r, ms));

/** True while something is still moving in the list. */
export const isBusy = (v: LoopVideo) => v.state === "uploading" || v.state === "queued" || v.state === "converting";

/** The video that an address plays, if it is one of these. */
export function videoOfAddress(address: string, list: LoopVideo[]): LoopVideo | undefined {
  const path = address.trim().split("#")[0];
  return list.find((v) => v.url && v.url.split("#")[0] === path);
}

/** The file as one of these videos, whatever it is called: the agent looks at its bytes. */
export const isVideoFile = (f: { type: string; name: string }) => f.type.startsWith("video/")
  || ((!f.type || f.type === "application/octet-stream") && /\.(mp4|m4v|mov|ts|mts|m2ts|mkv|webm|avi|wmv|flv|mpe?g|vob)$/i.test(f.name));

export function videosApi(client: AgentClient, pause: (ms: number) => Promise<unknown> = wait) {
  // The demo agent answers through the JSON transport only: there a piece is just its length.
  const demo = client.baseUrl === DEMO_AGENT_URL;
  const list = () => client.request<VideosState>("GET", base);
  const piece = async (id: string, offset: number, part: Blob): Promise<LoopVideo> => {
    const path = `${base}/${encodeURIComponent(id)}/data?offset=${offset}`;
    if (demo) return client.request<LoopVideo>("PUT", path, { size: part.size });
    return (await client.binary("PUT", path, part, PIECE_TIMEOUT)).json() as Promise<LoopVideo>;
  };
  const api = {
    list,
    /** Announces the file and sends it piece by piece, going on from where it was if the network fails for a moment. */
    upload: async (file: File, opts: { quality: VideoQuality; maxSec?: number; onStart?: (v: LoopVideo) => void; onProgress?: (percent: number) => void }): Promise<LoopVideo> => {
      let v = await client.request<LoopVideo>("POST", base, { name: file.name, quality: opts.quality, size: file.size, maxSec: opts.maxSec ?? 0 });
      const { id } = v;
      opts.onStart?.(v);
      for (let failed = 0, most = PIECE; v.state === "uploading";) {
        try {
          v = await piece(id, v.received, file.slice(v.received, v.received + most));
          failed = 0;
        } catch (e) {
          if (e instanceof AgentError && e.status === 413 && most > SMALL_PIECE) {
            most = SMALL_PIECE;
            continue;
          }
          const passing = e instanceof AgentError && (e.status === UNREACHABLE || e.status === 409 || e.status >= 500) && e.status !== 507;
          failed += 1;
          if (!passing || failed >= TRIES) throw e;
          await pause(1000 * failed);
          const now = (await list().catch(() => null))?.videos;
          const found = now?.find((x) => x.id === id);
          if (now && !found) throw e; // somebody deleted it
          v = found ?? v;
        }
        opts.onProgress?.(Math.floor((v.received * 100) / Math.max(1, v.size)));
      }
      return v;
    },
    /** Waits for the conversion; null when it was deleted meanwhile. */
    ready: async (id: string, onProgress?: (percent: number) => void): Promise<LoopVideo | null> => {
      for (;;) {
        const v = (await list()).videos.find((x) => x.id === id);
        if (!v || !isBusy(v)) return v ?? null;
        onProgress?.(v.percent ?? 0);
        await pause(1500);
      }
    },
    poster: async (id: string): Promise<string> => {
      const r = await client.request<{ contentType: string; data: string }>("GET", `${base}/${encodeURIComponent(id)}/poster`);
      return `data:${r.contentType};base64,${r.data}`;
    },
    remove: (id: string) => client.request<void>("DELETE", `${base}/${encodeURIComponent(id)}`),
    /** Makes a waiting screen of a converted video, which leaves the list; gives the id of the picture. */
    toSlate: async (id: string) => (await client.request<{ id: string }>("POST", "/api/v1/slate/images", { video: id }, 180000)).id,
  };
  return api;
}

export type VideosApi = ReturnType<typeof videosApi>;
