import { describe, expect, it } from "vitest";
import { USERNAME_RE, byRoom, groupsCsv, canDeliver, defaultDelivery, isOnline, fromDateInput, normalizeCode, generatePassword, move, playerUrls, statusOf, suggestUsername, toDateInput, validPassword, messageFor, messageLive, netAdvice, netIssues, qualityRows, appVersions, reviewChoice, takenServices } from "./iptv";
import type { CatalogReport, IptvDevice, IptvReviewStream } from "./iptv";
import { catalogChanges, iptvApi } from "./iptv";
import type { AgentClient } from "./api";

describe("iptv helpers", () => {
  it("suggests a free username from a name", () => {
    const taken = new Set(["maria.lopez"]);
    expect(suggestUsername("María López", (u) => taken.has(u))).toBe("maria.lopez2");
    expect(suggestUsername("Ana", () => false)).toBe("ana.tv");
    expect(suggestUsername("  ", () => false)).toBe("abonado");
    expect(USERNAME_RE.test(suggestUsername("José Ñandú Pérez de la Torre y Alvarado", () => false))).toBe(true);
  });

  it("generates passwords the contract accepts", () => {
    for (let i = 0; i < 20; i++) expect(validPassword(generatePassword())).toBe(true);
    expect(generatePassword(4, () => 0)).toBe("aaaa");
    expect(validPassword("con espacio")).toBe(false);
    expect(validPassword("corta")).toBe(false);
  });

  it("tells the status a subscriber is in", () => {
    expect(statusOf({ state: "activo", overdue: false }, 100)).toBe("activo");
    expect(statusOf({ state: "activo", overdue: true }, 100)).toBe("moroso");
    expect(statusOf({ state: "activo", overdue: true, expiresAt: 50 }, 100)).toBe("vencido");
    expect(statusOf({ state: "corte", overdue: true, expiresAt: 50 }, 100)).toBe("corte");
  });

  it("round-trips dates to the end of the day", () => {
    const unix = fromDateInput("2027-03-09");
    expect(toDateInput(unix)).toBe("2027-03-09");
    expect(new Date(unix * 1000).getHours()).toBe(23);
    expect(fromDateInput("")).toBe(0);
    expect(toDateInput(0)).toBe("");
  });

  it("builds the player addresses on the listener's port", () => {
    const u = playerUrls(":8080", "10.0.0.2:9980", "ana", "a&b");
    expect(u.server).toBe("http://10.0.0.2:8080");
    expect(u.m3u).toBe("http://10.0.0.2:8080/get.php?username=ana&password=a%26b&type=m3u_plus&output=ts");
    expect(playerUrls("0.0.0.0:80", "tv.example.com", "a", "b").server).toBe("http://tv.example.com");
    expect(playerUrls(":8080", "[fd00::1]:9980", "a", "b").server).toBe("http://[fd00::1]:8080");
  });

  it("moves list items within bounds", () => {
    expect(move(["a", "b", "c"], 0, 1)).toEqual(["b", "a", "c"]);
    expect(move(["a", "b", "c"], 0, -1)).toEqual(["a", "b", "c"]);
    expect(move(["a", "b", "c"], 2, -2)).toEqual(["c", "a", "b"]);
  });

  it("offers only the deliveries a device can use", () => {
    expect(canDeliver({ kind: "android_tv", tests: {} }, "multicast")).toBe(true);
    expect(canDeliver({ kind: "android_tv", tests: { multicast: false, "http-ts": true } }, "multicast")).toBe(false);
    expect(canDeliver({ kind: "android_tv", tests: { multicast: false, "http-ts": true } }, "http-ts")).toBe(true);
    expect(canDeliver({ kind: "android_tv", tests: { multicast: false, "http-ts": true } }, "hls")).toBe(false);
    expect(canDeliver({ kind: "ios", tests: {} }, "http-ts")).toBe(false);
    expect(canDeliver({ kind: "roku", tests: { hls: true } }, "hls")).toBe(true);
  });

  it("starts on multicast only when the device reached it", () => {
    expect(defaultDelivery({ kind: "android_tv", tests: {} })).toBe("http-ts");
    expect(defaultDelivery({ kind: "android_tv", tests: { multicast: true, "http-ts": true } })).toBe("multicast");
    expect(defaultDelivery({ kind: "ios", tests: {} })).toBe("hls");
    expect(defaultDelivery({ kind: "android_tv", tests: { multicast: true, "http-ts": true }, link: "inalambrico" })).toBe("http-ts");
  });

  it("orders rooms the way a hotel reads them", () => {
    const list = [{ room: "201", code: "A" }, { room: "", label: "Lobby", code: "B" }, { room: "102", code: "C" }, { room: "1001", code: "D" }];
    expect(byRoom(list).map((d) => d.code)).toEqual(["C", "A", "D", "B"]);
    expect(isOnline({ lastSeen: 1000 }, 1300)).toBe(true);
    expect(isOnline({ lastSeen: 1000 }, 1700)).toBe(false);
    expect(isOnline({}, 1000)).toBe(false);
  });

  it("writes a package's groups as CSV for the OLT", () => {
    const csv = groupsCsv({ package: "Hogar", ranges: [], missing: [], maxGroups: 2, exceptions: [], groups: [
      { channel: "a", name: "Canal, Local", streamId: 7, ip: "239.10.0.1", port: 1234, rtp: true },
      { channel: "b", name: "Noticias", ip: "239.10.0.2", port: 1234 },
    ] });
    expect(csv).toBe('canal,stream_id,grupo,puerto,protocolo\n"Canal, Local",7,239.10.0.1,1234,rtp\nNoticias,,239.10.0.2,1234,udp\n');
  });

  it("normalizes pairing codes", () => {
    expect(normalizeCode("acde 2349")).toBe("ACDE-2349");
    expect(normalizeCode("ACDE-2349")).toBe("ACDE-2349");
    expect(normalizeCode(" ab ")).toBe("AB");
  });
});

