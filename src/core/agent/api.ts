import { encodePathName } from "../mediamtx/api";
import { getTransport, isMixedContentBlocked, type Transport } from "../http";
import type {
  AgentInfo, AuditEntry, BenchResult, AuditQuery, AstraImportReport, AgentService, AgentView, BinariesState, HostView, MediaMtxBinaries, MtxConfigState, MtxValidation, PlayClient, PlayConfig, ProcessView,
} from "./types";

export class AgentError extends Error {
  readonly status: number;
  /** Text sent by the agent, when there is one. */
  readonly detail: string | null;
  constructor(status: number, message: string, detail: string | null) {
    super(message);
    this.name = "AgentError";
    this.status = status;
    this.detail = detail;
  }
}

/** Status 0 marks a request that never reached the agent. */
export const UNREACHABLE = 0;
export const MIXED_CONTENT = -1;

export interface AgentClientOptions {
  baseUrl: string;
  /** Long-lived API token (integrations); optional when `credentials` are given. */
  token?: string;
  /** Username and password of the agent: the client logs in when needed and renews the session on 401. */
  credentials?: { username: string; password: string };
  transport?: Transport;
  timeoutMs?: number;
  /** For tests; defaults to the protocol of the page. */
  pageProtocol?: string;
}

export interface AgentAuthStatus {
  agent: true;
  version: string;
  /** False on an agent that only knows the API token. */
  accounts: boolean;
  /** True until the first account is created. */
  setup: boolean;
}

export interface AgentClient {
  /** Public: tells whether the agent needs its first account. Throws when the address is not an agent. */
  authStatus(): Promise<AgentAuthStatus>;
  /** Creates the first account; needs the API token. Returns whether it worked, throws AgentError otherwise. */
  setup(username: string, password: string): Promise<void>;
  /** Logs in and returns nothing; throws AgentError(401) on wrong credentials, 429 when rate limited. */
  login(): Promise<void>;
  /** Converts an Astra JSON export; with `dryRun` nothing is created. Streams stay disabled unless `enable`. */
  importAstra(document: unknown, options: { dryRun: boolean; enable: boolean }): Promise<AstraImportReport>;
  changePassword(current: string, next: string): Promise<void>;
  info(): Promise<AgentInfo>;
  mtxState(): Promise<MtxConfigState>;
  /** Checks a candidate without saving it. */
  mtxValidate(overlay: string): Promise<MtxValidation>;
  /** Validates and applies; rejects with AgentError(422) and the reason when it is invalid. */
  mtxApply(overlay: string): Promise<MtxConfigState>;
  mtxUndo(): Promise<MtxConfigState>;
  /** HTTP play: who may watch, with which user, from which addresses. */
  playConfig(): Promise<PlayConfig>;
  /** Validates and applies; rejects with AgentError(422) and the reason. The agent fills in new users' tokens. */
  setPlayConfig(config: PlayConfig): Promise<PlayConfig>;
  playClients(): Promise<PlayClient[]>;
  host(): Promise<HostView>;
  /** Stresses the machine for a few seconds; the answer arrives when it is done. */
  benchmark(seconds?: number): Promise<BenchResult>;
  audit(query?: AuditQuery): Promise<AuditEntry[]>;
  binaries(): Promise<BinariesState>;
  /** Asks the release server for the newest MediaMTX version. */
  latestMediaMtx(): Promise<string>;
  /** Downloads, verifies and installs a version ("latest" or a tag); can take a minute. */
  installMediaMtx(version: string): Promise<MediaMtxBinaries>;
  useMediaMtx(version: string): Promise<MediaMtxBinaries>;
  removeMediaMtx(version: string): Promise<MediaMtxBinaries>;
  mediaMtxProcess(lines?: number): Promise<ProcessView>;
  controlMediaMtx(action: "start" | "stop" | "restart"): Promise<ProcessView>;
  /** Keep a path of the MediaMTX configuration in the additional file (add, change, remove). */
  mtxPathSet(name: string, conf: Record<string, unknown>): Promise<void>;
  mtxPathPatch(name: string, conf: Record<string, unknown>): Promise<void>;
  mtxPathRemove(name: string): Promise<void>;
  list(): Promise<AgentView[]>;
  create(service: Omit<AgentService, "id"> & { id?: string }): Promise<AgentView>;
  update(service: AgentService): Promise<AgentView>;
  remove(id: string): Promise<void>;
  setEnabled(id: string, enabled: boolean): Promise<AgentView>;
  switchInput(id: string, input: number): Promise<AgentView>;
}

const enc = encodeURIComponent;

/** Sessions kept in memory only, so recreating a client does not log in again. */
const sessionCache = new Map<string, string>();
const cacheKey = (base: string, creds?: { username: string; password: string }) => `${base}\n${creds?.username ?? ""}\n${creds?.password ?? ""}`;

