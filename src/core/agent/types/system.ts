import type { AgentService } from "./services";

// Node system: MediaMTX config and process, binaries, host, HTTP play, Astra and node config import, audit, self-test. Part of the nodo-agent API types (src/core/agent/types.ts).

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
