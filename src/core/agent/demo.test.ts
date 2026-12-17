import { describe, expect, it } from "vitest";
import { createAgentClient } from "./api";
import { createDemoAgentTransport, DEMO_AGENT_TOKEN, DEMO_AGENT_URL, resolveMapping } from "./demo";
import { formToService, EMPTY_SERVICE_FORM } from "./form";

const make = () => createAgentClient({ baseUrl: DEMO_AGENT_URL, token: DEMO_AGENT_TOKEN, transport: createDemoAgentTransport(() => 1_000_000_000_000), pageProtocol: "https:" });

describe("demo agent", () => {
  it("rejects a wrong token", async () => {
    const client = createAgentClient({ baseUrl: DEMO_AGENT_URL, token: "nope", transport: createDemoAgentTransport(), pageProtocol: "https:" });
    await expect(client.list()).rejects.toMatchObject({ status: 401 });
  });

  it("starts with a running service whose mapping follows the languages", async () => {
    const [view] = await make().list();
    expect(view?.status.state).toBe("running");
    expect(view?.status.mapping.map((m) => [m.outPid, m.inPid, m.state])).toEqual([[256, 1331, "ok"], [257, 1333, "ok"], [258, 1332, "ok"]]);
  });

  it("exports and re-imports the node configuration", async () => {
    const client = make();
    const doc = await client.exportConfig(true);
    expect(doc).toMatchObject({ format: "nodo-config", version: 1, containsSecrets: true });
    expect((await client.exportConfig(false)).containsSecrets).toBe(false);
    const dry = await client.importConfig(doc, { replace: true, dryRun: true });
    expect(dry.applied).toBe(false);
    expect(dry.sections.services?.updated).toBe(1);
    const done = await client.importConfig(doc, { replace: true, dryRun: false });
    expect(done.applied).toBe(true);
    await expect(client.importConfig({ format: "other" }, { replace: false, dryRun: true })).rejects.toMatchObject({ status: 400 });
  });

  it("keeps the output PIDs when the active input changes", async () => {
    const client = make();
    const after = await client.switchInput("deportes-hd", 1);
    expect(after.status.activeInput).toBe(1);
    expect(after.status.mapping.map((m) => [m.outPid, m.inPid, m.state])).toEqual([[256, 2000, "ok"], [257, 2001, "ok"], [258, 2002, "ok"]]);
    expect(after.status.events[0]?.message).toContain("cambio manual");
    await expect(client.switchInput("deportes-hd", 9)).rejects.toMatchObject({ status: 400 });
  });

  it("reports which streams each input lacks and lets a map fill them in", async () => {
    const client = make();
    const view = (await client.list())[0]!;
    // Different PID numbers and order never matter: both demo inputs carry everything the output asks for.
    expect(view.status.inputs.map((i) => i.compat?.state)).toEqual(["ok", "ok"]);
    const askFrench = { ...view.service, profile: { ...view.service.profile, streams: [view.service.profile.streams[0]!, { pid: 257, kind: "audio" as const, lang: "fra" }] } };
    const missing = await client.update(askFrench);
    expect(missing.status.inputs[0]!.compat).toMatchObject({ state: "missing", missing: [{ outPid: 257, kind: "audio", lang: "fra" }] });
    const mapped = await client.update({ ...askFrench, inputs: [{ ...askFrench.inputs[0]!, map: [{ outPid: 257, inPid: 1333 }] }, askFrench.inputs[1]!] });
    expect(mapped.status.inputs[0]!.compat?.state).toBe("ok");
  });

  it("pins a manual choice and releases it", async () => {
    const client = make();
    expect((await client.switchInput("deportes-hd", 1)).status.pinned).toBe(true);
    const released = await client.releaseInput("deportes-hd");
    expect(released.status.pinned).toBeUndefined();
    expect(released.status.events[0]?.message).toContain("liberada");
  });

  it("creates, updates, stops, resumes and deletes a service", async () => {
    const client = make();
    const created = await client.create({ ...formToService({ ...EMPTY_SERVICE_FORM, name: "Cámara Patio", inputs: [{ url: "udp://239.1.1.9:1234", timeoutSec: "" }], outputs: [{ url: "udp://239.2.2.2:1234" }] }) });
    expect(created.service.id).toBe("camara-patio");
    await expect(client.create({ ...created.service, id: "camara-patio" })).rejects.toMatchObject({ status: 409 });
    const renamed = await client.update({ ...created.service, name: "Patio" });
    expect(renamed.service.name).toBe("Patio");
    expect((await client.setEnabled("camara-patio", false)).status.state).toBe("stopped");
    expect((await client.setEnabled("camara-patio", true)).status.state).toBe("running");
    await client.remove("camara-patio");
    expect((await client.list()).map((v) => v.service.id)).toEqual(["deportes-hd"]);
    await expect(client.remove("camara-patio")).rejects.toMatchObject({ status: 404 });
  });
});

