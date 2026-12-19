/** JSON of the nodo-agent API (see agent/README.md). */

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
  /** The node's own name, set by an administrator; absent when none was set (and on older agents). */
  name?: string;
}

/** State of the additional MediaMTX configuration file (GET /api/v1/mediamtx/config). */
export interface MtxConfigState {
  basePath: string;
  baseFound: boolean;
  /** The generated file MediaMTX must be started with. */
  outPath: string;
  outFound: boolean;
  /** Text of the additional file. */
  overlay: string;
  /** True when changes are checked with `mediamtx --validate-conf`, false for the basic checks only. */
  validator: boolean;
  canUndo: boolean;
}

export type MtxValidation = { ok: true; merged: string } | { ok: false; error: string };

/** MediaMTX running as a child of the agent. */
export interface ProcessStatus {
  state: "stopped" | "starting" | "running" | "crashed";
  /** The operator wants it running (it comes back after an agent restart). */
  enabled: boolean;
  pid?: number;
  /** Unix seconds when the current process started. */
  since?: number;
  restarts: number;
  lastExit?: string;
  binary?: string;
}

export interface MediaMtxBinaries {
  /** Newest first. */
  installed: string[];
  /** Selected version, or an empty string. */
  current: string;
  /** Absent when the agent cannot run MediaMTX (no managed configuration). */
  process?: ProcessStatus;
}

export type ToolId = "ffmpeg" | "tsduck" | "dvblast";

export interface ToolInfo {
  id: ToolId;
  found: boolean;
  path?: string;
  version?: string;
}

export interface BinariesState {
  mediamtx: MediaMtxBinaries;
  tools: ToolInfo[];
}

export interface ProcessView {
  status: ProcessStatus;
  logs: string[];
}

export interface HostInterface {
  name: string;
  up: boolean;
  /** 0 when the driver does not report it. */
  speedMbps: number;
  /** Loopback, bridges, veth, tunnels: no physical device behind them. */
  virtual: boolean;
  /** IP addresses as CIDR, IPv4 first. */
  addrs?: string[];
  mac?: string;
  rxBytes: number;
  txBytes: number;
  rxBps: number;
  txBps: number;
  /**
   * Real errors over the last minute: damaged frames (CRC, frame), queue overflows (FIFO, missed) and transmit
   * errors. Older agents also counted plain drops here.
   */
  recentErrors: number;
  /** Breakdown of recentErrors. Absent on older agents. */
  recentCrc?: number;
  recentFrame?: number;
  recentFifo?: number;
  recentMissed?: number;
  recentTx?: number;
  /** Plain receive drops over the last minute (frames nobody wanted, such as multicast without a subscriber). */
  recentDrops?: number;
}

export interface HostGpu {
  vendor: "nvidia" | "intel" | "amd" | "other";
  device: string;
  render?: string;
}

export interface HostDvbAdapter {
  index: number;
  frontends: number;
  vendor?: string;
  device?: string;
  address?: string;
  /** Kernel module, for example tbsecp3. */
  driver?: string;
}

export interface HostPciCard {
  address?: string;
  vendor: string;
  device: string;
  /** Empty when no driver is bound to the card. */
  driver?: string;
}

export type FindingLevel = "ok" | "info" | "warn";

/** One observation of the advisor. The agent sends the id and the numbers; the panel writes the text. */
export interface HostFinding {
  id: string;
  level: FindingLevel;
  params?: Record<string, string | number>;
}

export interface HostView {
  cpu: { model: string; cores: number };
  cpuUsage: number;
  memory: { totalKB: number; availableKB: number };
  uptimeSec: number;
  load: [number, number, number];
  rates: HostInterface[];
  udp: { inDatagrams: number; inErrors: number; rcvbufErrors: number };
  recentUdpDrops: number;
  /** UDP datagrams the host failed to send (send buffer full) over the last minute. Absent on older agents. */
  recentUdpSendDrops?: number;
  /** Findings the agent can fix itself with a click. Absent on older agents. */
  tunable?: string[];
  gpus: HostGpu[];
  dvb: HostDvbAdapter[];
  pciCards: HostPciCard[];
  findings: HostFinding[];
  disks?: Array<{ path: string; totalMB: number; freeMB: number }>;
  /** Default routes of the main table and the source rules in place. Absent on older agents. */
  exits?: {
    defaults: Array<{ iface: string; gateway: string; metric: number }>;
    rules: Array<{ from: string; table: string }>;
    rulesKnown: boolean;
  };
}

