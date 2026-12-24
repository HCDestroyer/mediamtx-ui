// Radio stations for Nodo Play's «Radio» section. Part of the IPTV module of the agent (src/core/agent/iptv.ts).

/** A station of the list. `url` is the stream (Icecast, SHOUTcast, HTTP, a .pls/.m3u or HLS); the TVs never see it. */
export interface IptvRadio {
  id: number;
  name: string;
  url: string;
  logo?: string;
  genre?: string;
  /** Fit for kids mode: a TV in kids mode lists only these. */
  kids?: boolean;
  /** The packages that carry it; empty means every subscriber. */
  packages: number[];
  active: boolean;
  pos: number;
}

/** What «Probar» found when this Nodo opened the station. */
export interface RadioProbe {
  ok: boolean;
  format?: string;
  bitrate?: number;
  name?: string;
  /** An HLS playlist, which this Nodo follows live and sends as one stream. */
  hls?: boolean;
  /** The station sends the song's title (ICY), which the TVs show. */
  titles?: boolean;
  code?: "hls_cifrado" | "hls_fmp4" | "playlist" | "http" | "sin_audio" | "sin_respuesta";
  detail?: string;
}

/** The kind of audio in words: "MP3", "AAC"… from the stream's type. */
export function audioKind(format?: string): string {
  const f = (format ?? "").toLowerCase();
  if (f.includes("mpeg") || f.includes("mp3")) return "MP3";
  if (f.includes("aac") || f.includes("mp4")) return "AAC";
  if (f.includes("ogg") || f.includes("opus")) return "Ogg";
  return f ? f.replace(/^audio\//, "").toUpperCase() : "";
}
