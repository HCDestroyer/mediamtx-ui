import type { HlsStats, LinkStats } from "./links";

// Services: inputs, outputs, PID map, waiting screen, status and agent info. Part of the nodo-agent API types (src/core/agent/types.ts).

export type StreamKind = "video" | "audio" | "subtitle" | "data";
export type BackupMode = "active" | "manual";

export interface AgentStreamSpec {
  pid: number;
  kind: StreamKind;
  lang?: string;
  codec?: string;
  index?: number;
  /** When no stream matches the language, take another of the same kind. */
  fallbackAny?: boolean;
  /** Language the output PMT announces for this PID (ISO 639-2, or "none"); absent follows the source. */
  outLang?: string;
}

export interface AgentProfile {
  serviceId: number;
  pmtPid: number;
  name?: string;
  provider?: string;
  /** Logical channel number sent in a NIT (1-1023); absent sends no NIT. */
  lcn?: number;
  pcrPid?: number;
  streams: AgentStreamSpec[];
  cbrKbps?: number;
  /** The agent measures the stream and assigns the constant bitrate (cbrKbps must be empty). */
  cbrAuto?: boolean;
  /** With a constant rate: schedule pictures and audio by their own timestamps instead of the source clock. */
  paceByTimestamps?: boolean;
  /** Turn the closed captions of H.264 video into data decoders skip, without re-encoding. */
  hideCaptions?: boolean;
}

/** Overrides how one output PID is fed from an input whose structure differs from the profile's selectors. */
export interface AgentMapRule {
  outPid: number;
  /** Feeds the output PID from this exact input PID; absent uses kind/lang/index. */
  inPid?: number;
  kind?: StreamKind;
  lang?: string;
  index?: number;
  /** Language the output announces for this PID while this input is on air; beats the profile's `outLang`. A rule may carry only this. */
  outLang?: string;
}

/** A "transmission signal": takes the channel as soon as it has flow, whatever the list order and the backup mode. */
export interface AgentLive {
  enabled: boolean;
  /** RFC 3339; absent means no limit on that side (no window at all = always armed). */
  from?: string;
  to?: string;
  /** Seconds of clean flow before it takes the channel (0-30; absent = 2). */
  takeAfterSec?: number;
  /** Seconds it stays after the window closes or the flow drops (0-3600; absent = 5). */
  holdSec?: number;
}

export interface AgentInputSpec {
  url: string;
  timeoutSec?: number;
  map?: AgentMapRule[];
  live?: AgentLive;
}

/** Which streams of the output an input carries. PID numbers never matter: the agent rewrites them to the output's. */
export interface AgentCompat {
  /** ok: carries them all; missing: some streams are absent; empty: nothing can feed the output; unknown: no program yet. */
  state: "ok" | "missing" | "empty" | "unknown";
  /** Streams the input lacks (their output PIDs stay empty). */
  missing?: Array<{ outPid: number; kind: StreamKind; lang?: string }>;
  map?: Array<{ outPid: number; inPid: number }>;
  fed: number;
}

export interface AgentLiveStatus {
  /** False while the event input has no flow: its normal waiting state, not a fault. */
  signal: boolean;
  state: "open" | "waiting" | "closed" | "hold";
  onAir?: boolean;
}

export interface AgentService {
  id: string;
  name: string;
  /** Channel number (1-9999), unique among services. */
  number?: number;
  enabled: boolean;
  inputs: AgentInputSpec[];
  backup: { mode: BackupMode; returnDelaySec?: number };
  profile: AgentProfile;
  outputs: Array<{ url: string }>;
  /** Keeps the service out of HTTP play and its playlist. */
  noPlay?: boolean;
  /** Removes the DVB-CSA scrambling with control words from the configured card servers. */
  descramble?: boolean;
  /** Forwards the stream as it arrives, without rebuilding PIDs, tables or counters. */
  passthrough?: boolean;
  /** Also fail over when an input delivers a broken stream, not only when data stops. */
  qualityFailover?: boolean;
  /** Continuity buffer in milliseconds (0 or absent = off). */
  bufferMs?: number;
  /** Id of the card server that answers for this service; absent tries every server in order. */
  cam?: string;
  /** Waiting screen shown while every input is down; absent follows the agent's default (off unless turned on). */
  slate?: SlateChannel;
}

/** Waiting screen of one service. */
/** Backgrounds the agent draws behind the waiting screen's text. */
export type SlateBackground = "dark" | "bars" | "gradient" | "grid";

export interface SlateChannel {
  /** "inherit" (or absent) follows the agent's default, "on" is this service's own, "off" disables it. */
  mode?: "inherit" | "on" | "off";
  /** Big line of the card; absent uses the channel's name. */
  title?: string;
  /** Absent uses the agent's text (universal), then "Sin señal". */
  text?: string;
  /** Absent uses the agent's background. */
  background?: SlateBackground;
  /** Id of an uploaded picture or video (".mp4" / ".mts"); absent draws the card. */
  image?: string;
  /** With a picture: show it alone, without the title and the text over it. */
  hideText?: boolean;
  /** Seconds every input must be down before the screen takes over (3-300, default 10). */
  afterSec?: number;
}

