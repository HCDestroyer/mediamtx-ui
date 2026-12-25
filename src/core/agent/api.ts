import { encodePathName } from "../mediamtx/api";
import { getTransport, isMixedContentBlocked, type Transport } from "../http";
import type {
  AgentInfo, AgentRoleId, AreaAccess, CustomRole, DvbAdapter, DvbDetected, DvbView, SoftcamServerInput, SoftcamState, AgentUser, AuditEntry, BenchResult, AuditQuery, AstraConfigReport, AstraImportReport, NodeConfigDocument, NodeConfigReport, AgentService, AgentView, ProbeResult, SlatePreviewCard, SlateSettings, SlateState, BinariesState, HostView, MediaMtxBinaries, MtxConfigState, MtxValidation, PlayClient, PlayConfig, ProcessView,
  NodeMetricsView, TunnelRemoteConfig, TunnelServerSettings, TunnelSite, TunnelSiteInput, TunnelView,
} from "./types";

export class AgentError extends Error {
  readonly status: number;
  /** Text sent by the agent, when there is one. */
  readonly detail: string | null;
  /** The agent wants the person's password again before this change. */
  readonly confirm: boolean;
  constructor(status: number, message: string, detail: string | null, confirm = false) {
    super(message);
    this.name = "AgentError";
    this.status = status;
    this.detail = detail;
    this.confirm = confirm;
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
  /**
   * Asked for the six-digit code (or a recovery code) when the account has two-factor on. `retry` is true when the
   * previous code was wrong. Resolve with null to give up.
   */
  promptCode?: (retry: boolean) => Promise<string | null>;
  /**
   * Asked for the account's password when the agent wants it again for a change that hands over the whole server.
   * `retry` is true when the previous one was wrong. Resolve with null to give up.
   */
  promptPassword?: (retry: boolean) => Promise<string | null>;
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
  /** The agent's address, without a trailing slash: for open files such as the logos of the gallery. */
  readonly baseUrl: string;
  /** Public: tells whether the agent needs its first account. Throws when the address is not an agent. */
  authStatus(): Promise<AgentAuthStatus>;
  /** Creates the first account; needs the API token. Returns whether it worked, throws AgentError otherwise. */
  setup(username: string, password: string): Promise<void>;
  /** Logs in and returns nothing; throws AgentError(401) on wrong credentials, 429 when rate limited. */
  login(): Promise<void>;
  /** The session token (logging in if needed), for callers that talk to the agent's MediaMTX gateway. */
  sessionToken(): Promise<string>;
  /** Forgets the session so the next call logs in again (after a 401 elsewhere). */
  dropSession(): void;
  /** Ends this session on the agent and forgets it. */
  logout(): Promise<void>;
  /** Ends every session of the account. */
  logoutAll(): Promise<void>;
  /** The signed-in account; throws AgentError(404/401) when the client uses the API token. */
  me(): Promise<AgentUser>;
  /** Starts enrolling an authenticator app: the secret and the otpauth:// address for the QR code. */
  twoFactorSetup(): Promise<{ secret: string; uri: string }>;
  /** Confirms the first code; returns the recovery codes, shown once. */
  twoFactorEnable(code: string): Promise<string[]>;
  twoFactorDisable(password: string, code: string): Promise<void>;
  twoFactorRecovery(password: string, code: string): Promise<string[]>;
  softcam(): Promise<SoftcamState>;
  /** Replaces the card servers. An empty password or key keeps the saved one. */
  softcamSave(servers: SoftcamServerInput[]): Promise<SoftcamState>;
  /** Any call of the agent's API, for modules with their own client (core/agent/iptv.ts). */
  request<T>(method: "GET" | "POST" | "PUT" | "DELETE", path: string, body?: unknown, timeoutMs?: number): Promise<T>;
  /**
   * A call that sends raw bytes or reads them (uploads, receipts), with the same sign-in as `request`. It goes
   * straight through fetch, never the JSON transport; a failed answer throws AgentError like `request`.
   */
  binary(method: "GET" | "POST" | "PUT", path: string, body?: Blob, timeoutMs?: number): Promise<Response>;
  dvbDevices(): Promise<DvbDetected[]>;
  dvbList(): Promise<DvbView[]>;
  dvbSave(adapter: DvbAdapter, isNew: boolean): Promise<DvbView>;
  dvbDelete(id: string): Promise<void>;
  users(): Promise<AgentUser[]>;
  /** confirmPassword: the acting administrator's own password, needed to create another administrator. */
  addUser(name: string, password: string, role: AgentRoleId, confirmPassword?: string): Promise<AgentUser>;
  /** A role change needs confirmPassword, the acting administrator's own password. */
  updateUser(name: string, change: { role?: AgentRoleId; disabled?: boolean; confirmPassword?: string }): Promise<AgentUser>;
  /** The custom roles and the areas a role can open (admin only). */
  roles(): Promise<{ areas: string[]; roles: CustomRole[] }>;
  /** Creates (no id) or changes a custom role. */
  putRole(role: { id?: string; name: string; areas: Record<string, AreaAccess> }): Promise<CustomRole>;
  removeRole(id: string): Promise<void>;
  removeUser(name: string): Promise<void>;
  resetUserPassword(name: string, password: string): Promise<void>;
  resetUserTwoFactor(name: string): Promise<void>;
  /** Converts an Astra JSON export; with `dryRun` nothing is created. Streams stay disabled unless `enable`. */
  importAstra(document: unknown, options: { dryRun: boolean; enable: boolean; passthrough?: boolean }): Promise<AstraImportReport>;
  /** The whole configuration of the node as one document; admin only. With `secrets` it carries the passwords. */
  /** Waiting screen: the agent-wide default, the uploaded pictures and whether FFmpeg can build it. */
  slate(): Promise<SlateState>;
  /** Saves the default (administrators). */
  slateSave(settings: SlateSettings): Promise<SlateState>;
  /** Uploads a PNG or JPEG (base64, at most 2 MB, 1920x1080) and returns its id. */
  slateUpload(base64: string): Promise<string>;
  /** A stored picture as a data: URL for a thumbnail. */
  slateImage(id: string): Promise<string>;
  /** The card the agent would draw, small, as a data URL. */
  slatePreview(card: SlatePreviewCard): Promise<string>;
  /** Reads an input once (a few seconds at most) and returns its program, to copy its structure. */
  probe(url: string): Promise<ProbeResult>;
  slateDeleteImage(id: string): Promise<void>;
  /** Túneles (administrators): status with live counters per peer. */
  tunnels(): Promise<TunnelView>;
  /** Turns this node into the server, or changes its settings; an empty object lets the agent choose everything. */
  tunnelServer(settings: TunnelServerSettings): Promise<TunnelView>;
  /** Adds a site and returns its configuration, shown once. */
  tunnelAddSite(input: TunnelSiteInput): Promise<{ site: TunnelSite; config: TunnelRemoteConfig }>;
  /** New keys (and join code) for a site; the old ones stop working. */
  tunnelRegenerate(id: string): Promise<TunnelRemoteConfig>;
  tunnelRemoveSite(id: string): Promise<TunnelView>;
  /** Joins a server with its code; `networks` absent = announce this host's LAN subnets. */
  tunnelJoin(code: string, networks?: string[]): Promise<TunnelView>;
  /** The networks this client offers the server; null goes back to the detected ones. */
  tunnelAnnounce(networks: string[] | null): Promise<TunnelView>;
  /** This host's LAN subnets, to prefill the forms. */
  tunnelLocalNetworks(): Promise<string[]>;
  /** Removes the interface and forgets the tunnel. */
  tunnelDisable(): Promise<TunnelView>;
  /** CPU, memory and network history of a tunnel server and its sites. Older agents answer 404. */
  tunnelMetrics(): Promise<NodeMetricsView>;
  exportConfig(secrets: boolean): Promise<NodeConfigDocument>;
  /** Applies (or with `dryRun` only checks) a configuration file; `replace` makes the node equal to it. Admin only. */
  importConfig(document: unknown, options: { replace: boolean; dryRun: boolean }): Promise<NodeConfigReport>;
  /** Receivers (dvb_tune) and card servers (softcam) of an Astra export; admin only. */
  importAstraConfig(document: unknown, dryRun: boolean): Promise<AstraConfigReport>;
  changePassword(current: string, next: string): Promise<void>;
  info(): Promise<AgentInfo>;
  /** Names the node (admins); an empty name clears it. */
  setNodeName(name: string): Promise<{ name: string }>;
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
  /** Applies the agent's own fix for a recommendation; it is applied again at every start of the agent. */
  tune(id: string): Promise<{ id: string; changed: number }>;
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
  /** Lets the backup policy move the service again after a manual choice of input. */
  releaseInput(id: string): Promise<AgentView>;
  /** Starts a browser-playable HLS preview of a running service; the agent encodes it only while it is watched. */
  previewStart(id: string): Promise<AgentPreview>;
  previewStop(id: string): Promise<void>;
}

/** Where to play a preview: an HLS playlist that needs the credentials in `headers`. */
export interface AgentPreview {
  url: string;
  headers: Record<string, string>;
}

const enc = encodeURIComponent;

/** Sessions kept in memory only, so recreating a client does not log in again. */
const sessionCache = new Map<string, string>();
const cacheKey = (base: string, creds?: { username: string; password: string }) => `${base}\n${creds?.username ?? ""}\n${creds?.password ?? ""}`;
/**
 * Credentials the agent turned down, in memory only. After a password change, a tab or saved server that still
 * holds the old password would otherwise log in again on every refresh: each try costs a rate-limit attempt on
 * the agent and ends in "too many attempts" for everyone behind the same address. Such a client now fails at
 * once until the credentials change, the user signs in by hand, or the page reloads.
 */
const rejected = new Set<string>();

/**
 * A session also survives a reload of the tab (sessionStorage), so two-factor is not asked again for every page
 * refresh. The key is a hash of the address and the credentials, never the password itself.
 */
function tabKey(key: string): string {
  let h = 5381;
  for (let i = 0; i < key.length; i++) h = ((h << 5) + h + key.charCodeAt(i)) | 0;
  return `nodo:agent-session:${(h >>> 0).toString(36)}`;
}
const tab = {
  get(key: string): string {
    try { return sessionStorage.getItem(tabKey(key)) ?? ""; } catch { return ""; }
  },
  set(key: string, value: string): void {
    try { sessionStorage.setItem(tabKey(key), value); } catch { /* private window */ }
  },
  clear(key: string): void {
    try { sessionStorage.removeItem(tabKey(key)); } catch { /* ignore */ }
  },
};

/** The agent sends `null` for a list with nothing in it (a service with no outputs); the panel always works with arrays. */
function withLists(v: AgentView): AgentView {
  const svc = v?.service;
  if (!svc) return v;
  return { ...v, service: { ...svc, inputs: svc.inputs ?? [], outputs: svc.outputs ?? [], profile: { ...svc.profile, streams: svc.profile?.streams ?? [] } } };
}

export function createAgentClient(options: AgentClientOptions): AgentClient {
  const base = options.baseUrl.replace(/\/+$/, "");

  const key = cacheKey(base, options.credentials);
  let session = sessionCache.get(key) ?? (options.credentials ? tab.get(key) : "");
  let starting: Promise<void> | null = null;
  const remember = (token: string) => {
    session = token;
    sessionCache.set(key, token);
    tab.set(key, token);
  };
  const forget = () => {
    session = "";
    sessionCache.delete(key);
    tab.clear(key);
  };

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
      const confirm = Boolean(data && typeof data === "object" && "confirm" in data && data.confirm === true);
      throw new AgentError(response.status, `HTTP ${response.status} on ${method} ${path}`, detail, confirm);
    }
    return response.data as T;
  }

  /** Logs in; concurrent callers share one attempt, so a page that polls does not ask for the code twice. */
  function startSession(): Promise<void> {
    starting ??= login().finally(() => {
      starting = null;
    });
    return starting;
  }

  async function login(): Promise<void> {
    const creds = options.credentials;
    if (!creds) throw new AgentError(401, "no credentials", null);
    if (rejected.has(key)) throw new AgentError(401, "credentials rejected", "Wrong username or password.");
    let first: { token?: string; needs2fa?: boolean; challenge?: string };
    try {
      first = await send("POST", "/api/v1/auth/login", creds, "");
    } catch (error) {
      if (error instanceof AgentError && error.status === 401) rejected.add(key);
      throw error;
    }
    rejected.delete(key);
    if (!first.needs2fa) {
      remember(first.token ?? "");
      return;
    }
    if (!options.promptCode) throw new AgentError(401, "two-factor required", "A verification code is required.");
    for (let attempt = 0; attempt < 5; attempt++) {
      const code = await options.promptCode(attempt > 0);
      if (code === null) throw new AgentError(401, "two-factor cancelled", "A verification code is required.");
      try {
        const reply = await send<{ token: string }>("POST", "/api/v1/auth/login/2fa", { challenge: first.challenge, code }, "");
        remember(reply.token);
        return;
      } catch (error) {
        // A wrong code can be retried; an expired attempt or a rate limit cannot.
        if (!(error instanceof AgentError) || error.status !== 401 || /expired/i.test(error.detail ?? "")) throw error;
      }
    }
    throw new AgentError(401, "too many wrong codes", null);
  }

  /** Asks for the password and confirms the session with it; false when the person gives up. */
  async function confirmSession(): Promise<boolean> {
    if (!options.promptPassword) return false;
    for (let retry = false; ; retry = true) {
      const password = await options.promptPassword(retry);
      if (password === null) return false;
      try {
        await send("POST", "/api/v1/auth/confirm", { password }, session);
        return true;
      } catch (error) {
        if (!(error instanceof AgentError) || error.status !== 422) throw error; // 422: wrong password, again
      }
    }
  }

  /** Authenticated call; when the agent wants the password again, it is asked for and the call repeated once. */
  async function call<T>(
    method: "GET" | "POST" | "PUT" | "PATCH" | "DELETE",
    path: string,
    body?: unknown,
    timeoutMs?: number,
  ): Promise<T> {
    try {
      return await signedCall<T>(method, path, body, timeoutMs);
    } catch (error) {
      if (!(error instanceof AgentError && error.confirm) || !(await confirmSession())) throw error;
      return signedCall<T>(method, path, body, timeoutMs);
    }
  }

  /** Session first, the API token as the alternative; one re-login on 401. */
  async function signedCall<T>(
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

  async function fetchBinary(method: "GET" | "POST" | "PUT", path: string, body: Blob | undefined, bearer: string, timeoutMs: number): Promise<Response> {
    const controller = new AbortController();
    const timer = setTimeout(() => controller.abort(), timeoutMs);
    const headers: Record<string, string> = bearer ? { Authorization: `Bearer ${bearer}` } : {};
    if (body?.type) headers["Content-Type"] = body.type;
    try {
      return await fetch(`${base}${path}`, { method, headers, body, signal: controller.signal, cache: "no-store" });
    } catch {
      throw new AgentError(UNREACHABLE, "agent unreachable", null);
    } finally {
      clearTimeout(timer);
    }
  }

  async function binary(method: "GET" | "POST" | "PUT", path: string, body?: Blob, timeoutMs = 60000): Promise<Response> {
    if (isMixedContentBlocked(base, options.pageProtocol)) throw new AgentError(MIXED_CONTENT, "mixed content", null);
    const useSession = Boolean(options.credentials) && !options.token;
    if (useSession && !session) await startSession();
    let response = await fetchBinary(method, path, body, useSession ? session : (options.token ?? ""), timeoutMs);
    if (useSession && response.status === 401) {
      await startSession(); // the session expired or the password changed elsewhere
      response = await fetchBinary(method, path, body, session, timeoutMs);
    }
    if (!response.ok) {
      const data: unknown = await response.json().catch(() => null);
      const detail = data && typeof data === "object" && "error" in data && typeof data.error === "string" ? data.error : null;
      throw new AgentError(response.status, `HTTP ${response.status} on ${method} ${path}`, detail);
    }
    return response;
  }

  return {
    baseUrl: base,
    binary,
    authStatus: () => send<AgentAuthStatus>("GET", "/api/v1/auth/status", undefined, ""),
    setup: async (username, password) => {
      const reply = await send<{ token: string }>("POST", "/api/v1/auth/setup", { username, password }, options.token ?? "");
      session = reply.token;
      rejected.delete(cacheKey(base, { username, password }));
      sessionCache.set(cacheKey(base, { username, password }), session);
    },
    login: () => {
      rejected.delete(key); // signing in by hand always asks the agent again
      return startSession();
    },
    sessionToken: async () => {
      if (!session) await startSession();
      return session;
    },
    dropSession: forget,
    logout: async () => {
      const token = session;
      forget();
      if (token) await send<void>("POST", "/api/v1/auth/logout", undefined, token).catch(() => undefined);
    },
    logoutAll: async () => {
      await call<void>("POST", "/api/v1/auth/logout-all");
      forget();
    },
    me: () => call<AgentUser>("GET", "/api/v1/auth/me"),
    twoFactorSetup: () => call<{ secret: string; uri: string }>("POST", "/api/v1/auth/2fa/setup"),
    twoFactorEnable: async (code) => {
      const reply = await call<{ recoveryCodes: string[]; token: string }>("POST", "/api/v1/auth/2fa/enable", { code });
      remember(reply.token); // turning it on ended the other sessions; this one continues
      return reply.recoveryCodes;
    },
    twoFactorDisable: async (password, code) => {
      const reply = await call<{ token: string }>("POST", "/api/v1/auth/2fa/disable", { password, code });
      remember(reply.token);
    },
    twoFactorRecovery: async (password, code) => (await call<{ recoveryCodes: string[] }>("POST", "/api/v1/auth/2fa/recovery", { password, code })).recoveryCodes,
    softcam: () => call<SoftcamState>("GET", "/api/v1/softcam"),
    softcamSave: (servers) => call<SoftcamState>("PUT", "/api/v1/softcam", { servers }),
    request: (method, path, body, timeoutMs) => call(method, path, body, timeoutMs),
    dvbDevices: () => call<DvbDetected[]>("GET", "/api/v1/dvb/devices"),
    dvbList: () => call<DvbView[]>("GET", "/api/v1/dvb/adapters"),
    dvbSave: (a, isNew) => (isNew ? call<DvbView>("POST", "/api/v1/dvb/adapters", a) : call<DvbView>("PUT", `/api/v1/dvb/adapters/${enc(a.id)}`, a)),
    dvbDelete: async (id) => void (await call("DELETE", `/api/v1/dvb/adapters/${enc(id)}`)),
    users: async () => (await call<{ users: AgentUser[] }>("GET", "/api/v1/auth/users")).users,
    addUser: (name, password, role, confirmPassword) => call<AgentUser>("POST", "/api/v1/auth/users", { name, password, role, confirmPassword }),
    updateUser: (name, change) => call<AgentUser>("PUT", `/api/v1/auth/users/${enc(name)}`, change),
    removeUser: async (name) => void (await call("DELETE", `/api/v1/auth/users/${enc(name)}`)),
    resetUserPassword: async (name, password) => void (await call("POST", `/api/v1/auth/users/${enc(name)}/password`, { password })),
    resetUserTwoFactor: async (name) => void (await call("POST", `/api/v1/auth/users/${enc(name)}/2fa/reset`)),
    roles: async () => {
      const r = await call<{ areas: string[]; roles: CustomRole[] | null }>("GET", "/api/v1/auth/roles");
      return { areas: r.areas, roles: r.roles ?? [] };
    },
    putRole: (role) => role.id
      ? call<CustomRole>("PUT", `/api/v1/auth/roles/${enc(role.id)}`, { name: role.name, areas: role.areas })
      : call<CustomRole>("POST", "/api/v1/auth/roles", { name: role.name, areas: role.areas }),
    removeRole: async (id) => void (await call("DELETE", `/api/v1/auth/roles/${enc(id)}`)),
    changePassword: async (current, next) => {
      if (!session) await startSession();
      const reply = await send<{ token: string }>("POST", "/api/v1/auth/password", { current, new: next }, session);
      remember(reply.token);
    },
    info: () => call<AgentInfo>("GET", "/api/v1/info"),
    setNodeName: (name) => call<{ name: string }>("PUT", "/api/v1/node", { name }),
    mtxState: () => call<MtxConfigState>("GET", "/api/v1/mediamtx/config"),
    mtxValidate: (overlay) => call<MtxValidation>("POST", "/api/v1/mediamtx/validate", { overlay }),
    mtxApply: (overlay) => call<MtxConfigState>("PUT", "/api/v1/mediamtx/config", { overlay }),
    mtxUndo: () => call<MtxConfigState>("POST", "/api/v1/mediamtx/undo"),
    playConfig: () => call<PlayConfig>("GET", "/api/v1/play/config"),
    setPlayConfig: (config) => call<PlayConfig>("PUT", "/api/v1/play/config", config),
    playClients: () => call<PlayClient[]>("GET", "/api/v1/play/clients"),
    host: () => call<HostView>("GET", "/api/v1/host"),
    tune: (id) => call<{ id: string; changed: number }>("POST", `/api/v1/host/tune/${encodeURIComponent(id)}`),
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
    slate: () => call<SlateState>("GET", "/api/v1/slate"),
    slateSave: (settings) => call<SlateState>("PUT", "/api/v1/slate", settings),
    slateUpload: async (base64) => (await call<{ id: string }>("POST", "/api/v1/slate/images", { data: base64 }, 180000)).id, // a video is megabytes and is checked by FFmpeg
    slateImage: async (id) => {
      const r = await call<{ contentType: string; data: string }>("GET", `/api/v1/slate/images/${enc(id)}`);
      return `data:${r.contentType};base64,${r.data}`;
    },
    probe: (url) => call<ProbeResult>("POST", "/api/v1/probe", { url }, 15000),
    slatePreview: async (card) => {
      const r = await call<{ contentType: string; data: string }>("POST", "/api/v1/slate/preview", card);
      return `data:${r.contentType};base64,${r.data}`;
    },
    slateDeleteImage: async (id) => void (await call("DELETE", `/api/v1/slate/images/${enc(id)}`)),
    tunnels: () => call<TunnelView>("GET", "/api/v1/tunnels"),
    tunnelServer: (settings) => call<TunnelView>("POST", "/api/v1/tunnels/server", settings),
    tunnelAddSite: (input) => call<{ site: TunnelSite; config: TunnelRemoteConfig }>("POST", "/api/v1/tunnels/sites", input),
    tunnelRegenerate: async (id) => (await call<{ config: TunnelRemoteConfig }>("POST", `/api/v1/tunnels/sites/${enc(id)}/regenerate`)).config,
    tunnelRemoveSite: (id) => call<TunnelView>("DELETE", `/api/v1/tunnels/sites/${enc(id)}`),
    tunnelJoin: (code, networks) => call<TunnelView>("POST", "/api/v1/tunnels/join", networks ? { code, networks } : { code }, 20000),
    tunnelAnnounce: (networks) => call<TunnelView>("PUT", "/api/v1/tunnels/client/networks", { networks }),
    tunnelLocalNetworks: async () => (await call<{ networks: string[] }>("GET", "/api/v1/tunnels/local-networks")).networks,
    tunnelDisable: () => call<TunnelView>("DELETE", "/api/v1/tunnels"),
    tunnelMetrics: () => call<NodeMetricsView>("GET", "/api/v1/tunnels/metrics"),
    exportConfig: (secrets) => call<NodeConfigDocument>("GET", `/api/v1/config/export?secrets=${secrets ? 1 : 0}`, undefined, 60000),
    importConfig: (document, { replace, dryRun }) =>
      call<NodeConfigReport>("POST", `/api/v1/config/import?mode=${replace ? "replace" : "merge"}&dryRun=${dryRun ? 1 : 0}${replace && !dryRun ? "&confirm=1" : ""}`, document, 120000),
    importAstraConfig: (document, dryRun) =>
      call<AstraConfigReport>("POST", `/api/v1/import/astra-config?dryRun=${dryRun ? 1 : 0}`, document, 60000),
    importAstra: (document, { dryRun, enable, passthrough }) =>
      call<AstraImportReport>("POST", `/api/v1/services/import/astra?dryRun=${dryRun ? 1 : 0}&enable=${enable ? 1 : 0}${passthrough ? "&passthrough=1" : ""}`, document, 60000),
    list: async () => (await call<AgentView[]>("GET", "/api/v1/services")).map(withLists),
    create: async (service) => withLists(await call<AgentView>("POST", "/api/v1/services", service)),
    update: async (service) => withLists(await call<AgentView>("PUT", `/api/v1/services/${enc(service.id)}`, service)),
    remove: async (id) => void (await call("DELETE", `/api/v1/services/${enc(id)}`)),
    setEnabled: async (id, enabled) => withLists(await call<AgentView>("POST", `/api/v1/services/${enc(id)}/${enabled ? "enable" : "disable"}`)),
    switchInput: async (id, input) => withLists(await call<AgentView>("POST", `/api/v1/services/${enc(id)}/switch`, { input })),
    releaseInput: async (id) => withLists(await call<AgentView>("POST", `/api/v1/services/${enc(id)}/release`)),
    previewStart: async (id) => {
      // The agent waits for the first segment (up to 15 s) before answering.
      const reply = await call<{ playlist: string }>("POST", `/api/v1/services/${enc(id)}/preview`, undefined, 30000);
      const useSession = Boolean(options.credentials) && !options.token;
      if (useSession && !session) await startSession();
      return { url: base + reply.playlist, headers: { Authorization: `Bearer ${useSession ? session : (options.token ?? "")}` } };
    },
    previewStop: async (id) => void (await call("DELETE", `/api/v1/services/${enc(id)}/preview`)),
  };
}
