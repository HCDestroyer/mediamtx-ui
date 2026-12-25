import { describe, expect, it } from "vitest";
import { AgentError, createAgentClient, MIXED_CONTENT, UNREACHABLE } from "./api";
import { TransportError, type HttpRequest, type Transport } from "../http";

function fake(respond: (r: HttpRequest) => { status: number; data?: unknown } | Error) {
  const calls: HttpRequest[] = [];
  const transport: Transport = async (r) => {
    calls.push(r);
    const out = respond(r);
    if (out instanceof Error) throw out;
    return { status: out.status, ok: out.status >= 200 && out.status < 300, data: out.data ?? null };
  };
  return { calls, client: createAgentClient({ baseUrl: "http://10.0.0.5:9998/", token: "tok", transport, pageProtocol: "http:" }) };
}

describe("agent client", () => {
  it("sends the bearer token and uses the right verbs and paths", async () => {
    const { client, calls } = fake(() => ({ status: 200, data: [] }));
    await client.list();
    await client.setEnabled("deportes hd", true);
    await client.setEnabled("deportes hd", false);
    await client.switchInput("a", 1);
    await client.update({ id: "a" } as never);
    await client.create({ name: "x" } as never);
    await client.remove("a");
    expect(calls.map((c) => `${c.method} ${c.url}`)).toEqual([
      "GET http://10.0.0.5:9998/api/v1/services",
      "POST http://10.0.0.5:9998/api/v1/services/deportes%20hd/enable",
      "POST http://10.0.0.5:9998/api/v1/services/deportes%20hd/disable",
      "POST http://10.0.0.5:9998/api/v1/services/a/switch",
      "PUT http://10.0.0.5:9998/api/v1/services/a",
      "POST http://10.0.0.5:9998/api/v1/services",
      "DELETE http://10.0.0.5:9998/api/v1/services/a",
    ]);
    expect(calls.every((c) => c.headers?.Authorization === "Bearer tok")).toBe(true);
    expect(calls[3]?.body).toEqual({ input: 1 });
  });

  it("exports with secrets unless told otherwise and asks for confirmation to replace", async () => {
    const { client, calls } = fake(() => ({ status: 200, data: {} }));
    await client.exportConfig(true);
    await client.exportConfig(false);
    await client.importConfig({ format: "nodo-config" }, { replace: false, dryRun: true });
    await client.importConfig({ format: "nodo-config" }, { replace: true, dryRun: true });
    await client.importConfig({ format: "nodo-config" }, { replace: true, dryRun: false });
    expect(calls.map((c) => `${c.method} ${c.url.replace("http://10.0.0.5:9998", "")}`)).toEqual([
      "GET /api/v1/config/export?secrets=1",
      "GET /api/v1/config/export?secrets=0",
      "POST /api/v1/config/import?mode=merge&dryRun=1",
      "POST /api/v1/config/import?mode=replace&dryRun=1",
      "POST /api/v1/config/import?mode=replace&dryRun=0&confirm=1",
    ]);
  });

  it("surfaces the message of the agent", async () => {
    const { client } = fake(() => ({ status: 400, data: { error: "input 1: address must look like type://address" } }));
    const error = await client.create({ name: "x" } as never).catch((e) => e);
    expect(error).toBeInstanceOf(AgentError);
    expect(error).toMatchObject({ status: 400, detail: "input 1: address must look like type://address" });
  });

  it("tells a bad token apart from an unreachable agent", async () => {
    const bad = await fake(() => ({ status: 401, data: { error: "missing or wrong token" } })).client.list().catch((e) => e);
    expect(bad.status).toBe(401);
    const down = await fake(() => new TransportError("network", "refused")).client.list().catch((e) => e);
    expect(down.status).toBe(UNREACHABLE);
  });

  it("does not call an http agent from an https page", async () => {
    const calls: HttpRequest[] = [];
    const client = createAgentClient({
      baseUrl: "http://10.0.0.5:9998", token: "t", pageProtocol: "https:",
      transport: async (r) => { calls.push(r); return { status: 200, ok: true, data: [] }; },
    });
    const error = await client.list().catch((e) => e);
    expect(error.status).toBe(MIXED_CONTENT);
    expect(calls).toHaveLength(0);
  });
});

