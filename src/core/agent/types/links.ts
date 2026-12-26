// Network links of SRT/HLS inputs and outputs. Part of the nodo-agent API types (src/core/agent/types.ts).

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

/** One of the network links a bonded stream comes in by. */
export interface BondLink {
  remote: string;
  /** Unix seconds. */
  since: number;
  mbps: number;
  /** Its part of what came in the last seconds, in %. */
  share: number;
  bytes: number;
  /** False for a link that is there and brings nothing. */
  active: boolean;
  /** Mbps every five seconds, oldest first. */
  history?: number[];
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
  /** The links of a bonded input (srtla://), the busiest first. */
  links?: BondLink[];
}
