import { describe, expect, it } from "vitest";
import { collectRejections, collectServiceConnections, remoteHost } from "./serviceConnections";
import type { AgentView } from "./types";

const link = (remote: string) => ({ peers: 1, rttMs: 5, mbps: 6, lost: 0, retransmitted: 0, dropped: 0, lossPct: 0, conns: [{ remote, since: 100, mbps: 6, rttMs: 5, lossPct: 0.5 }] });
const view = (id: string, name: string, number: number): AgentView =>
  ({
    service: { id, name, number, enabled: true, inputs: [], backup: { mode: "auto" }, profile: {}, outputs: [] },
    status: { state: "running", activeInput: 0, uptimeSec: 1, outKbps: 0, pmtVersion: 0, mapping: [], events: [], inputs: [{ index: 0, url: "srt://x", up: true, active: true, kbps: 1, ccErrors: 0, link: link("10.0.0.1:5000") }], outputs: [{ index: 0, url: "srt://:9000", up: true, dropped: 0, link: link("10.0.0.9:6000") }] },
  }) as unknown as AgentView;

describe("collectServiceConnections", () => {
  it("lists SRT peers and Play viewers by channel number", () => {
    const list = collectServiceConnections([view("b", "B", 2), view("a", "A", 1)], [{ id: 7, service: "a", ip: "1.2.3.4", user: "ana", since: 50, bytes: 9 }]);
    expect(list.map((c) => [c.serviceName, c.kind, c.remote])).toEqual([
      ["A", "play", "1.2.3.4"], ["A", "srt-in", "10.0.0.1:5000"], ["A", "srt-out", "10.0.0.9:6000"],
      ["B", "srt-in", "10.0.0.1:5000"], ["B", "srt-out", "10.0.0.9:6000"],
    ]);
    expect(list[1]!.since).toBe(100_000);
    expect(list[0]!.user).toBe("ana");
  });
  it("keeps viewers of a service that is gone", () => {
    expect(collectServiceConnections([], [{ id: 1, service: "x", ip: "9.9.9.9", since: 1, bytes: 0 }])[0]!.serviceName).toBe("x");
  });
});

describe("remoteHost", () => {
  it("strips the port", () => {
    expect(remoteHost("10.0.0.1:5000")).toBe("10.0.0.1");
    expect(remoteHost("[::1]:5000")).toBe("::1");
    expect(remoteHost("1.2.3.4")).toBe("1.2.3.4");
  });
});

describe("collectRejections", () => {
  it("lists refused attempts newest first", () => {
    const a = view("a", "A", 1);
    a.status.inputs[0]!.link = { ...link("x:1"), rejected: [{ host: "6.6.6.6", reason: "bad-passphrase", count: 3, last: 10 }] };
    a.status.outputs[0]!.link = { ...link("x:2"), rejected: [{ host: "7.7.7.7", reason: "streamid", count: 1, last: 20 }] };
    expect(collectRejections([a, view("b", "B", 2)]).map((r) => [r.host, r.count])).toEqual([["7.7.7.7", 1], ["6.6.6.6", 3]]);
  });
});