export function createAgentClient(options: AgentClientOptions): AgentClient {
  const base = options.baseUrl.replace(/\/+$/, "");

  let session = sessionCache.get(cacheKey(base, options.credentials)) ?? "";

  async function send<T>(
    method: "GET" | "POST" | "PUT" | "PATCH" | "DELETE",
    path: string,
    body: unknown,
    bearer: string,
    timeoutMs?: number,
  ): Promise<T> {
    if (isMixedContentBlocked(base, options.pageProtocol)) {
      throw new AgentError(MIXED_CONTENT, "mixed content", null);
    }
    let response;
    try {
      response = await (options.transport ?? getTransport())({
        url: `${base}${path}`,
        method,
        headers: bearer ? { Authorization: `Bearer ${bearer}` } : {},
        body,
        timeoutMs: timeoutMs ?? options.timeoutMs ?? 6000,
      });
    } catch {
      throw new AgentError(UNREACHABLE, "agent unreachable", null);
    }
    if (!response.ok) {
      const data = response.data;
      const detail =
        data && typeof data === "object" && "error" in data && typeof data.error === "string" ? data.error : null;
      throw new AgentError(response.status, `HTTP ${response.status} on ${method} ${path}`, detail);
    }
    return response.data as T;
  }

  async function startSession(): Promise<void> {
    const creds = options.credentials;
    if (!creds) throw new AgentError(401, "no credentials", null);
    const reply = await send<{ token: string }>("POST", "/api/v1/auth/login", creds, "");
    session = reply.token;
    sessionCache.set(cacheKey(base, creds), session);
  }

  /** Authenticated call: session first, the API token as the alternative; one re-login on 401. */
  async function call<T>(
    method: "GET" | "POST" | "PUT" | "PATCH" | "DELETE",
    path: string,
    body?: unknown,
    timeoutMs?: number,
  ): Promise<T> {
    const useSession = Boolean(options.credentials) && !options.token;
    if (useSession && !session) await startSession();
    try {
      return await send<T>(method, path, body, useSession ? session : (options.token ?? ""), timeoutMs);
    } catch (error) {
      if (!(useSession && error instanceof AgentError && error.status === 401)) throw error;
      await startSession(); // the session expired or the password changed elsewhere
      return send<T>(method, path, body, session, timeoutMs);
    }
  }

  return {
    authStatus: () => send<AgentAuthStatus>("GET", "/api/v1/auth/status", undefined, ""),
    setup: async (username, password) => {
      const reply = await send<{ token: string }>("POST", "/api/v1/auth/setup", { username, password }, options.token ?? "");
      session = reply.token;
      sessionCache.set(cacheKey(base, { username, password }), session);
    },
    login: startSession,
    changePassword: async (current, next) => {
      if (!session) await startSession();
      const reply = await send<{ token: string }>("POST", "/api/v1/auth/password", { current, new: next }, session);
      session = reply.token;
      if (options.credentials) sessionCache.set(cacheKey(base, options.credentials), session);
    },
    info: () => call<AgentInfo>("GET", "/api/v1/info"),
    mtxState: () => call<MtxConfigState>("GET", "/api/v1/mediamtx/config"),
    mtxValidate: (overlay) => call<MtxValidation>("POST", "/api/v1/mediamtx/validate", { overlay }),
    mtxApply: (overlay) => call<MtxConfigState>("PUT", "/api/v1/mediamtx/config", { overlay }),
    mtxUndo: () => call<MtxConfigState>("POST", "/api/v1/mediamtx/undo"),
    playConfig: () => call<PlayConfig>("GET", "/api/v1/play/config"),
    setPlayConfig: (config) => call<PlayConfig>("PUT", "/api/v1/play/config", config),
    playClients: () => call<PlayClient[]>("GET", "/api/v1/play/clients"),
    host: () => call<HostView>("GET", "/api/v1/host"),
    benchmark: (seconds = 9) => call<BenchResult>("POST", `/api/v1/host/benchmark?seconds=${seconds}`, undefined, (seconds + 15) * 1000),
    audit: async (query = {}) => {
      const qs = new URLSearchParams();
      for (const [k, v] of Object.entries(query)) if (v !== undefined && v !== "") qs.set(k, String(v));
      const text = qs.toString();
      return (await call<{ entries: AuditEntry[] }>("GET", `/api/v1/audit${text ? `?${text}` : ""}`)).entries;
    },
    binaries: () => call<BinariesState>("GET", "/api/v1/binaries"),
    latestMediaMtx: async () => (await call<{ version: string }>("GET", "/api/v1/binaries/mediamtx/latest")).version,
    // Installing downloads tens of MB and verifies them: give it far more than the usual timeout.
    installMediaMtx: (version) => call<MediaMtxBinaries>("POST", "/api/v1/binaries/mediamtx/install", { version }, 12 * 60_000),
    useMediaMtx: (version) => call<MediaMtxBinaries>("POST", "/api/v1/binaries/mediamtx/use", { version }),
    removeMediaMtx: (version) => call<MediaMtxBinaries>("DELETE", `/api/v1/binaries/mediamtx/${enc(version)}`),
    mediaMtxProcess: (lines = 200) => call<ProcessView>("GET", `/api/v1/mediamtx/process?lines=${lines}`),
    controlMediaMtx: (action) => call<ProcessView>("POST", `/api/v1/mediamtx/process/${action}`),
    mtxPathSet: async (name, conf) => void (await call("PUT", `/api/v1/mediamtx/paths/${encodePathName(name)}`, { conf })),
    mtxPathPatch: async (name, conf) => void (await call("PATCH", `/api/v1/mediamtx/paths/${encodePathName(name)}`, { conf })),
    mtxPathRemove: async (name) => void (await call("DELETE", `/api/v1/mediamtx/paths/${encodePathName(name)}`)),
    importAstra: (document, { dryRun, enable }) =>
      call<AstraImportReport>("POST", `/api/v1/services/import/astra?dryRun=${dryRun ? 1 : 0}&enable=${enable ? 1 : 0}`, document, 60000),
    list: () => call<AgentView[]>("GET", "/api/v1/services"),
    create: (service) => call<AgentView>("POST", "/api/v1/services", service),
    update: (service) => call<AgentView>("PUT", `/api/v1/services/${enc(service.id)}`, service),
    remove: async (id) => void (await call("DELETE", `/api/v1/services/${enc(id)}`)),
    setEnabled: (id, enabled) => call<AgentView>("POST", `/api/v1/services/${enc(id)}/${enabled ? "enable" : "disable"}`),
    switchInput: (id, input) => call<AgentView>("POST", `/api/v1/services/${enc(id)}/switch`, { input }),
  };
}