describe("messages on the TVs", () => {
  const sub = { id: 7, username: "ana", zone: "Norte ", state: "activo" as const, overdue: false, packageId: 3 };
  it("reaches the subscribers it targets, like the server", () => {
    expect(messageFor({ target: "todos" }, sub)).toBe(true);
    expect(messageFor({ target: "paquete", targetValue: "3" }, sub)).toBe(true);
    expect(messageFor({ target: "paquete", targetValue: "4" }, sub)).toBe(false);
    expect(messageFor({ target: "zona", targetValue: "norte" }, sub)).toBe(true);
    expect(messageFor({ target: "abonado", targetValue: "ana" }, sub)).toBe(true);
    expect(messageFor({ target: "estado", targetValue: "moroso" }, sub)).toBe(false);
    expect(messageFor({ target: "estado", targetValue: "moroso" }, { ...sub, overdue: true })).toBe(true);
    expect(messageFor({ target: "estado", targetValue: "corte" }, { ...sub, state: "corte" as const, overdue: true })).toBe(true);
  });
  it("is on inside its dates and hours, over midnight too", () => {
    const at = (h: number, m = 0) => new Date(2026, 11, 17, h, m);
    const night = { active: true, kind: "banner" as const, from: "22:00", to: "06:00" };
    expect(messageLive(night, at(23))).toBe(true);
    expect(messageLive(night, at(5, 59))).toBe(true);
    expect(messageLive(night, at(12))).toBe(false);
    expect(messageLive({ ...night, active: false }, at(23))).toBe(false);
    const ev = { active: true, kind: "evento" as const, eventAt: at(20).getTime() / 1000 };
    expect(messageLive(ev, at(20, 30))).toBe(true);
    expect(messageLive(ev, at(21, 1))).toBe(false);
    expect(messageLive({ active: true, kind: "anuncio" as const, ends: at(10).getTime() / 1000 }, at(11))).toBe(false);
  });
});

describe("quality of the TVs", () => {
  const base = { downMbps: 50, rttMs: 8, jitterMs: 5, at: 1000 };
  it("says what is wrong and what to do", () => {
    expect(netIssues(base)).toEqual([]);
    expect(netAdvice(base, false)).toBe("none");
    const shaky = { ...base, jitterMs: 60, stalls: 12, watchedMin: 60 };
    expect(netIssues(shaky)).toEqual(["stalls", "shaky"]);
    expect(netAdvice(shaky, true)).toBe("radio");
    expect(netAdvice(shaky, false)).toBe("wifi");
    expect(netAdvice({ ...shaky, rttMs: 40 }, false)).toBe("line");
    expect(netAdvice({ ...base, downMbps: 4 }, false)).toBe("plan");
    expect(netAdvice({ ...base, openMs: 5000, opens: 3 }, false)).toBe("delivery");
  });
  it("puts the worst TVs first and skips those not enabled", () => {
    const dev = (id: number, net?: object, state = "habilitado") => ({ id, code: `C${id}`, kind: "android-tv", mode: "app", state, kids: false, tests: {}, created: 0, net }) as never;
    const rows = qualityRows([dev(1, base), dev(2), dev(3, { ...base, stalls: 30, watchedMin: 60 }), dev(4, { ...base, jitterMs: 40 }), dev(5, base, "pendiente")], 1000 + 3600);
    expect(rows.map((r) => r.device.id)).toEqual([3, 4, 1, 2]);
    expect(rows.map((r) => r.quality)).toEqual(["bad", "fair", "good", "none"]);
    expect(qualityRows([dev(1, base)], 1000 + 2 * 86_400)[0]!.stale).toBe(true);
  });
});