export type PlayAction = "allow" | "deny";

export interface PlayPool {
  name: string;
  /** Single addresses or CIDR ranges, IPv4 or IPv6. */
  entries: string[];
}

/** Exactly one of `pool` and `address` is set. */
export interface PlayRule {
  action: PlayAction;
  pool?: string;
  address?: string;
}

export interface PlayUser {
  name: string;
  /** Empty for a new user: the agent generates one. */
  token: string;
}

/** Access configuration of HTTP play. Rules are evaluated in order and the first match wins. */
export interface PlayConfig {
  enabled: boolean;
  requireAuth: boolean;
  default: PlayAction;
  maxViewers: number;
  pools: PlayPool[];
  rules: PlayRule[];
  users: PlayUser[];
}

export interface PlayClient {
  id: number;
  service: string;
  ip: string;
  user?: string;
  /** Unix seconds. */
  since: number;
  bytes: number;
}

/** One Astra stream as converted by the agent. */
export interface AstraImportItem {
  sourceId: string;
  name: string;
  status: "ok" | "skipped" | "error";
  error?: string;
  warnings?: string[];
  service?: AgentService;
}

export interface AstraImportReport {
  dryRun: boolean;
  created: number;
  items: AstraImportItem[];
}

/** Receivers and card servers found in an Astra export (never carries passwords or keys). */
export interface AstraConfigReport {
  dryRun: boolean;
  receiversCreated: number;
  serversCreated: number;
  receivers: { sourceId: string; status: "ok" | "skipped" | "error"; error?: string }[];
  servers: { sourceId: string; status: "ok" | "skipped" | "error"; error?: string }[];
}

/** What an import of a whole-node configuration file did (or, in a dry run, would do) to one part of the node. */
export interface NodeConfigSection {
  created: number;
  updated: number;
  skipped: number;
  removed: number;
  warnings: string[];
  errors: string[];
}

export interface NodeConfigReport {
  dryRun: boolean;
  mode: "merge" | "replace";
  applied: boolean;
  sections: Partial<Record<"services" | "play" | "dvb" | "softcam" | "accounts" | "node", NodeConfigSection>>;
  errors: string[];
}

/** The whole-node configuration file (`nodo-config`). It holds passwords when `containsSecrets`. */
export interface NodeConfigDocument {
  format: "nodo-config";
  version: number;
  exportedAt: string;
  agentVersion?: string;
  containsSecrets: boolean;
  [section: string]: unknown;
}

export type AuditKind = "change" | "service" | "auth" | "system";

/** One line of the agent's history. */
export interface AuditEntry {
  id: number;
  at: string;
  kind: AuditKind;
  level: "info" | "warn" | "error";
  actor?: string;
  ip?: string;
  service?: string;
  action?: string;
  message: string;
  detail?: string[];
  /** The IPTV item a change is about (a subscriber's id, a reseller's user); older agents omit it. */
  target?: string;
}

export interface AuditQuery {
  service?: string;
  kind?: AuditKind;
  level?: "warn" | "error";
  q?: string;
  before?: number;
  limit?: number;
}

/** Result of the on-demand self-test of the machine. */
export interface BenchResult {
  cores: number;
  seconds: number;
  cpuMBps: number;
  diskWriteMBps: number;
  diskReadMBps: number;
  loopbackPps: number;
  loopbackMbps: number;
  loopbackLossPct: number;
  channels8Mbps: number;
  limit: "cpu" | "disk" | "network";
  notes: string[];
}

/** Network link of an SRT input or output. */
export interface HlsStats {
  engine: "native" | "ffmpeg-fallback";
  mediaSequence: number;
  targetDuration: number;
  segments: number;
  skipped: number;
  retries: number;
  discontinuities: number;
  reloads: number;
  lastStatus?: number;
  /** Segments of the playlist newer than the one being sent. */
  lagSegments: number;
  /** Why FFmpeg reads the input instead (fMP4, LL-HLS, encryption, separate audio). */
  notice?: string;
}

