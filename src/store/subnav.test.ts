import { describe, expect, it } from "vitest";
import { hashWithSection, pageOfHash, sectionOfHash } from "./subnav";

describe("page and section in the address", () => {
  it("the page leaves the section out, so moving between parts keeps the page mounted", () => {
    expect(pageOfHash("#/play?s=users")).toBe("#/play");
    expect(pageOfHash("#/play?s=general")).toBe(pageOfHash("#/play?s=users"));
    expect(pageOfHash("#/iptv/settings?s=argos")).toBe("#/iptv/settings");
    expect(pageOfHash("#/iptv/devices")).not.toBe(pageOfHash("#/iptv/subscribers"));
    expect(pageOfHash("")).toBe("#/");
  });

  it("a section is read from the address and written back on the same page", () => {
    expect(sectionOfHash("#/settings?s=security")).toBe("security");
    expect(sectionOfHash("#/settings")).toBe("");
    expect(hashWithSection("#/settings?s=security", "tunnels")).toBe("#/settings?s=tunnels");
    expect(hashWithSection("", "general")).toBe("#/?s=general");
  });
});