/** The agent-wide default waiting screen. */
export interface SlateSettings {
  enabled: boolean;
  /** The text of every waiting screen; a channel may write its own. */
  text?: string;
  background?: SlateBackground;
  image?: string;
  /** With a picture: show it alone, without the title and the text over it. */
  hideText?: boolean;
  afterSec?: number;
}

/** What the panel asks the agent to draw as a preview. Empty background and image mean the agent's default. */
export interface SlatePreviewCard {
  title: string;
  text: string;
  background: string;
  image?: string;
  hideText?: boolean;
}

export interface SlateState {
  default: SlateSettings;
  images: string[];
  /** False when FFmpeg cannot build the screen on this agent; `error` says why. */
  available: boolean;
  error?: string;
  maxBytes: number;
  maxWidth: number;
  maxHeight: number;
  /** Largest video accepted, and how much of it is played; absent on agents that take only pictures. */
  maxVideoBytes?: number;
  maxVideoSec?: number;
}

/** Waiting screen of a running service (only when one is turned on). */
export interface AgentSlateStatus {
  ready: boolean;
  active: boolean;
  /** Unix seconds when it became active. */
  since?: number;
  reason?: string;
  afterSec: number;
  note?: string;
  error?: string;
}

export interface AgentProgramStream {
  pid: number;
  type: number;
  kind: StreamKind;
  codec: string;
  lang?: string;
}

export interface AgentProgram {
  number: number;
  pmtPid: number;
  pcrPid: number;
  version: number;
  streams: AgentProgramStream[];
}

/** What POST /probe found in an input: "running" when a channel already reads it (nothing was opened). */
export interface ProbeResult {
  program: AgentProgram;
  programs?: number[];
  source: "running" | "read";
}

export interface AgentInputStatus {
  index: number;
  url: string;
  up: boolean;
  active: boolean;
  kbps: number;
  ccErrors: number;
  /** Quality verdict; only for services with qualityFailover and inputs that are up. */
  quality?: { state: "ok" | "degraded"; reason?: string };
  /** Milliseconds since the last data, or -1 when none arrived yet. */
  lastDataMs: number;
  lastError?: string;
  program?: AgentProgram;
  /** Network link of an SRT input. */
  link?: LinkStats;
  /** Native HLS reader (default for .m3u8; #native=0 uses FFmpeg): counters, or the notice of the fallback to FFmpeg. */
  hls?: HlsStats;
  /** Softcam work, present when the service asked to be descrambled. */
  descramble?: DescrambleStatus;
  /** How this input fits the output PIDs (every input, not only the active one). */
  compat?: AgentCompat;
  /** Window of an event input. */
  live?: AgentLiveStatus;
}

export interface DescrambleStatus {
  scrambled: boolean;
  caid?: number;
  descrambled: number;
  dropped: number;
  ecms: number;
  ecmFailed: number;
  /** Milliseconds since the last control word, -1 when none arrived. */
  keyAgeMs: number;
  lastError?: string;
}

export interface AgentOutputStatus {
  index: number;
  url: string;
  up: boolean;
  dropped: number;
  lastError?: string;
  /** Network link of an SRT output, summed over its receivers. */
  link?: LinkStats;
}

export type MapState = "ok" | "fallback" | "missing";

export interface AgentMapEntry {
  outPid: number;
  inPid?: number;
  state: MapState;
  kind: StreamKind;
  /** Language the output announces for this PID. */
  lang?: string;
  /** Language the source gives; absent when it gives none (or nothing feeds the PID). */
  srcLang?: string;
}

export interface AgentEvent {
  at: string;
  level: "info" | "warn" | "error";
  message: string;
}

export interface AgentStatus {
  state: "running" | "stopped";
  /** Index of the active input, or -1. */
  activeInput: number;
  uptimeSec: number;
  outKbps: number;
  pmtVersion: number;
  inputs: AgentInputStatus[];
  mapping: AgentMapEntry[];
  outputs: AgentOutputStatus[];
  events: AgentEvent[];
  /** HTTP play viewers watching right now. */
  viewers?: number;
  /** An operator's choice of input holds; `releaseInput` lets the backup policy move again. */
  pinned?: boolean;
  /** Continuity buffer of the active input; absent when the service has none. */
  /** Set when the constant bitrate is chosen by the agent; cbrKbps is the rate assigned so far (0 = measuring). */
  cbrAuto?: boolean;
  cbrKbps?: number;
  buffer?: { targetMs: number; fillMs: number; playing: boolean; underruns: number };
  /** Waiting screen; while `active` the outputs carry it and `activeInput` is -1. */
  slate?: AgentSlateStatus;
}

export interface AgentView {
  service: AgentService;
  status: AgentStatus;
}

export interface AgentInfo {
  version: string;
  /** First line of `ffmpeg -version`, empty when FFmpeg is not installed. */
  ffmpeg: string;
  mediamtx: boolean;
  startedAt: number;
  /** Build of the agent: "full", "site"... Absent on agents older than editions. */
  edition?: string;
  /** Optional modules of the agent ("dvb", "descramble"...). Absent on agents older than editions, which have them all. */
  modules?: string[];
  /** Modules that are there but turned off (Nodo Radio in the TV edition, until it is turned on); absent when none is. */
  off?: string[];
  /** The node's own name, set by an administrator; absent when none was set (and on older agents). */
  name?: string;
}
