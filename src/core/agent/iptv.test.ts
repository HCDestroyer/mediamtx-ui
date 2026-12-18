import { describe, expect, it } from "vitest";
import { USERNAME_RE, byRoom, groupsCsv, canDeliver, defaultDelivery, isOnline, fromDateInput, normalizeCode, generatePassword, move, playerUrls, statusOf, suggestUsername, toDateInput, validPassword, messageFor, messageLive } from "./iptv";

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
