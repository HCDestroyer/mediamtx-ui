import { describe, expect, it } from "vitest";
import { hasModule } from "./agentInfo";

describe("hasModule", () => {
  it("shows every page while the modules are unknown or for an agent older than editions", () => {
    expect(hasModule(null, "dvb")).toBe(true);
  });
  it("hides the pages of a module the edition lacks", () => {
    expect(hasModule([], "dvb")).toBe(false);
    expect(hasModule(["descramble"], "dvb")).toBe(false);
    expect(hasModule(["descramble", "dvb"], "dvb")).toBe(true);
  });
  it("never hides a page that belongs to no module", () => {
    expect(hasModule([], undefined)).toBe(true);
  });
});
