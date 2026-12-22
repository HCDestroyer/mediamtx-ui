// DVB adapters and softcam (card servers). Part of the nodo-agent API types (src/core/agent/types.ts).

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
