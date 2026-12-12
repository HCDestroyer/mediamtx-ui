import { describe, expect, it } from "vitest";
import { hasProblem, matches } from "./servicesView";
import type { AgentView } from "./types";

function view(over: Partial<AgentView["status"]> = {}, enabled = true, name = "Deportes", number?: number): AgentView {
  return {
    service: { id: "d", name, enabled, number, inputs: [{ url: "udp://239.1.1.1:1234" }], outputs: [], profile: {} } as unknown as AgentView["service"],
    status: {
      state: "running", activeInput: 0, uptimeSec: 5, outKbps: 100, pmtVersion: 0, mapping: [], events: [], viewers: 0,
      inputs: [{ index: 0, url: "udp://239.1.1.1:1234", up: true, active: true, kbps: 100, ccErrors: 0, lastDataMs: 5 }],
      outputs: [{ index: 0, url: "udp://x", up: true, dropped: 0 }],
      ...over,
    } as AgentView["status"],
  };
}

describe("hasProblem", () => {
  it("is fine when running with a live input and outputs", () => expect(hasProblem(view())).toBe(false));
  it("flags a service that should run but is stopped", () => expect(hasProblem(view({ state: "stopped" }))).toBe(true));
  it("ignores one disabled on purpose", () => expect(hasProblem(view({ state: "stopped" }, false))).toBe(false));
  it("flags no active input, a dead output or SRT loss", () => {
    expect(hasProblem(view({ activeInput: -1 }))).toBe(true);
    expect(hasProblem(view({ outputs: [{ index: 0, url: "x", up: false, dropped: 0 }] }))).toBe(true);
    const lossy = view();
    lossy.status.inputs[0]!.link = { peers: 1, rttMs: 20, mbps: 6, lost: 5, retransmitted: 5, dropped: 0, lossPct: 2 };
    expect(hasProblem(lossy)).toBe(true);
  });
});

describe("hasProblem with an event (live) input", () => {
  it("does not count an event input that has no flow yet", () => {
    const v = view({
      inputs: [
        { index: 0, url: "udp://239.1.1.1:1234", up: true, active: true, kbps: 100, ccErrors: 0, lastDataMs: 5 },
        { index: 1, url: "udp://239.1.1.2:1234", up: false, active: false, kbps: 0, ccErrors: 0, lastDataMs: -1, live: { signal: false, state: "open" } },
      ],
    });
    expect(hasProblem(v)).toBe(false);
  });
  it("still flags a service whose ordinary inputs are all down", () => {
    const v = view({
      activeInput: -1,
      inputs: [
        { index: 0, url: "udp://239.1.1.1:1234", up: false, active: false, kbps: 0, ccErrors: 0, lastDataMs: -1 },
        { index: 1, url: "udp://239.1.1.2:1234", up: false, active: false, kbps: 0, ccErrors: 0, lastDataMs: -1, live: { signal: false, state: "open" } },
      ],
    });
    expect(hasProblem(v)).toBe(true);
  });
});

describe("matches", () => {
  it("searches number, name, id and addresses", () => {
    const v = view({}, true, "Deportes HD", 101);
    expect(matches(v, "all", "101")).toBe(true);
    expect(matches(v, "all", "deportes")).toBe(true);
    expect(matches(v, "all", "239.1.1.1")).toBe(true);
    expect(matches(v, "all", "noticias")).toBe(false);
  });
  it("filters by state", () => {
    expect(matches(view(), "running", "")).toBe(true);
    expect(matches(view(), "stopped", "")).toBe(false);
    expect(matches(view({ state: "stopped" }), "problems", "")).toBe(true);
  });
});
