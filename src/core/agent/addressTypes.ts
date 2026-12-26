/**
 * Address types the agent accepts (agent/internal/media NewInput / NewOutput), so the editor can offer them in a list
 * instead of making people remember the scheme. Picking one fills a template; typing keeps working as before.
 */

export type AddressRole = "input" | "output";

export interface AddressType {
  id: string;
  /** Spanish label shown in the list. */
  label: string;
  /** The address it writes. */
  template: string;
  /** The part of the template to replace first (selected after picking): the host, group or path. */
  edit: string;
}

const INPUT_TYPES: AddressType[] = [
  { id: "udp", label: "UDP (multicast o unicast)", template: "udp://239.255.1.1:1234", edit: "239.255.1.1:1234" },
  { id: "rtp", label: "RTP", template: "rtp://239.255.1.1:5004", edit: "239.255.1.1:5004" },
  { id: "srt-caller", label: "SRT, llamar a un servidor", template: "srt://servidor:9000#mode=caller&latency=2000", edit: "servidor:9000" },
  { id: "srt-listener", label: "SRT, esperar conexión", template: "srt://:9000#mode=listener&latency=2000", edit: "9000" },
  { id: "srtla", label: "SRTLA, varios enlaces a la vez", template: "srtla://:5000#latency=2000", edit: "5000" },
  { id: "http", label: "HTTP (MPEG-TS)", template: "http://servidor:8000/canal", edit: "servidor:8000/canal" },
  { id: "hls", label: "HLS (.m3u8)", template: "https://servidor/canal/index.m3u8", edit: "servidor/canal" },
  { id: "rtsp", label: "RTSP", template: "rtsp://camara:554/stream1", edit: "camara:554/stream1" },
  { id: "rtmp", label: "RTMP, leer de un servidor", template: "rtmp://servidor/app/clave", edit: "servidor/app/clave" },
  { id: "rtmp-listener", label: "RTMP, esperar conexión", template: "rtmp://:1945/live/clave-del-canal", edit: "clave-del-canal" },
  { id: "mediamtx", label: "Ruta de MediaMTX", template: "mediamtx://canal", edit: "canal" },
  { id: "dvb", label: "Sintonizador DVB", template: "dvb://rx1#pnr=1001", edit: "rx1" },
  { id: "file", label: "Archivo .ts en bucle", template: "file:///var/lib/nodo/video.ts", edit: "/var/lib/nodo/video.ts" },
];

const OUTPUT_TYPES: AddressType[] = [
  { id: "udp", label: "UDP (multicast o unicast)", template: "udp://239.255.10.1:1234#ttl=16", edit: "239.255.10.1:1234" },
  { id: "rtp", label: "RTP", template: "rtp://239.255.10.1:5004#ttl=16", edit: "239.255.10.1:5004" },
  { id: "srt-listener", label: "SRT, esperar receptores", template: "srt://:9100#mode=listener&latency=2000", edit: "9100" },
  { id: "srt-caller", label: "SRT, enviar a un servidor", template: "srt://servidor:9000#mode=caller&latency=2000", edit: "servidor:9000" },
  { id: "srtla", label: "SRTLA, por varias redes a la vez", template: "srtla://servidor:5000#latency=2000", edit: "servidor:5000" },
  { id: "http", label: "HTTP (servir MPEG-TS)", template: "http://0.0.0.0:8100/canal", edit: "8100/canal" },
  { id: "mediamtx", label: "Ruta de MediaMTX", template: "mediamtx://canal", edit: "canal" },
  { id: "rtmp", label: "RTMP", template: "rtmp://servidor/app/clave", edit: "servidor/app/clave" },
  { id: "rtsp", label: "RTSP", template: "rtsp://servidor:8554/canal", edit: "servidor:8554/canal" },
  { id: "file", label: "Archivo (diagnóstico)", template: "file:///var/lib/nodo/salida.ts", edit: "/var/lib/nodo/salida.ts" },
];

