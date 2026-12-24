import { describe, expect, it } from "vitest";
import { withoutTv } from "../core/product";
import { hasModule, moduleOn, setModuleOff, useAgentInfo } from "./agentInfo";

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

describe("a module that can be turned off", () => {
  it("is on only when the agent has it and does not list it as off", () => {
    expect(moduleOn(null, [], "radio")).toBe(false);
    expect(moduleOn(["iptv"], [], "radio")).toBe(false);
    expect(moduleOn(["iptv", "radio"], ["radio"], "radio")).toBe(false);
    expect(moduleOn(["iptv", "radio"], [], "radio")).toBe(true);
  });
  it("follows its switch at once", () => {
    setModuleOff("radio", true);
    setModuleOff("radio", true);
    expect(useAgentInfo.getState().off).toEqual(["radio"]);
    setModuleOff("radio", false);
    expect(useAgentInfo.getState().off).toEqual([]);
  });
});

describe("withoutTv", () => {
  it("is the «Radio» and «Servicio» editions, not a TV server that also carries the radio", () => {
    expect(withoutTv(["radio"])).toBe(true);
    expect(withoutTv(["service", "landing"])).toBe(true);
    expect(withoutTv(["gateway", "iptv", "multicast", "radio"])).toBe(false);
    expect(withoutTv(null)).toBe(false);
  });
});
