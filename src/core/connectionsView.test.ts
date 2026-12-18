import { describe, expect, it } from "vitest";
import type { ServiceConn } from "./agent/serviceConnections";
import {
  iptvRows, playerName,
  emptyKind, filterRows, groupRows, health, mediaRows, nextSort, nodoRows, NO_FILTERS, protosPresent, sortRows, summarize, type ConnRow,
} from "./connectionsView";
import type { Connection } from "./mediamtx/connections";

const conn = (o: Partial<Connection> & { key: string }): Connection => ({
  proto: "rtsp", id: o.key, path: "canal1", remoteAddr: "10.0.0.1:1000", user: "", created: 1000, inBytes: 0, outBytes: 0, role: "reader", ...o,
});
const svc = (o: Partial<ServiceConn> & { key: string }): ServiceConn => ({
  kind: "srt-out", serviceId: "s", serviceName: "Deportes", serviceNumber: 3, remote: "198.51.100.8:5000", since: 2000, mbps: 5, rttMs: 20, lossPct: 0.2, ...o,
});
const rates = new Map([["rtsp:a", { inMbps: 0, outMbps: 2 }]]);

describe("rows", () => {
  it("normalises MediaMTX and Nodo connections into one shape", () => {
    const rows = [...mediaRows([conn({ key: "rtsp:a", id: "a", role: "publisher" })], rates), ...nodoRows([svc({ key: "x:out0:1", kind: "srt-in" }), svc({ key: "play:1", kind: "play", bytes: 9, mbps: undefined })])];
    expect(rows.map((r) => [r.origin, r.proto, r.role])).toEqual([["mediamtx", "rtsp", "publisher"], ["nodo", "srt-in", "publisher"], ["nodo", "play", "reader"]]);
    expect(rows[0]!.outMbps).toBe(2);
    expect(rows[1]!.inMbps).toBe(5);
    expect(rows[0]!.kick).toBeDefined();
    expect(rows[1]!.kick).toBeUndefined();
    expect(rows.map((r) => r.testid)).toEqual(["conn-rtsp:a", "svc-conn-x:out0:1", "svc-conn-play:1"]);
  });
  it("never carries a stream id or a token", () => {
    const rows = nodoRows([svc({ key: "k" })]);
    expect(JSON.stringify(rows)).not.toMatch(/streamid|token|passphrase/i);
  });
});

const rows: ConnRow[] = [
  ...mediaRows([
    conn({ key: "rtsp:a", path: "canal65", remoteAddr: "192.168.1.9:1", created: 3000 }),
    conn({ key: "rtmp:b", proto: "rtmp", path: "canal65", remoteAddr: "192.168.1.10:2", role: "publisher", created: 1000, user: "marta" }),
    conn({ key: "hls:c", proto: "hls", path: "", remoteAddr: "192.168.1.2:3", created: 0 }),
  ], new Map([["rtsp:a", { inMbps: 0, outMbps: 4 }], ["rtmp:b", { inMbps: 1, outMbps: 0 }]])),
  ...nodoRows([svc({ key: "n1", lossPct: 6, rttMs: 40 }), svc({ key: "n2", serviceName: "canal65", serviceNumber: undefined, kind: "play", remote: "203.0.113.5", user: "luis", bytes: 5, mbps: undefined })]),
];

describe("filterRows", () => {
  it("filters by query over channel, address and user", () => {
    expect(filterRows(rows, { ...NO_FILTERS, query: "marta" }).map((r) => r.key)).toEqual(["rtmp:b"]);
    expect(filterRows(rows, { ...NO_FILTERS, query: "203.0.113" }).map((r) => r.key)).toEqual(["nodo:n2"]);
    expect(filterRows(rows, { ...NO_FILTERS, query: "deportes" }).map((r) => r.key)).toEqual(["nodo:n1"]);
    expect(filterRows(rows, { ...NO_FILTERS, query: "3" }).some((r) => r.key === "nodo:n1")).toBe(true); // channel number
  });
  it("filters by protocol, view and origin together", () => {
    expect(filterRows(rows, { ...NO_FILTERS, proto: "srt-out" })).toHaveLength(1);
    expect(filterRows(rows, { ...NO_FILTERS, view: "publisher" }).map((r) => r.key)).toEqual(["rtmp:b"]);
    expect(filterRows(rows, { ...NO_FILTERS, view: "reader" })).toHaveLength(4);
    expect(filterRows(rows, { ...NO_FILTERS, origin: "nodo" })).toHaveLength(2);
    expect(filterRows(rows, { ...NO_FILTERS, origin: "mediamtx", view: "publisher", proto: "hls" })).toHaveLength(0);
  });
  it("the issues view keeps only the connections with poor quality, of any role", () => {
    expect(filterRows(rows, { ...NO_FILTERS, view: "issues" }).map((r) => r.key)).toEqual(["nodo:n1"]);
    expect(filterRows(rows, { ...NO_FILTERS, view: "issues", origin: "mediamtx" })).toHaveLength(0);
  });
});

