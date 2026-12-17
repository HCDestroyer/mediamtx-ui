import { describe, expect, it } from "vitest";
import { bpsLabel, chartRange, lastValue, niceCeil, nodeSeries, seriesPath } from "./nodeMetrics";

const box = { width: 100, height: 50 };

describe("seriesPath", () => {
  it("maps time to x and value to y inside the box", () => {
    expect(seriesPath([0, 50, 100], [0, 50, 100], box, [0, 100], 100)).toBe("M0.0,50.0L50.0,25.0L100.0,0.0");
  });

  it("breaks the line at missing values and at long gaps", () => {
    expect(seriesPath([0, 10, 20, 30], [10, undefined, 10, 10], box, [0, 30], 10)).toBe("M0.0,0.0l0.1,0M66.7,0.0L100.0,0.0");
    expect(seriesPath([0, 10, 100], [5, 5, 5], box, [0, 100], 10, 25)).toBe("M0.0,25.0L10.0,25.0M100.0,25.0l0.1,0");
  });

  it("clamps values outside the axis and survives an empty or flat input", () => {
    expect(seriesPath([0, 10], [-5, 500], box, [0, 10], 100)).toBe("M0.0,50.0L100.0,0.0");
    expect(seriesPath([], [], box, [0, 10], 100)).toBe("");
    expect(seriesPath([5], [1], box, [5, 5], 0)).toBe("M0.0,0.0l0.1,0");
  });
});

describe("axis and labels", () => {
  it("rounds the top of the axis to 1, 2 or 5 × 10ⁿ", () => {
    expect(niceCeil(0)).toBe(1);
    expect(niceCeil(7)).toBe(10);
    expect(niceCeil(1.5)).toBe(2);
    expect(niceCeil(180e6)).toBe(200e6);
    expect(niceCeil(4.2e8)).toBe(5e8);
    expect(niceCeil(1000)).toBe(1000);
  });

  it("writes rates in the shortest unit", () => {
    expect(bpsLabel(0)).toBe("0 bps");
    expect(bpsLabel(850_000)).toBe("850 kbps");
    expect(bpsLabel(12_340_000)).toBe("12.3 Mbps");
    expect(bpsLabel(1_200_000_000)).toBe("1.2 Gbps");
  });

  it("finds the last known value", () => {
    expect(lastValue([1, 2, undefined])).toBe(2);
    expect(lastValue([undefined])).toBeUndefined();
  });
});

describe("nodeSeries", () => {
  it("prefers the node's own interfaces", () => {
    const s = nodeSeries({ points: [{ t: 1, cpu: 10, mem: 20, rxBps: 5, txBps: 6, tunRxBps: 1, tunTxBps: 2 }] });
    expect(s).toMatchObject({ net: "host", hasHost: true, rx: [5], tx: [6], cpu: [10], mem: [20], times: [1] });
  });

  it("falls back to the tunnel traffic when the node does not report (MikroTik, older agent)", () => {
    const s = nodeSeries({ points: [{ t: 1, tunRxBps: 1, tunTxBps: 2 }, { t: 2 }] });
    expect(s).toMatchObject({ net: "tunnel", hasHost: false, rx: [1, undefined], tx: [2, undefined], cpu: [undefined, undefined] });
  });

  it("says when there is nothing at all", () => {
    expect(nodeSeries({ points: [] })).toMatchObject({ net: "none", hasHost: false, times: [] });
  });
});

describe("chartRange", () => {
  it("ends at the newest point of any node", () => {
    expect(chartRange([{ points: [{ t: 100 }] }, { points: [{ t: 900 }] }], 600, 5000)).toEqual([300, 900]);
  });
  it("ends now when there are no points", () => {
    expect(chartRange([{ points: [] }], 600, 5000)).toEqual([4400, 5000]);
  });
});