describe("service preview calls", () => {
  it("starts the preview and returns the playlist address with the credentials to fetch it", async () => {
    const { client, calls } = fake(() => ({ status: 200, data: { playlist: "/api/v1/services/deportes%20hd/preview/index.m3u8" } }));
    const preview = await client.previewStart("deportes hd");
    expect(`${calls[0]?.method} ${calls[0]?.url}`).toBe("POST http://10.0.0.5:9998/api/v1/services/deportes%20hd/preview");
    expect(preview).toEqual({
      url: "http://10.0.0.5:9998/api/v1/services/deportes%20hd/preview/index.m3u8",
      headers: { Authorization: "Bearer tok" },
    });
  });

  it("stops it with DELETE", async () => {
    const { client, calls } = fake(() => ({ status: 204 }));
    await client.previewStop("a");
    expect(`${calls[0]?.method} ${calls[0]?.url}`).toBe("DELETE http://10.0.0.5:9998/api/v1/services/a/preview");
  });

  it("passes the agent's reason on when it cannot start", async () => {
    const { client } = fake(() => ({ status: 409, data: { error: "the service is not running" } }));
    await expect(client.previewStart("a")).rejects.toMatchObject({ status: 409 });
  });

  it("uses the session token, not the password, for the playlist when logged in with an account", async () => {
    const transport: Transport = async (r) => {
      const path = new URL(r.url).pathname;
      if (path === "/api/v1/auth/login") return { status: 200, ok: true, data: { token: "sess" } };
      return { status: 200, ok: true, data: { playlist: "/api/v1/services/a/preview/index.m3u8" } };
    };
    const client = createAgentClient({ baseUrl: "http://10.9.9.7:9980", credentials: { username: "u", password: "pw-secret" }, transport, pageProtocol: "http:" });
    const preview = await client.previewStart("a");
    expect(preview.headers.Authorization).toBe("Bearer sess");
    expect(JSON.stringify(preview)).not.toContain("pw-secret");
  });
});