describe("summarize", () => {
  it("counts roles, issues, rates, protocols and origins over the whole list", () => {
    const s = summarize(rows);
    expect([s.total, s.publishers, s.readers, s.issues]).toEqual([5, 1, 4, 1]);
    expect(s.inMbps).toBe(1);
    expect(s.outMbps).toBe(9); // 4 from RTSP + 5 from the SRT output
    expect([...s.byProto]).toEqual([["rtsp", 1], ["rtmp", 1], ["hls", 1], ["srt-out", 1], ["play", 1]]);
    expect(s.byOrigin).toEqual({ mediamtx: 3, nodo: 2, iptv: 0 });
  });
  it("is all zeros for an empty list", () => {
    const s = summarize([]);
    expect([s.total, s.issues, s.inMbps, s.outMbps, s.byProto.size]).toEqual([0, 0, 0, 0, 0]);
  });
});

describe("sorting", () => {
  it("cycles ascending, descending, none", () => {
    const a = nextSort(null, "time");
    expect(a).toEqual({ key: "time", dir: "asc" });
    expect(nextSort(a, "time")).toEqual({ key: "time", dir: "desc" });
    expect(nextSort({ key: "time", dir: "desc" }, "time")).toBeNull();
    expect(nextSort(a, "rate")).toEqual({ key: "rate", dir: "asc" });
  });
  it("sorts by rate, address and time with unknown start times last", () => {
    expect(sortRows(rows, { key: "rate", dir: "desc" })[0]!.key).toBe("nodo:n1");
    expect(sortRows(rows, { key: "address", dir: "asc" }).map((r) => r.address)[0]).toBe("192.168.1.2:3");
    const byTime = sortRows(rows, { key: "time", dir: "asc" }).map((r) => r.key);
    expect(byTime[0]).toBe("rtmp:b");
    expect(byTime[byTime.length - 1]).toBe("hls:c");
    expect(sortRows(rows, { key: "time", dir: "desc" }).map((r) => r.key).at(-1)).toBe("hls:c");
  });
  it("is stable and does not mutate its input", () => {
    const copy = [...rows];
    expect(sortRows(rows, null).map((r) => r.key)).toEqual(sortRows([...rows].reverse(), null).map((r) => r.key));
    expect(rows).toEqual(copy);
  });
});

describe("groupRows", () => {
  const groups = groupRows(rows, null);
  it("joins a route and a channel of the same name, numbered channels first", () => {
    expect(groups.map((g) => g.name)).toEqual(["Deportes", "", "canal65"]);
    expect(groups.find((g) => g.name === "canal65")!.rows).toHaveLength(3);
  });
  it("totals rates and reports the worst SRT quality", () => {
    const g = groups.find((x) => x.name === "canal65")!;
    expect(g.inMbps).toBe(1);
    expect(g.outMbps).toBe(4);
    const d = groups.find((x) => x.name === "Deportes")!;
    expect(d.worstLossPct).toBe(6);
    expect(d.health).toBe("bad");
    expect(g.health).toBe("ok");
  });
});

describe("health", () => {
  it("raises warnings with loss and round trip", () => {
    expect(health({})).toBe("ok");
    expect(health({ lossPct: 1.5 })).toBe("warn");
    expect(health({ rttMs: 200 })).toBe("warn");
    expect(health({ lossPct: 7 })).toBe("bad");
  });
});

describe("emptyKind", () => {
  it("is loading only while nothing is known", () => {
    expect(emptyKind({ settled: false, total: 0, shown: 0 })).toBe("loading");
    expect(emptyKind({ settled: false, total: 2, shown: 2 })).toBeNull();
  });
  it("says 'none' only when every source answered empty", () => {
    expect(emptyKind({ settled: true, total: 0, shown: 0 })).toBe("none");
  });
  it("never says empty while the channels list has rows although MediaMTX has none", () => {
    const all = [...mediaRows([], new Map()), ...nodoRows([svc({ key: "k" })])];
    expect(emptyKind({ settled: true, total: all.length, shown: all.length })).toBeNull();
  });
  it("says 'no-match' when the filters hide everything", () => {
    expect(emptyKind({ settled: true, total: 3, shown: 0 })).toBe("no-match");
  });
});

describe("protosPresent", () => {
  it("keeps the fixed order and only what exists", () => {
    expect(protosPresent(rows, ["rtsp", "rtmp", "hls", "srt-in", "srt-out", "play"])).toEqual(["rtsp", "rtmp", "hls", "srt-out", "play"]);
  });
});

describe("iptvRows", () => {
  it("turns each subscriber watching into a reader of its channel that can be cut", () => {
    const rows = iptvRows(
      [{ subscriberId: 7, username: "ana", channel: "ch03", ip: "10.0.0.9", kind: "hls", since: 1_700_000_000 }],
      (id) => ({ name: id === "ch03" ? "Canal 3" : id, number: 3 }),
    );
    expect(rows).toHaveLength(1);
    expect(rows[0]).toMatchObject({ origin: "iptv", proto: "iptv-hls", role: "reader", group: "Canal 3", groupNumber: 3, user: "ana",
      address: "10.0.0.9", since: 1_700_000_000_000, kickSubscriber: { id: 7, name: "ana" } });
    expect(summarize(rows).byOrigin.iptv).toBe(1);
  });
});

describe("playerName", () => {
  it("keeps the player and its version", () => {
    expect(playerName("IPTVSmartersPlayer/3.1 (Linux; Android 9)")).toBe("IPTVSmartersPlayer/3.1");
    expect(playerName("VLC/3.0.20 LibVLC/3.0.20")).toBe("VLC/3.0.20 LibVLC/3.0.20");
    expect(playerName("x".repeat(60))).toHaveLength(40);
  });
});
