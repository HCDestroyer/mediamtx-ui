import { describe, expect, it } from "vitest";
import { toAdapter } from "./SatellitePage";

const base = {
  id: " hispasat ", name: "", adapter: "1", frontend: "0", system: "dvbs2", freq: "11880", pol: "H", symbolRate: "27500",
  modulation: "auto", fec: "auto", rolloff: "auto", pilot: "auto", inversion: "auto", streamId: "",
  lnb: "universal", lof1: "", lof2: "", slof: "", diseqc: "0", toneBurst: "",
};

describe("toAdapter", () => {
  it("builds a universal LNB receiver without optional fields", () => {
    const a = toAdapter(base);
    expect(a.id).toBe("hispasat");
    expect(a.adapter).toBe(1);
    expect(a.tune.freqMhz).toBe(11880);
    expect(a.tune.lnb).toEqual({ type: "universal" });
    expect(a.tune.diseqc).toEqual({});
    expect(a.tune.streamId).toBeUndefined();
    expect("name" in a).toBe(false);
  });
  it("keeps stream 0, a custom LNB and DiSEqC", () => {
    const a = toAdapter({ ...base, streamId: "0", lnb: "custom", lof1: "5150", lof2: "5750", slof: "3000", diseqc: "2", toneBurst: "b" });
    expect(a.tune.streamId).toBe(0);
    expect(a.tune.lnb).toEqual({ type: "custom", lof1: 5150, lof2: 5750, slof: 3000 });
    expect(a.tune.diseqc).toEqual({ port: 2, toneBurst: "b" });
  });
});