export interface LinkStats {
  peers: number;
  rttMs: number;
  mbps: number;
  capacityMbps?: number;
  lost: number;
  retransmitted: number;
  dropped: number;
  lossPct: number;
  /** Health over the last 10 and 60 seconds (the totals above are since the connection began). */
  win10?: LinkWindow;
  win60?: LinkWindow;
  /** Lowest negotiated delivery delay of the peers, in ms. */
  latencyMs?: number;
  /** Diagnosis of the peers, worst first; codes are translated by the panel. */
  findings?: LinkFinding[];
  /** Each live connection of the link (never includes the stream id). */
  conns?: LinkPeer[];
  /** Recent refused connection attempts, grouped by address and reason. */
  rejected?: LinkRejection[];
}

/** Recent health of a link: shares of packets over a fixed span. */
export interface LinkWindow {
  /** Share detected missing (NAKed), recovered or not. */
  lossPct: number;
  /** Share sent again. */
  retransPct: number;
  /** Packets given up on because they could not arrive within the latency: the real damage. */
  droppedPkts: number;
  droppedPct: number;
  pkts: number;
}

export interface LinkFinding {
  code: "latency-low" | "bandwidth-tight" | "drops-continuous" | "loss-burst" | "rtt-unstable" | "healthy" | string;
  severity: "info" | "warn" | "bad";
  params?: Record<string, number>;
}

/** One 5-second bucket for charting, oldest first. */
export interface LinkHistoryPoint {
  lossPct: number;
  dropped: number;
  mbps: number;
  rttMs: number;
}

export interface LinkRejection {
  host: string;
  reason: "streamid" | "unencrypted" | "no-passphrase" | "bad-passphrase" | "busy" | string;
  count: number;
  /** Unix seconds. */
  last: number;
}

export interface LinkPeer {
  remote: string;
  /** Unix seconds. */
  since: number;
  mbps: number;
  rttMs: number;
  lossPct: number;
  win10?: LinkWindow;
  win60?: LinkWindow;
  /** Negotiated delivery delay, ms. */
  latencyMs?: number;
  /** Span of data waiting in the buffer, ms. */
  bufferMs?: number;
  /** Packets sent and not yet acknowledged. */
  flight?: number;
  capacityMbps?: number;
  rttJitterMs?: number;
  /** At most 60 buckets of 5 seconds (5 minutes), oldest first. */
  history?: LinkHistoryPoint[];
  findings?: LinkFinding[];
}

export type AgentRole = "admin" | "operator" | "support" | "tech" | "viewer" | "reseller";

/** An account of the agent, as the panel may see it (no secrets). */
/** A role the administrator made: "custom:<id>". */
export type CustomRoleId = `custom:${string}`;
export type AgentRoleId = AgentRole | CustomRoleId;
export type AreaAccess = "none" | "read" | "write";

/** A custom role: its name and what each area (a menu entry) allows. */
export interface CustomRole {
  id: CustomRoleId;
  name: string;
  areas: Record<string, AreaAccess>;
}

export interface AgentUser {
  name: string;
  role: AgentRoleId;
  /** For a custom role (only in /auth/me): its name and areas. */
  roleName?: string;
  areas?: Record<string, AreaAccess>;
  disabled: boolean;
  twoFactor: boolean;
  recoveryLeft: number;
  created?: number;
  lastLogin?: number;
}

export interface DvbDetected {
  adapter: number;
  frontend: number;
  name: string;
}

export interface DvbTune {
  system: "dvbs" | "dvbs2";
  freqMhz: number;
  pol: "H" | "V" | "L" | "R";
  symbolRateKsps: number;
  modulation?: string;
  fec?: string;
  rolloff?: string;
  pilot?: string;
  inversion?: string;
  streamId?: number;
  lnb: { type: "universal" | "single" | "custom"; lof1?: number; lof2?: number; slof?: number };
  diseqc: { port?: number; toneBurst?: string };
}

export interface DvbAdapter {
  id: string;
  name?: string;
  adapter: number;
  frontend?: number;
  tune: DvbTune;
}