export const addressTypes = (role: AddressRole): AddressType[] => (role === "input" ? INPUT_TYPES : OUTPUT_TYPES);

/** The type of what is typed, or null when it names none the role accepts (or nothing is typed yet). */
export function detectAddressType(text: string, role: AddressRole): string | null {
  const m = /^([a-z][a-z0-9+.-]*):\/\/([^#]*)(#.*)?$/i.exec(text.trim());
  if (!m) return null;
  const scheme = m[1]!.toLowerCase();
  const rest = m[2] ?? "";
  const opts = (m[3] ?? "").toLowerCase();
  let id: string;
  switch (scheme) {
    case "srt": {
      const mode = /[#&]mode=(\w+)/.exec(opts)?.[1];
      // auto (no mode) listens when the host is empty, @ or 0.0.0.0, as the agent does.
      const listener = mode === "listener" || (mode !== "caller" && /^(@|0\.0\.0\.0)?(:|$)/.test(rest));
      id = listener ? "srt-listener" : "srt-caller";
      break;
    }
    case "http":
    case "https":
      id = role === "input" && /\.m3u8/i.test(rest) ? "hls" : "http";
      if (role === "output" && scheme === "https") return null;
      break;
    case "rtsps":
      id = "rtsp";
      break;
    case "rtmp":
      id = role === "input" && (/[#&]mode=listener/.test(opts) || /^(@|0\.0\.0\.0)?:/.test(rest)) ? "rtmp-listener" : "rtmp";
      break;
    case "rtmps":
      id = "rtmp";
      break;
    default:
      id = scheme;
  }
  return addressTypes(role).some((t) => t.id === id) ? id : null;
}

/** True when the text is empty or still one of the templates, untouched: picking another type may replace it. */
const replaceable = (text: string, role: AddressRole) => {
  const v = text.trim();
  return v === "" || addressTypes(role).some((t) => t.template === v) || /^[a-z][a-z0-9+.-]*:\/\/$/i.test(v);
};

const SCHEME: Record<string, string> = {
  udp: "udp", rtp: "rtp", "srt-caller": "srt", "srt-listener": "srt", srtla: "srtla", http: "http", hls: "https", rtsp: "rtsp", rtmp: "rtmp", "rtmp-listener": "rtmp", mediamtx: "mediamtx", dvb: "dvb", file: "file",
};

/**
 * The address after picking a type. Empty (or an untouched template): the template, with `select` = the range to
 * type over. Something typed: the scheme changes and the host, port or path stay, so nothing written is lost. Options
 * stay within the same protocol (http and https count as one); another protocol would not accept them, so they go.
 * SRT gets the mode of the type picked.
 */
export function applyAddressType(text: string, id: string, role: AddressRole): { value: string; select?: [number, number] } {
  const type = addressTypes(role).find((t) => t.id === id);
  if (!type) return { value: text };
  if (replaceable(text, role)) {
    const start = type.template.indexOf(type.edit);
    return { value: type.template, select: start >= 0 ? [start, start + type.edit.length] : undefined };
  }
  const m = /^([a-z][a-z0-9+.-]*):\/\/(.*)$/i.exec(text.trim());
  let rest = m ? m[2]! : text.trim();
  const family = (scheme: string) => scheme.toLowerCase().replace(/s$/, "");
  if (!m || family(m[1]!) !== family(SCHEME[id]!)) rest = rest.split("#")[0]!;
  if (id === "srt-caller" || id === "srt-listener") {
    const mode = id === "srt-caller" ? "caller" : "listener";
    rest = /[#&]mode=\w+/.test(rest) ? rest.replace(/([#&])mode=\w+/, `$1mode=${mode}`) : `${rest}${rest.includes("#") ? "&" : "#"}mode=${mode}`;
  }
  if (id === "rtmp-listener" && detectAddressType(`rtmp://${rest}`, role) !== id) rest = `:1945/${/\/(.+\/.+)/.exec(rest)?.[1] ?? "live/clave-del-canal"}`;
  return { value: `${SCHEME[id]}://${rest}` };
}
