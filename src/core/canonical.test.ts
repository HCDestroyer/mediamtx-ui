import { describe, expect, it } from "vitest";
import { canonical, sameSettings } from "./canonical";

describe("sameSettings", () => {
  it("ignores the order of keys", () => {
    expect(sameSettings({ a: 1, b: { c: 2, d: 3 } }, { b: { d: 3, c: 2 }, a: 1 })).toBe(true);
  });
  it("treats empty and absent alike", () => {
    expect(sameSettings({ name: "", list: [], sub: {}, x: undefined, y: null }, {})).toBe(true);
  });
  it("sees a real change", () => {
    expect(sameSettings({ listen: ":8080" }, { listen: ":8081" })).toBe(false);
    expect(sameSettings({ nets: ["10.0.0.0/8"] }, { nets: [] })).toBe(false);
    expect(sameSettings({ on: false }, {})).toBe(false);
  });
  it("keeps the order inside lists", () => {
    expect(canonical([2, 1])).toEqual([2, 1]);
    expect(sameSettings({ l: [1, 2] }, { l: [2, 1] })).toBe(false);
  });
});
