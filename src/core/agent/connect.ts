import { getInfo, createApiClient } from "../mediamtx/api";
import { isMixedContentBlocked, normalizeApiUrl, type Transport } from "../http";
import { SERVER_COLORS, type ServerDraft } from "../types";
import { AgentError, createAgentClient, MIXED_CONTENT } from "./api";

/** Path the agent forwards to MediaMTX's Control API. */
export const GATEWAY_PATH = "/mediamtx";

export interface ConnectInput {
  name: string;
  url: string;
  username: string;
  password: string;
}

/** Host part of a URL for naming a server; "" when it is not a URL. */
export function hostLabel(url: string): string {
  try {
    return new URL(normalizeApiUrl(url)).hostname;
  } catch {
    return "";
  }
}

const LOOPBACK = /^(localhost|127(\.\d{1,3}){3}|\[?::1\]?)$/i;

/** True for 127.0.0.1, localhost and ::1: addresses that always mean "this very device". */
export function isLoopbackHost(host: string): boolean {
  return LOOPBACK.test(host.trim());
}

/**
 * The address typed points to the device the panel runs on, but the panel is not running on the server: the browser
 * (or the phone) would look for the agent on itself and never find it. Never true when the panel itself was opened
 * from a loopback address, because then the browser really is on the server (or behind an SSH tunnel to it).
 */
export function loopbackMismatch(url: string, pageHostname: string, native: boolean): boolean {
  const host = hostLabel(url);
  if (!host || !isLoopbackHost(host)) return false;
  return native || !isLoopbackHost(pageHostname);
}

/**
 * The server record for an agent: MediaMTX is reached through the agent's gateway, so the panel needs one address
 * and one login. The MediaMTX credentials fields carry the agent's (the gateway accepts them as HTTP Basic).
 */
export function buildAgentServer(input: ConnectInput): ServerDraft {
  const url = normalizeApiUrl(input.url);
  const username = input.username.trim();
  return {
    name: input.name.trim() || hostLabel(url) || url,
    color: SERVER_COLORS[0],
    endpoints: [{ type: "lan", apiUrl: `${url}${GATEWAY_PATH}` }],
    username,
    password: input.password,
    agent: { url, token: "", username, password: input.password },
    viaAgent: true,
  };
}

export type ConnectFailure = "unauthorized" | "unreachable" | "limited" | "mixed" | "not-an-agent";

export type ConnectResult =
  /** mediamtx "none": an edition that runs without it (the «Servicio» one). */
  | { ok: true; agentVersion: string; mediamtx: { state: "up"; version: string } | { state: "down" } | { state: "none" } }
  | { ok: false; reason: ConnectFailure };

/** Looks at an address: is it a Nodo agent, does it accept this login, and is MediaMTX behind it answering? */
export async function checkAgent(
  input: ConnectInput,
  transport?: Transport,
  pageProtocol?: string,
  promptCode?: (retry: boolean) => Promise<string | null>,
): Promise<ConnectResult> {
  const url = normalizeApiUrl(input.url);
  if (isMixedContentBlocked(url, pageProtocol)) return { ok: false, reason: "mixed" };
  const credentials = { username: input.username.trim(), password: input.password };
  const agent = createAgentClient({ baseUrl: url, credentials, promptCode, transport, pageProtocol });
  try {
    const status = await agent.authStatus().catch((error) => {
      if (error instanceof AgentError && error.status === 404) throw new AgentError(-2, "not an agent", null);
      throw error;
    });
    if (!status.accounts) return { ok: false, reason: "not-an-agent" };
    await agent.login();
    const info = await agent.info();
    // A reseller works only with its lines: whether MediaMTX runs is none of its business, so it is not warned.
    const reseller = await agent.me().then((u) => u.role === "reseller", () => false);
    if (reseller || info.edition === "service" || info.edition === "radio" || (Array.isArray(info.modules) && (info.modules.includes("service") || info.modules.includes("landing") || info.modules.includes("radio")))) {
      return { ok: true, agentVersion: info.version, mediamtx: { state: "none" } };
    }
    let mediamtx: { state: "up"; version: string } | { state: "down" } = { state: "down" };
    try {
      const mtx = createApiClient({
        baseUrl: `${url}${GATEWAY_PATH}`, ...credentials, transport,
        bearer: { token: () => agent.sessionToken(), drop: () => agent.dropSession() },
      });
      const version = await getInfo(mtx);
      mediamtx = { state: "up", version: version?.version ?? "" };
    } catch {
      // The agent is fine; MediaMTX just is not running (yet).
    }
    return { ok: true, agentVersion: info.version, mediamtx };
  } catch (error) {
    if (error instanceof AgentError) {
      if (error.status === 401 || error.status === 403) return { ok: false, reason: "unauthorized" };
      if (error.status === 429) return { ok: false, reason: "limited" };
      if (error.status === MIXED_CONTENT) return { ok: false, reason: "mixed" };
      if (error.status === -2) return { ok: false, reason: "not-an-agent" };
    }
    return { ok: false, reason: "unreachable" };
  }
}

/** An agent that serves this panel from its own address and signs people in with accounts. */
export interface EmbeddedAgent {
  url: string;
  /** True until the agent's first user exists. */
  needsFirstUser: boolean;
}

/**
 * When the panel is served by an agent (same origin), says so, so the panel can enter it without any setup.
 * An agent that only knows its API token is not taken over: it keeps the usual "add a server" flow.
 */
export async function detectEmbeddedAgent(origin: string = typeof location === "undefined" ? "" : location.origin, transport?: Transport): Promise<EmbeddedAgent | null> {
  if (!origin || !/^https?:/.test(origin)) return null;
  try {
    const status = await createAgentClient({ baseUrl: origin, transport, timeoutMs: 2500 }).authStatus();
    return status.agent === true && status.accounts ? { url: origin, needsFirstUser: Boolean(status.setup) } : null;
  } catch {
    return null;
  }
}

/** The origin of the agent that served this panel, when it signs in with accounts (so "connect this machine" works). */
export async function detectLocalAgent(origin?: string, transport?: Transport): Promise<string | null> {
  return (await detectEmbeddedAgent(origin, transport))?.url ?? null;
}