describe("app versions on the TVs", () => {
  const dev = (kind: string, appVersion?: string) => ({ id: 1, kind, appVersion }) as unknown as IptvDevice;
  it("count the Android TVs per version and those not on the offered one", () => {
    const devices = [dev("android_tv", "0.6.0"), dev("android_tv", "0.5.0"), dev("fire_tv", "0.6.0"), dev("navegador", "web-1"), dev("android_tv")];
    const release = { package: "com.nodo.tv", versionCode: 7, versionName: "0.6.0", size: 1, sha256: "", uploaded: 0 };
    expect(appVersions(devices, release)).toEqual({ versions: [["0.6.0", 2], ["0.5.0", 1]], behind: 1 });
    expect(appVersions(devices, null).behind).toBe(0);
    expect(appVersions([dev("android_tv", "0.10.0"), dev("android_tv", "0.9.0")], null).versions.map((v) => v[0])).toEqual(["0.10.0", "0.9.0"]);
  });
});

describe("migration review", () => {
  const similar: IptvReviewStream = { id: "10", name: "MX: Canal Once", service: "once", why: "similar", score: 88 };
  const none: IptvReviewStream = { id: "11", name: "Otro" };
  const rows = [similar, none];
  it("takes the reported service unless the operator chose another or left it out", () => {
    expect(reviewChoice(similar, {})).toBe("once");
    expect(reviewChoice(similar, { "10": "-" })).toBe("-");
    expect(reviewChoice(none, { "11": "tele" })).toBe("tele");
    expect(reviewChoice(none, {})).toBe("");
  });
  it("counts exact matches and every row's choice as taken, but not what a row gave up", () => {
    const matches = { "1": "noticias", "10": "once" };
    expect([...takenServices(rows, matches, {})].sort()).toEqual(["noticias", "once"]);
    expect([...takenServices(rows, matches, { "10": "-", "11": "once" })].sort()).toEqual(["noticias", "once"]);
    expect([...takenServices(rows, matches, { "10": "tele" })].sort()).toEqual(["noticias", "tele"]);
  });
});

describe("iptv catalog file", () => {
  const counts = (n = 0) => ({ created: n, updated: 0, unchanged: 3, skipped: 1, removed: 0 });
  const report = (o: Partial<CatalogReport> = {}): CatalogReport => ({
    dryRun: true, mode: "merge", categories: counts(), channels: counts(), bouquets: counts(), packages: counts(), logos: counts(), radios: counts(),
    matched: [], missing: [], warnings: [], ...o,
  });

  it("counts only what would change", () => {
    expect(catalogChanges(report())).toBe(0);
    expect(catalogChanges(report({ logos: { created: 2, updated: 1, unchanged: 0, skipped: 4, removed: 3 } }))).toBe(6);
  });

  it("asks the node with the chosen mode, and confirms a replace only when applying", async () => {
    const calls: string[] = [];
    const client = { request: async (method: string, path: string) => { calls.push(`${method} ${path}`); return report(); } } as unknown as AgentClient;
    const api = iptvApi(client);
    await api.exportCatalog();
    await api.importCatalog({}, { replace: true, dryRun: true, byName: true, packages: true });
    await api.importCatalog({}, { replace: true, dryRun: false, byName: false, packages: false });
    await api.importCatalog({}, { replace: false, dryRun: false, byName: true, packages: true });
    expect(calls).toEqual([
      "GET /api/v1/iptv/catalog/export",
      "POST /api/v1/iptv/catalog/import?mode=replace&dryRun=1&byName=1&packages=1",
      "POST /api/v1/iptv/catalog/import?mode=replace&dryRun=0&byName=0&packages=0&confirm=1",
      "POST /api/v1/iptv/catalog/import?mode=merge&dryRun=0&byName=1&packages=1",
    ]);
  });
});