export interface DvbView {
  adapter: DvbAdapter;
  /** idle: nobody reads it, so the card is free and reports no lock. */
  state: "idle" | "tuning" | "locked" | "failed";
  status: { lock: boolean; signal: number; quality: number };
  subscribers: number;
  bitrateKbps: number;
  error?: string;
}

export interface SoftcamServerPublic {
  id: string;
  name?: string;
  host: string;
  port: number;
  user: string;
  hasPassword: boolean;
  hasKey: boolean;
}

/** What the panel sends: an empty password or key keeps the saved one. */
export interface SoftcamServerInput {
  id: string;
  name?: string;
  host: string;
  port: number;
  user: string;
  password?: string;
  key?: string;
}

export interface SoftcamServerStatus {
  name: string;
  addr: string;
  state: "connecting" | "online" | "offline" | "denied";
  error?: string;
  cards?: Array<{ caid: number; providers?: number[] }>;
  requests: number;
  answers: number;
  notFound: number;
  timeouts: number;
  lastMs: number;
  since?: number;
}

export interface SoftcamState {
  servers: SoftcamServerPublic[];
  status: SoftcamServerStatus[];
}

/** Túneles (WireGuard between nodes). Private keys never come back from the agent. */
export type TunnelMode = "" | "server" | "client";
export type TunnelSiteKind = "nodo" | "mikrotik" | "linux";

export interface TunnelPeer {
  endpoint?: string;
  /** Unix seconds of the last handshake; absent when there has been none. */
  lastHandshake?: number;
  up: boolean;
  rxBytes: number;
  txBytes: number;
  rxMbps: number;
  txMbps: number;
}

export interface TunnelSite extends TunnelPeer {
  id: string;
  name: string;
  kind: TunnelSiteKind;
  tunnelIP: string;
  networks?: string[];
  registered: boolean;
  /** Networks the server refused at registration, and why. */
  notice?: string;
}

export interface TunnelClient extends TunnelPeer {
  allowed: string[];
  announce?: string[];
  autoNets: boolean;
  registered: boolean;
  notice?: string;
}

export interface TunnelView {
  mode: TunnelMode;
  available: boolean;
  problem?: string;
  interface: string;
  publicKey?: string;
  address?: string;
  listenPort?: number;
  endpoint?: string;
  endpointDetected?: string;
  endpointPrivate?: boolean;
  networks?: string[];
  networksAuto?: boolean;
  sites?: TunnelSite[];
  portForward?: string;
  server?: TunnelClient;
}

/** Every field is optional: the agent chooses what is left out. `networks` absent = this host's LAN subnets. */
export interface TunnelServerSettings {
  listenPort?: number;
  address?: string;
  endpoint?: string;
  networks?: string[];
}

export interface TunnelSiteInput {
  name: string;
  kind?: TunnelSiteKind;
  /** MikroTik and Linux only: a Nodo announces its own. */
  networks?: string[];
}

/** What a node says about its machine. Rates add up its physical interfaces, in bits per second. */
export interface NodeHostReport {
  cpu: number;
  memUsedKB: number;
  memTotalKB: number;
  rxBps: number;
  txBps: number;
  version?: string;
}

/** One moment of a node. An absent field was not known then (no report, or no tunnel counters). */
export interface NodeMetricsPoint {
  /** Unix seconds. */
  t: number;
  cpu?: number;
  /** Percent of memory in use. */
  mem?: number;
  rxBps?: number;
  txBps?: number;
  /** WireGuard traffic of the site seen from the site: tunRx is what the main node sent to it. */
  tunRxBps?: number;
  tunTxBps?: number;
}

export interface NodeMetrics {
  /** Empty for the main node itself. */
  id: string;
  name: string;
  kind: TunnelSiteKind;
  self?: boolean;
  /** The node sent its machine's figures recently. */
  reporting: boolean;
  last?: NodeHostReport;
  lastAt?: number;
  points: NodeMetricsPoint[];
}

/** Consumption history kept in memory by a tunnel server: itself and every site. */
export interface NodeMetricsView {
  intervalSec: number;
  windowSec: number;
  nodes: NodeMetrics[];
}

/** Shown once: it holds the remote's private key or join code. */
export interface TunnelRemoteConfig {
  kind: TunnelSiteKind;
  text: string;
  portForward: string;
  warning?: string;
}