describe("resolveMapping", () => {
  const profile = {
    serviceId: 1, pmtPid: 4096,
    streams: [
      { pid: 256, kind: "video" as const },
      { pid: 257, kind: "audio" as const, lang: "spa", fallbackAny: true },
      { pid: 258, kind: "audio" as const, lang: "eng" },
    ],
  };
  const program = (langs: string[]) => ({
    number: 1, pmtPid: 4096, pcrPid: 1, version: 0,
    streams: [{ pid: 1, type: 27, kind: "video" as const, codec: "h264" }, ...langs.map((lang, i) => ({ pid: 10 + i, type: 15, kind: "audio" as const, codec: "aac", lang }))],
  });

  it("matches exact languages first, so a fallback never steals a track another PID needs", () => {
    expect(resolveMapping(profile, program(["eng"])).map((m) => m.state)).toEqual(["ok", "missing", "ok"]);
  });

  it("uses a fallback only for leftovers", () => {
    const map = resolveMapping(profile, program(["eng", "fra"]));
    expect(map.map((m) => [m.inPid, m.state])).toEqual([[1, "ok"], [11, "fallback"], [10, "ok"]]);
  });

  it("is all missing before any input is analyzed", () => {
    expect(resolveMapping(profile, undefined).every((m) => m.state === "missing")).toBe(true);
  });

  it("reports the language the output announces and the one the source gives", () => {
    const untagged = { ...program([]), streams: [...program([]).streams, { pid: 10, type: 15, kind: "audio" as const, codec: "aac" }] };
    const chosen = { ...profile, streams: [profile.streams[0]!, { pid: 257, kind: "audio" as const, outLang: "por" }, { pid: 258, kind: "audio" as const, lang: "eng" }] };
    expect(resolveMapping(chosen, untagged)[1]).toMatchObject({ inPid: 10, lang: "por" });
    expect(resolveMapping(chosen, untagged)[1]).not.toHaveProperty("srcLang");
    // Nothing chosen: the selector's language fills a source without one, as the agent does.
    expect(resolveMapping(profile, untagged)[1]).toMatchObject({ inPid: 10, state: "fallback", lang: "spa" });
    // An input's rule beats the profile, and a rule with only a language does not move the stream.
    const tagged = program(["spa", "eng"]);
    const map = resolveMapping(chosen, tagged, [{ outPid: 258, outLang: "none" }]);
    expect(map[1]).toMatchObject({ inPid: 10, lang: "por", srcLang: "spa" });
    expect(map[2]).toMatchObject({ inPid: 11, srcLang: "eng" });
    expect(map[2]).not.toHaveProperty("lang");
  });

  it("keeps the waiting screen off until it is turned on, and guards its pictures", async () => {
    const client = make();
    const state = await client.slate();
    expect(state.default.enabled).toBe(false);
    expect(state.images).toEqual([]);
    expect((await client.list())[0]?.status.slate).toBeUndefined();
    const id = await client.slateUpload("iVBORw0KGgo=");
    expect(await client.slateImage(id)).toMatch(/^data:image\/png;base64,/);
    await expect(client.slateSave({ enabled: true, afterSec: 1 })).rejects.toMatchObject({ status: 422 });
    await expect(client.slateSave({ enabled: true, image: "0123456789abcdef.png" })).rejects.toMatchObject({ status: 422 });
    await client.slateSave({ enabled: true, text: "Pronto", image: id });
    expect((await client.list())[0]?.status.slate).toMatchObject({ active: false, ready: true, afterSec: 10 });
    // The preview of a picture carries the title and the text over it, unless they are hidden.
    const svg = async (url: string) => atob(url.replace(/^data:[^,]*,/, ""));
    const withText = await svg(await client.slatePreview({ title: "Deportes HD", text: "", background: "", image: id }));
    expect(withText).toContain("<image");
    expect(withText).toContain("Deportes HD");
    expect(withText).toContain("Pronto");
    expect(await svg(await client.slatePreview({ title: "Deportes HD", text: "", background: "", image: id, hideText: true }))).not.toContain("Deportes HD");
    // The general background is the default's picture.
    expect(await svg(await client.slatePreview({ title: "C", text: "", background: "" }))).toContain("<image");
    await expect(client.slatePreview({ title: "C", text: "", background: "", image: "0123456789abcdef.png" })).rejects.toMatchObject({ status: 404 });
    // A video is told apart by its bytes ("ftyp" at byte 4) and shows a poster.
    const video = await client.slateUpload(btoa("\0\0\0\x20ftypisom" + "x".repeat(64)));
    expect(video).toMatch(/\.mp4$/);
    expect(await client.slateImage(video)).toMatch(/^data:image\/svg\+xml;base64,/);
    expect(await svg(await client.slatePreview({ title: "C", text: "", background: "", image: video }))).toContain("<image");
    await expect(client.slateDeleteImage(id)).rejects.toMatchObject({ status: 409 });
    await client.slateSave({ enabled: false });
    await client.slateDeleteImage(id);
    await client.slateDeleteImage(video);
    expect((await client.slate()).images).toEqual([]);
  });
  it("sets up tunnels with one action and hides private keys", async () => {
    const client = make();
    expect((await client.tunnels()).mode).toBe("");
    const server = await client.tunnelServer({});
    expect(server).toMatchObject({ mode: "server", listenPort: 51820, address: "10.255.0.1/24", networksAuto: true });
    expect(JSON.stringify(server)).not.toMatch(/privateKey/i);
    const { site, config } = await client.tunnelAddSite({ name: "Sede Norte" });
    expect(site).toMatchObject({ id: "sede-norte", kind: "nodo", tunnelIP: "10.255.0.2" });
    expect(config.text).toMatch(/^nodo-wg1:/);
    expect(config.portForward).toContain("dst-port=51820");
    const router = await client.tunnelAddSite({ name: "Router", kind: "mikrotik", networks: ["192.168.88.0/24"] });
    expect(router.site.tunnelIP).toBe("10.255.0.3");
    expect(router.config.text).toContain("/interface wireguard add");
    await expect(client.tunnelAddSite({ name: "Dup", kind: "linux", networks: ["192.168.10.0/24"] })).rejects.toMatchObject({ status: 422 });
    expect((await client.tunnels()).sites?.[0]).toMatchObject({ up: true });
    const metrics = await client.tunnelMetrics();
    expect(metrics.nodes.map((n) => [n.self ?? false, n.name, n.reporting])).toEqual([[true, "", true], [false, "Sede Norte", true], [false, "Router", false]]);
    expect(metrics.nodes[0]!.points).toHaveLength(240);
    expect(metrics.nodes[2]!.points[0]).toMatchObject({ tunRxBps: expect.any(Number) });
    expect(metrics.nodes[2]!.points[0]!.cpu).toBeUndefined();
    await expect(client.tunnelJoin("nodo-wg1:x")).rejects.toMatchObject({ status: 422 });
    expect((await client.tunnelRemoveSite("sede-norte")).sites).toHaveLength(1);
    await client.tunnelDisable();
    expect((await client.tunnelMetrics()).nodes).toEqual([]);
    const joined = await client.tunnelJoin("nodo-wg1:abc");
    expect(joined.server).toMatchObject({ autoNets: true, announce: ["192.168.10.0/24"] });
    expect((await client.tunnelAnnounce(["172.16.0.0/16"])).server).toMatchObject({ autoNets: false, announce: ["172.16.0.0/16"] });
    expect(await client.tunnelLocalNetworks()).toEqual(["192.168.10.0/24"]);
  });
});
