import { describe, expect, it } from "vitest";
import { backCloses } from "./back";

describe("the app's Back button in the booth", () => {
  it("closes what is on top, one at a time", () => {
    const first = backCloses(["form", "list"], null);
    expect(first).toEqual({ top: "list", layers: 2 });
    const second = backCloses(["form"], first);
    expect(second).toEqual({ top: "form", layers: 1 });
    expect(backCloses([], second)).toBeNull();
  });
  it("does not hold the person behind a window that does not close", () => {
    const tried = backCloses(["stuck"], null);
    expect(backCloses(["stuck"], tried)).toBeNull();
  });
  it("tries again when something changed", () => {
    expect(backCloses(["form"], { top: "form", layers: 2 })).toEqual({ top: "form", layers: 1 });
  });
});
