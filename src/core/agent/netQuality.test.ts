import { describe, expect, it } from "vitest";
import { netQuality } from "./iptv";

describe("netQuality", () => {
  const ok = { downMbps: 90, rttMs: 4, jitterMs: 2, openMs: 1200, opens: 5, stalls: 0, watchedMin: 120, at: 1 };
  it("calls a fast, steady link without stops good", () => {
    expect(netQuality(ok)).toBe("good");
  });
  it("calls it fair when the picture stopped now and then or the link is middling", () => {
    expect(netQuality({ ...ok, stalls: 3 })).toBe("fair");
    expect(netQuality({ ...ok, downMbps: 12 })).toBe("fair");
    expect(netQuality({ ...ok, recoveries: 1 })).toBe("fair");
  });
  it("calls it bad when the picture stops often, the link is slow or shaky, or channels open slowly", () => {
    expect(netQuality({ ...ok, stalls: 20 })).toBe("bad");
    expect(netQuality({ ...ok, downMbps: 4 })).toBe("bad");
    expect(netQuality({ ...ok, jitterMs: 120 })).toBe("bad");
    expect(netQuality({ ...ok, openMs: 8000 })).toBe("bad");
  });
  it("does not judge a few minutes harshly: stops count per hour, at least one hour", () => {
    expect(netQuality({ ...ok, watchedMin: 5, stalls: 1 })).toBe("good");
  });
});
