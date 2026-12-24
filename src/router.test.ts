import { describe, expect, it } from "vitest";
import { hrefFor, parseHash } from "./router";

describe("parseHash", () => {
  it("maps the known routes", () => {
    expect(parseHash("")).toEqual({ name: "home" });
    expect(parseHash("#/")).toEqual({ name: "home" });
    expect(parseHash("#/channels")).toEqual({ name: "channels" });
    expect(hrefFor({ name: "channels" })).toBe("#/channels");
    expect(parseHash("#/connections")).toEqual({ name: "connections" });
    expect(parseHash("#/servers")).toEqual({ name: "servers" });
    expect(parseHash("#/settings")).toEqual({ name: "settings" });
  });

  it("decodes channel names", () => {
    expect(parseHash("#/channels/canal%2063")).toEqual({ name: "channel", channel: "canal 63" });
    expect(hrefFor({ name: "channel", channel: "canal 63" })).toBe("#/channels/canal%2063");
  });

  it("opens an IPTV tab by its address", () => {
    expect(parseHash("#/iptv")).toEqual({ name: "iptv" });
    expect(parseHash("#/iptv/devices")).toEqual({ name: "iptv", tab: "devices" });
    expect(hrefFor({ name: "iptv", tab: "subscribers" })).toBe("#/iptv/subscribers");
  });

  it("opens a page of the website by its address", () => {
    expect(parseHash("#/landing")).toEqual({ name: "landing" });
    expect(parseHash("#/landing/orders")).toEqual({ name: "landing", tab: "orders" });
    expect(parseHash("#/landing/orders/x")).toEqual({ name: "not-found" });
    expect(hrefFor({ name: "landing", tab: "plans" })).toBe("#/landing/plans");
    expect(hrefFor({ name: "landing" })).toBe("#/landing");
  });

  it("falls back to not-found", () => {
    expect(parseHash("#/nope")).toEqual({ name: "not-found" });
    expect(parseHash("#/servers/extra")).toEqual({ name: "not-found" });
  });
});