describe("agent client with username and password", () => {
  const creds = { username: "admin", password: "correct horse" };

  function agent(sessionToken: () => string) {
    const calls: HttpRequest[] = [];
    let valid = "";
    const transport: Transport = async (r) => {
      calls.push(r);
      const path = new URL(r.url).pathname;
      if (path === "/api/v1/auth/login") return { status: 200, ok: true, data: { token: (valid = sessionToken()) } };
      if (r.headers?.Authorization !== `Bearer ${valid}`) return { status: 401, ok: false, data: { error: "no" } };
      return { status: 200, ok: true, data: [] };
    };
    return { calls, rotate: () => { valid = "rotated"; }, make: (url = "http://10.9.9.9:9980") => createAgentClient({ baseUrl: url, credentials: creds, transport, pageProtocol: "http:" }) };
  }

  it("logs in once, then reuses the session across clients", async () => {
    const { calls, make } = agent(() => "s1");
    await make().list();
    await make().list();
    expect(calls.filter((c) => c.url.endsWith("/auth/login"))).toHaveLength(1);
    expect(calls[0]?.body).toEqual(creds);
    expect(calls[1]?.headers?.Authorization).toBe("Bearer s1");
  });

  it("logs in again when the session is rejected, and retries once", async () => {
    let n = 0;
    const { calls, rotate, make } = agent(() => `s${++n}`);
    await make("http://10.9.9.8:9980").list(); // logs in
    rotate(); // the agent no longer accepts the cached session (restart with a new secret, password change)
    expect(await make("http://10.9.9.8:9980").list()).toEqual([]);
    expect(calls.filter((c) => c.url.endsWith("/auth/login"))).toHaveLength(2);
  });

  it("gives up with 401 when the credentials are wrong", async () => {
    const transport: Transport = async () => ({ status: 401, ok: false, data: { error: "wrong username or password" } });
    const client = createAgentClient({ baseUrl: "http://10.9.9.7:9980", credentials: creds, transport, pageProtocol: "http:" });
    const error = await client.list().catch((e) => e);
    expect(error).toMatchObject({ status: 401, detail: "wrong username or password" });
  });

  it("stops sending a password the agent rejected until the user signs in by hand", async () => {
    // After a password change, a tab still holding the old password must not log in on every refresh:
    // each try costs a rate-limit attempt and ends in "too many attempts" for everyone behind that address.
    const calls: HttpRequest[] = [];
    let accepted = "new password";
    const transport: Transport = async (r) => {
      calls.push(r);
      const path = new URL(r.url).pathname;
      if (path === "/api/v1/auth/login") {
        const ok = (r.body as { password: string }).password === accepted;
        return ok ? { status: 200, ok: true, data: { token: "s" } } : { status: 401, ok: false, data: { error: "wrong username or password" } };
      }
      return { status: 200, ok: true, data: [] };
    };
    const stale = () => createAgentClient({ baseUrl: "http://10.9.9.6:9980", credentials: creds, transport, pageProtocol: "http:" });
    const logins = () => calls.filter((c) => c.url.endsWith("/auth/login")).length;
    for (let i = 0; i < 5; i++) await expect(stale().list()).rejects.toMatchObject({ status: 401 });
    expect(logins()).toBe(1);
    // Other credentials are asked as usual.
    const fresh = createAgentClient({ baseUrl: "http://10.9.9.6:9980", credentials: { username: "admin", password: "new password" }, transport, pageProtocol: "http:" });
    expect(await fresh.list()).toEqual([]);
    expect(logins()).toBe(2);
    // Signing in by hand asks the agent again (the password may have been set back).
    accepted = creds.password;
    await stale().login();
    expect(await stale().list()).toEqual([]);
    expect(logins()).toBe(3);
  });

  it("asks for the password again when the agent wants it, and repeats the change once", async () => {
    const calls: HttpRequest[] = [];
    let confirmed = false;
    const answers: Array<string | null> = ["mala", "buena"];
    const retries: boolean[] = [];
    const transport: Transport = async (r) => {
      calls.push(r);
      const at = r.url.replace("http://10.0.0.7:9998", "");
      const reply = (status: number, data: unknown) => ({ status, ok: status < 300, data });
      if (at === "/api/v1/auth/login") return reply(200, { token: "ses" });
      if (at === "/api/v1/auth/confirm") {
        confirmed = (r.body as { password: string }).password === "buena";
        return confirmed ? reply(200, { until: 1 }) : reply(422, { error: "wrong password" });
      }
      return confirmed ? reply(200, {}) : reply(403, { error: "confirm this change with your password", confirm: true });
    };
    const make = () => createAgentClient({
      baseUrl: "http://10.0.0.7:9998", credentials: { username: "ana", password: "x" }, transport, pageProtocol: "http:",
      promptPassword: async (retry) => { retries.push(retry); return answers.shift() ?? null; },
    });
    await make().exportConfig(true);
    expect(retries).toEqual([false, true]);
    expect(calls.map((c) => c.url.split("/api/v1/")[1])).toEqual([
      "auth/login", "config/export?secrets=1", "auth/confirm", "auth/confirm", "config/export?secrets=1",
    ]);
    // Giving up leaves the change undone, with the agent's reason.
    confirmed = false;
    await expect(make().exportConfig(true)).rejects.toMatchObject({ status: 403, confirm: true });
  });

  it("prefers the API token when both are given", async () => {
    const calls: HttpRequest[] = [];
    const client = createAgentClient({
      baseUrl: "http://10.9.9.6:9980", token: "tok", credentials: creds, pageProtocol: "http:",
      transport: async (r) => { calls.push(r); return { status: 200, ok: true, data: [] }; },
    });
    await client.list();
    expect(calls).toHaveLength(1);
    expect(calls[0]?.headers?.Authorization).toBe("Bearer tok");
  });

  it("asks for the status without credentials", async () => {
    const calls: HttpRequest[] = [];
    const client = createAgentClient({
      baseUrl: "http://10.9.9.5:9980", pageProtocol: "http:",
      transport: async (r) => { calls.push(r); return { status: 200, ok: true, data: { agent: true, setup: true, accounts: true, version: "1" } }; },
    });
    expect((await client.authStatus()).setup).toBe(true);
    expect(calls[0]?.headers).toEqual({});
  });
});

