import { describe, expect, it } from "vitest";
import type { HttpRequest, Transport } from "../http";
import { buildAgentServer, checkAgent, detectEmbeddedAgent, detectLocalAgent, hostLabel, isLoopbackHost, loopbackMismatch } from "./connect";

describe("buildAgentServer", () => {
  it("points MediaMTX at the agent's gateway with the agent's credentials", () => {
    const s = buildAgentServer({ name: "  ", url: "192.168.1.20:9980/", username: " admin ", password: "pw secret" });
    expect(s.endpoints).toEqual([{ type: "lan", apiUrl: "http://192.168.1.20:9980/mediamtx" }]);
    expect(s.username).toBe("admin");
    expect(s.password).toBe("pw secret");
    expect(s.agent).toEqual({ url: "http://192.168.1.20:9980", token: "", username: "admin", password: "pw secret" });
    expect(s.viaAgent).toBe(true);
    expect(s.name).toBe("192.168.1.20");
  });
  it("keeps a name the user typed", () => {
    expect(buildAgentServer({ name: "Casa", url: "https://nodo.example.net", username: "a", password: "b" }).name).toBe("Casa");
  });
  it("hostLabel copes with garbage", () => {
    expect(hostLabel("http://x.example:9980/path")).toBe("x.example");
    expect(hostLabel("")).toBe("");
  });
});

/** A transport that behaves like an agent with MediaMTX behind it, or without. */
function fake(options: { accounts?: boolean; setup?: boolean; loginStatus?: number; mediamtx?: "up" | "down" | "denied"; notAgent?: boolean; down?: boolean } = {}) {
  const calls: HttpRequest[] = [];
  const transport: Transport = async (r) => {
    calls.push(r);
    if (options.down) throw new Error("refused");
    const path = new URL(r.url).pathname;
    const reply = (status: number, data: unknown) => ({ status, ok: status >= 200 && status < 300, data });
    if (options.notAgent) return reply(404, "not found");
    if (path === "/api/v1/auth/status") return reply(200, { agent: true, accounts: options.accounts ?? true, setup: options.setup ?? false, version: "1" });
    if (path === "/api/v1/auth/login") return options.loginStatus && options.loginStatus !== 200 ? reply(options.loginStatus, { error: "x" }) : reply(200, { token: "sess" });
    if (path === "/api/v1/info") return reply(200, { version: "0.1.1", ffmpeg: "", mediamtx: true, startedAt: 1 });
    if (path === "/mediamtx/v3/info") {
      if (options.mediamtx === "down") return reply(502, { error: "MediaMTX no responde" });
      if (options.mediamtx === "denied") return reply(401, { error: "no" });
      return reply(200, { version: "v1.21.4", started: "2026-01-01T00:00:00Z" });
    }
    return reply(404, null);
  };
  return { transport, calls };
}

const input = { name: "", url: "10.0.0.5:9980", username: "admin", password: "pw" };

describe("checkAgent", () => {
  it("reports the agent and MediaMTX versions when all is well", async () => {
    const { transport, calls } = fake();
    const r = await checkAgent(input, transport, "http:");
    expect(r).toEqual({ ok: true, agentVersion: "0.1.1", mediamtx: { state: "up", version: "v1.21.4" } });
    // The MediaMTX probe goes through the gateway with the session bearer (Basic would bypass 2FA).
    const probe = calls.find((c) => c.url.endsWith("/mediamtx/v3/info"))!;
    expect(probe.headers?.Authorization).toMatch(/^Bearer /);
  });
  it("is still a success when MediaMTX is not running yet", async () => {
    expect(await checkAgent(input, fake({ mediamtx: "down" }).transport, "http:")).toMatchObject({ ok: true, mediamtx: { state: "down" } });
  });
  it("tells a wrong login apart from an unreachable agent and from rate limiting", async () => {
    expect(await checkAgent(input, fake({ loginStatus: 401 }).transport, "http:")).toEqual({ ok: false, reason: "unauthorized" });
    expect(await checkAgent(input, fake({ loginStatus: 429 }).transport, "http:")).toEqual({ ok: false, reason: "limited" });
    expect(await checkAgent(input, fake({ down: true }).transport, "http:")).toEqual({ ok: false, reason: "unreachable" });
  });
  it("recognizes an address that is not a Nodo agent, or one without accounts", async () => {
    expect(await checkAgent(input, fake({ notAgent: true }).transport, "http:")).toEqual({ ok: false, reason: "not-an-agent" });
    expect(await checkAgent(input, fake({ accounts: false }).transport, "http:")).toEqual({ ok: false, reason: "not-an-agent" });
  });
  it("does not even try an http agent from an https page", async () => {
    const { transport, calls } = fake();
    expect(await checkAgent(input, transport, "https:")).toEqual({ ok: false, reason: "mixed" });
    expect(calls).toHaveLength(0);
  });
});

