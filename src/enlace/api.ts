// The local API of Nodo Enlace (apps/enlace/link).

export type Use = "" | "reserve" | "off";

export interface Settings {
  address: string;
  uses?: Record<string, Use>;
  mirror?: boolean;
  port: number;
  network?: boolean;
  on?: boolean;
  obs?: boolean;
  obsHost?: string;
  want?: Want;
  hevc?: boolean;
  fixed?: boolean;
  // What the program finds out by itself; it ignores these when they come from here.
  measured?: { id: string; name: string; mbps: number }[];
  measuredAt?: number;
  userProfile?: string;
  using?: Plan;
}

export type Want = "" | "motion" | "most" | "save";
export const WANTS: Want[] = ["", "motion", "most", "save"];

/** A stream that this computer and its links manage. */
export interface Plan {
  encoder: { id: string; name: string; hevc: boolean }; preset: string;
  width: number; height: number; rate: { num: number; den: number }; video: number; audio: number; by?: "links" | "computer" | "canvas";
}

export interface Network { id: string; name: string; kind: string; ip: string; use: Use; virtual: boolean; gateway: boolean }

export type LinkState = "off" | "error" | "connecting" | "live" | "idle" | "silent";

export interface LinkStatus {
  id: string; name: string; kind: string; use: Use; state: LinkState; error?: string;
  mbps: number; share: number; rttMs: number; lossPct: number; bytes: number; history: number[];
}

export interface Status { listen: string; connected: boolean; source: boolean; since?: number; mbps: number; bytes: number; error?: string; links: LinkStatus[] }

export interface Obs { connected: boolean; version?: string; streaming: boolean; ready: boolean; dropped: number; frames: number; error?: string; own?: boolean; profile?: string; cpu?: number; fps?: number; trouble?: "render" | "encode"; video?: number }

export interface State {
  version: string;
  settings: Settings;
  hasObsPassword: boolean;
  networks: Network[];
  running: boolean;
  error?: string;
  status?: Status;
  source?: { url: string; port: number; lan?: string; streamid: string; passphrase: string; latency: number; server: string };
  obs: Obs;
  gear: { cpu: string; threads: number; memoryMB: number; gpus: { name: string; maker: string; memoryMB: number }[] };
  plan: Plan;
  short: boolean;
  measuring: boolean;
  measureError?: string;
  canHevc: boolean;
}

export type ObsDo = "find" | "setup" | "start" | "stop" | "restore" | "lighten";

async function call(method: string, path: string, body?: unknown): Promise<State> {
  const r = await fetch(`api/${path}`, { method, headers: body ? { "Content-Type": "application/json" } : undefined, body: body ? JSON.stringify(body) : undefined });
  if (!r.ok) {
    const said = await r.json().catch(() => null) as { error?: string } | null;
    throw new Error(said?.error ?? `HTTP ${r.status}`);
  }
  return await r.json() as State;
}

export const api = {
  state: () => call("GET", "state"),
  save: (s: Settings, obsPassword?: string) => call("PUT", "settings", { ...s, ...(obsPassword === undefined ? {} : { obsPassword }) }),
  connect: () => call("POST", "connect"),
  disconnect: () => call("POST", "disconnect"),
  measure: () => call("POST", "measure"),
  obs: (what: ObsDo) => call("POST", `obs/${what}`),
};

/** How the whole is, in one word: what the page says at the top. */
export type Overall = "off" | "connecting" | "ready" | "live" | "weak" | "lost";

export function overall(s: State): Overall {
  if (!s.running || !s.status) return "off";
  const { status } = s;
  if (!status.connected) return status.links.some((l) => l.state === "silent") ? "lost" : "connecting";
  if (!status.source) return "ready";
  return status.links.filter((l) => l.state === "live" || l.state === "idle").length > 1 ? "live" : "weak";
}

/** The networks with what each link does now, those of use first; the rest are for the end of the list. */
export function joined(s: State): { main: (Network & { link?: LinkStatus })[]; rest: (Network & { link?: LinkStatus })[] } {
  const all = s.networks.map((n) => ({ ...n, link: s.status?.links.find((l) => l.id === n.id) }));
  const rest = (n: Network) => (n.virtual || !n.gateway) && n.use === "off";
  return { main: all.filter((n) => !rest(n)), rest: all.filter(rest) };
}

/** Whether OBS has something other than what would suit it now. The rate changes by itself, so a little more or less is the same. */
export function outdated(s: State): boolean {
  const { plan, settings: { using } } = s;
  return Boolean(s.obs.own && using) && (plan.width !== using!.width || plan.height !== using!.height || plan.rate.num !== using!.rate.num || plan.rate.den !== using!.rate.den
    || plan.encoder.id !== using!.encoder.id || Math.abs(plan.video - using!.video) > using!.video * 0.1);
}