describe("MediaMTX configuration calls", () => {
  it("uses the documented routes and sends the overlay as JSON", async () => {
    const { client, calls } = fake(() => ({ status: 200, data: { ok: true, merged: "x" } }));
    await client.mtxState();
    await client.mtxValidate("logLevel: debug\n");
    await client.mtxApply("logLevel: debug\n");
    await client.mtxUndo();
    expect(calls.map((c) => `${c.method} ${new URL(c.url).pathname}`)).toEqual([
      "GET /api/v1/mediamtx/config",
      "POST /api/v1/mediamtx/validate",
      "PUT /api/v1/mediamtx/config",
      "POST /api/v1/mediamtx/undo",
    ]);
    expect(calls[1]?.body).toEqual({ overlay: "logLevel: debug\n" });
    expect(calls[2]?.body).toEqual({ overlay: "logLevel: debug\n" });
  });

  it("surfaces why a configuration was rejected", async () => {
    const { client } = fake(() => ({ status: 422, data: { error: 'json: unknown field "badParam"' } }));
    const error = await client.mtxApply("badParam: 1").catch((e) => e);
    expect(error).toMatchObject({ status: 422, detail: 'json: unknown field "badParam"' });
  });
});

describe("binaries calls", () => {
  it("uses the documented routes", async () => {
    const { client, calls } = fake(() => ({ status: 200, data: { version: "v1.21.4" } }));
    await client.binaries();
    expect(await client.latestMediaMtx()).toBe("v1.21.4");
    await client.installMediaMtx("latest");
    await client.useMediaMtx("v1.21.4");
    await client.removeMediaMtx("v1.20.2");
    await client.mediaMtxProcess(50);
    await client.controlMediaMtx("restart");
    expect(calls.map((c) => `${c.method} ${new URL(c.url).pathname}${new URL(c.url).search}`)).toEqual([
      "GET /api/v1/binaries",
      "GET /api/v1/binaries/mediamtx/latest",
      "POST /api/v1/binaries/mediamtx/install",
      "POST /api/v1/binaries/mediamtx/use",
      "DELETE /api/v1/binaries/mediamtx/v1.20.2",
      "GET /api/v1/mediamtx/process?lines=50",
      "POST /api/v1/mediamtx/process/restart",
    ]);
    expect(calls[2]?.body).toEqual({ version: "latest" });
  });

  it("gives an install far more time than a normal call", async () => {
    const { client, calls } = fake(() => ({ status: 200, data: {} }));
    await client.installMediaMtx("v1.21.4");
    await client.binaries();
    expect(calls[0]?.timeoutMs).toBeGreaterThanOrEqual(10 * 60_000);
    expect(calls[1]?.timeoutMs).toBeLessThanOrEqual(10_000);
  });
});

describe("host call", () => {
  it("reads /api/v1/host", async () => {
    const { client, calls } = fake(() => ({ status: 200, data: { findings: [] } }));
    await client.host();
    expect(`${calls[0]?.method} ${new URL(calls[0]!.url).pathname}`).toBe("GET /api/v1/host");
  });
});
