import { describe, expect, it } from "vitest";
import { moreGroups } from "./BottomTabs";
import { NAV_ITEMS } from "./Sidebar";

describe("bottom tabs on mobile", () => {
  it("keep four tabs and put every other page behind Más", () => {
    expect(NAV_ITEMS.filter((i) => i.mobile !== false).map((i) => i.route)).toEqual(["channels", "connections", "services", "settings"]);
    const groups = moreGroups(NAV_ITEMS);
    const routes = groups.flatMap((g) => g.items.map((i) => i.route));
    expect(routes.sort()).toEqual(["audit", "binaries", "config", "iptv", "multicast", "play", "satellite", "servers", "softcam", "system", "users"]);
  });

  it("reach every page either from a tab or from Más", () => {
    const more = moreGroups(NAV_ITEMS).flatMap((g) => g.items);
    for (const item of NAV_ITEMS) {
      expect(item.mobile !== false || more.includes(item)).toBe(true);
    }
  });

  it("leaves out what the person cannot open, and empty groups", () => {
    const operator = NAV_ITEMS.filter((i) => i.route !== "users" && i.route !== "softcam");
    const routes = moreGroups(operator).flatMap((g) => g.items.map((i) => i.route));
    expect(routes).not.toContain("users");
    expect(routes).not.toContain("softcam");
    const onlyOperation = moreGroups(NAV_ITEMS.filter((i) => i.route === "system"));
    expect(onlyOperation).toHaveLength(1);
    expect(onlyOperation[0]!.items.map((i) => i.route)).toEqual(["system"]);
  });
});
