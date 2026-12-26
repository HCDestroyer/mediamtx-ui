/** Spanish labels for the source and reader types reported by the API. */
const SOURCE_LABELS: Record<string, string> = {
  hlsSource: "HLS (extrae)",
  mpegtsSource: "MPEG-TS / UDP",
  rtpSource: "RTP",
  rtmpSource: "RTMP (extrae)",
  rtspSource: "RTSP (extrae)",
  srtSource: "SRT (extrae)",
  webRTCSource: "WebRTC (extrae)",
  moqSource: "MoQ (extrae)",
  rpiCameraSource: "Cámara Raspberry Pi",
  redirect: "Redirección",
  rtmpConn: "RTMP (publicador)",
  rtmpsConn: "RTMPS (publicador)",
  rtspSession: "RTSP (publicador)",
  rtspsSession: "RTSPS (publicador)",
  srtConn: "SRT (publicador)",
  webRTCSession: "WebRTC (publicador)",
  moqSession: "MoQ (publicador)",
};

const READER_LABELS: Record<string, string> = {
  hlsSession: "HLS",
  rtmpConn: "RTMP",
  rtmpsConn: "RTMPS",
  rtspConn: "RTSP",
  rtspSession: "RTSP",
  rtspsConn: "RTSPS",
  rtspsSession: "RTSPS",
  srtConn: "SRT",
  webRTCSession: "WebRTC",
  moqSession: "MoQ",
  hidden: "Interno",
};

const PULLED = /Source$/;

export interface Origin {
  /** Name of the protocol, "SRT"; empty for what comes from this same server. */
  protocol: string;
  /** Whether the server fetches it or somebody sends it. */
  how: "pulled" | "pushed" | "local";
}

/** How the signal of a path comes in, from the source type the API reports. */
export function originOf(type: string): Origin {
  if (type === "redirect" || type === "rpiCameraSource") return { protocol: "", how: "local" };
  return { protocol: sourceLabel(type).replace(/ \((extrae|publicador)\)$/, ""), how: PULLED.test(type) ? "pulled" : "pushed" };
}

const SCHEMES: Array<[RegExp, string]> = [
  [/^srt:/i, "SRT"], [/^rtmps?:/i, "RTMP"], [/^rtsps?(\+\w+)?:/i, "RTSP"], [/^https?:/i, "HLS"],
  [/^udp\+mpegts:/i, "UDP (MPEG-TS)"], [/^unix\+mpegts:/i, "MPEG-TS"], [/^(udp|unix)\+rtp:/i, "RTP"], [/^wheps?:/i, "WebRTC"],
];

/** Protocol of the address a path is fetched from, or null while it is not a known one. */
export const protocolOf = (url: string): string | null => SCHEMES.find(([re]) => re.test(url.trim()))?.[1] ?? null;

export const sourceLabel = (type: string): string => SOURCE_LABELS[type] ?? type;
export const readerLabel = (type: string): string => READER_LABELS[type] ?? type;
