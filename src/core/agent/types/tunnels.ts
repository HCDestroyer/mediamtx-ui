// Tunnels between nodes and their consumption metrics. Part of the nodo-agent API types (src/core/agent/types.ts).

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