describe("detectLocalAgent", () => {
  it("offers the origin when it answers like an agent with accounts", async () => {
    expect(await detectLocalAgent("http://10.0.0.5:9980", fake().transport)).toBe("http://10.0.0.5:9980");
  });
  it("offers nothing for a plain web server, an agent without accounts, or no network", async () => {
    expect(await detectLocalAgent("http://x", fake({ notAgent: true }).transport)).toBeNull();
    expect(await detectLocalAgent("http://x", fake({ accounts: false }).transport)).toBeNull();
    expect(await detectLocalAgent("http://x", fake({ down: true }).transport)).toBeNull();
    expect(await detectLocalAgent("capacitor://localhost", fake().transport)).toBeNull();
    expect(await detectLocalAgent("", fake().transport)).toBeNull();
  });
});

describe("detectEmbeddedAgent", () => {
  it("tells whether the agent that serves the panel still needs its first user", async () => {
    expect(await detectEmbeddedAgent("http://10.0.0.5:9980", fake().transport)).toEqual({ url: "http://10.0.0.5:9980", needsFirstUser: false });
    expect(await detectEmbeddedAgent("http://10.0.0.5:9980", fake({ setup: true }).transport)).toEqual({ url: "http://10.0.0.5:9980", needsFirstUser: true });
  });
  it("is null for a plain web server, a token-only agent, no network, or an origin that is not http", async () => {
    expect(await detectEmbeddedAgent("http://x", fake({ notAgent: true }).transport)).toBeNull();
    expect(await detectEmbeddedAgent("http://x", fake({ accounts: false }).transport)).toBeNull();
    expect(await detectEmbeddedAgent("http://x", fake({ down: true }).transport)).toBeNull();
    expect(await detectEmbeddedAgent("capacitor://localhost", fake().transport)).toBeNull();
  });
});

describe("loopbackMismatch", () => {
  it("warns when the address means this device but the panel is not on the server", () => {
    expect(loopbackMismatch("127.0.0.1:9980", "172.27.2.3", false)).toBe(true);
    expect(loopbackMismatch("http://localhost:9980", "panel.example.com", false)).toBe(true);
    expect(loopbackMismatch("127.0.0.1:9980", "127.0.0.1", true)).toBe(true); // the phone app is never on the server
  });
  it("stays quiet when the browser really is on the server, or the address is a real one", () => {
    expect(loopbackMismatch("127.0.0.1:9980", "127.0.0.1", false)).toBe(false);
    expect(loopbackMismatch("localhost:9980", "localhost", false)).toBe(false);
    expect(loopbackMismatch("172.27.2.3:9980", "172.27.2.3", false)).toBe(false);
    expect(loopbackMismatch("", "172.27.2.3", false)).toBe(false);
  });
  it("recognises the loopback spellings", () => {
    for (const h of ["localhost", "127.0.0.1", "127.1.2.3", "::1", "[::1]"]) expect(isLoopbackHost(h)).toBe(true);
    expect(isLoopbackHost("172.27.2.3")).toBe(false);
  });
});
