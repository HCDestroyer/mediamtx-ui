import { describe, expect, it } from "vitest";
import { moreGroups, tabItems } from "./BottomTabs";
import { areaOf, filterNav, NAV_ITEMS, navLimit } from "./Sidebar";

describe("bottom tabs on mobile", () => {
  it("put the day's work in the four tabs and every other page behind Más", () => {
    const all = filterNav(NAV_ITEMS, null, true);
    expect(tabItems(all).map((i) => i.key)).toEqual(["home", "subscribers", "devices", "lineup"]);
    const more = moreGroups(all).flatMap((g) => g.items.map((i) => i.key));
    expect(more).toContain("services");
    expect(more).toContain("settings");
    expect(more).not.toContain("home");
  });

  it("fill the tabs with technical pages on an edition without IPTV", () => {
    const site = filterNav(NAV_ITEMS, ["multicast"], true);
    expect(tabItems(site).map((i) => i.key)).toEqual(["home", "services", "channels", "multicast"]);
    expect(site.map((i) => i.key)).not.toContain("subscribers");
  });

  it("reach every page either from a tab or from Más", () => {
    const all = filterNav(NAV_ITEMS, null, true);
    const reach = [...tabItems(all), ...moreGroups(all).flatMap((g) => g.items)];
    for (const item of all) expect(reach).toContain(item);
  });

  it("leave out what the person cannot open, and empty groups", () => {
    const operator = filterNav(NAV_ITEMS, null, false);
    const keys = moreGroups(operator).flatMap((g) => g.items.map((i) => i.key));
    expect(keys).not.toContain("users");
    expect(keys).not.toContain("softcam");
  });

  it("group Más like the sidebar: signals, monitoring, administration, advanced", () => {
    const all = filterNav(NAV_ITEMS, null, true);
    const titles = moreGroups(all).map((g) => g.title);
    expect(titles).toEqual(["Señales", "Monitoreo", "Administración", "Avanzado"]);
    expect(moreGroups(all).find((g) => g.title === "Avanzado")?.items.map((i) => i.key)).toEqual(["config", "binaries"]);
  });

  it("show the front desk only its own work: subscribers and their TVs", () => {
    const support = filterNav(NAV_ITEMS, null, false, navLimit("support"));
    expect(support.map((i) => i.key)).toEqual(["home", "subscribers", "devices"]);
    expect(tabItems(support).map((i) => i.key)).toEqual(["home", "subscribers", "devices"]);
    expect(moreGroups(support)).toEqual([]);
  });

  it("show the technician the TVs and the signal side, never the subscribers or billing", () => {
    const tech = filterNav(NAV_ITEMS, ["iptv", "multicast"], false, navLimit("tech"));
    expect(tech.map((i) => i.key)).toEqual(["home", "devices", "services", "channels", "multicast"]);
    expect(navLimit("operator")).toBeUndefined();
  });

  it("split IPTV in the three areas of the menu", () => {
    expect(["subscribers", "sessions", "import", "anything"].map(areaOf)).toEqual(["subscribers", "subscribers", "subscribers", "subscribers"]);
    expect(areaOf("devices")).toBe("devices");
    expect(["channels", "packages", "bouquets", "categories", "settings"].map(areaOf)).toEqual(Array(5).fill("lineup"));
  });
});
