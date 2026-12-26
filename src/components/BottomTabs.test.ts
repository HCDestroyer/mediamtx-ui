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
    expect(more).toContain("collections");
    expect(more).toContain("connections");
    expect(more).not.toContain("home");
  });

  it("fill the tabs with technical pages on an edition without IPTV", () => {
    const site = filterNav(NAV_ITEMS, ["multicast"], true);
    expect(tabItems(site).map((i) => i.key)).toEqual(["home", "services", "channels", "multicast"]);
    expect(site.map((i) => i.key)).not.toContain("subscribers");
  });

  it("keep the restreams in a group of their own, behind «Más», only where the server has them", () => {
    const tv = filterNav(NAV_ITEMS, ["iptv", "restream"], false);
    const keys = ["restream", "restreamReceive", "restreamDestinations", "restreamStats"];
    expect(tv.filter((i) => i.group === "restream").map((i) => i.key)).toEqual(keys);
    expect(tabItems(tv).map((i) => i.key)).toEqual(["home", "subscribers", "devices", "lineup"]);
    expect(filterNav(NAV_ITEMS, null, true).map((i) => i.key)).not.toContain("restream");
    // One permission opens its pages.
    const limited = (areas: Record<string, string>) => filterNav(NAV_ITEMS, ["iptv", "restream"], false, navLimit("custom:x", areas)).map((i) => i.key);
    expect(limited({ restream: "write" })).toEqual(["home", ...keys.filter((k) => k !== "restreamReceive")]);
    // What is received is a channel: it takes the permission of the channels too.
    expect(limited({ restream: "write", services: "write" })).toEqual(expect.arrayContaining(keys));
  });

  it("show only the service and the server's own pages on the «Servicio» edition", () => {
    const svc = filterNav(NAV_ITEMS, ["service"], true);
    const keys = svc.map((i) => i.key);
    expect(tabItems(svc).map((i) => i.key)).toEqual(["home", "svcCatalog", "svcLicenses", "svcNodos"]);
    expect(keys).toEqual(expect.arrayContaining(["svcUsage", "svcSettings", "users", "system", "audit", "settings"]));
    for (const k of ["services", "channels", "play", "connections", "config", "binaries", "subscribers"]) expect(keys).not.toContain(k);
    // Only administrators run the business; and a Nodo, old or new, never shows it.
    expect(filterNav(NAV_ITEMS, ["service"], false).map((i) => i.key)).not.toContain("svcLicenses");
    expect(filterNav(NAV_ITEMS, null, true).map((i) => i.key)).not.toContain("svcCatalog");
    expect(filterNav(NAV_ITEMS, ["iptv"], true).map((i) => i.key)).not.toContain("svcCatalog");
  });

  it("show the website pages next to the service, only to administrators", () => {
    const svc = filterNav(NAV_ITEMS, ["service", "landing"], true);
    const keys = svc.map((i) => i.key);
    expect(keys).toEqual(expect.arrayContaining(["siteContent", "sitePlans", "siteDownloads", "siteLeads", "siteOrders", "siteSettings"]));
    // The service keeps its four tabs; the website waits behind "Más".
    expect(tabItems(svc).map((i) => i.key)).toEqual(["home", "svcCatalog", "svcLicenses", "svcNodos"]);
    expect(moreGroups(svc).flatMap((g) => g.items.map((i) => i.key))).toContain("siteLeads");
    expect(filterNav(NAV_ITEMS, ["service", "landing"], false).map((i) => i.key)).not.toContain("siteContent");
    // A Nodo without the module, or older than editions, never shows them.
    for (const modules of [null, ["service"], ["iptv"]]) expect(filterNav(NAV_ITEMS, modules, true).map((i) => i.key)).not.toContain("siteOrders");
  });

  it("give the radio a group of its own beside the TV, and only its switch while it is off", () => {
    const tv = ["gateway", "iptv", "multicast", "radio"];
    const on = filterNav(NAV_ITEMS, tv, true);
    const off = filterNav(NAV_ITEMS, tv, true, undefined, null, ["radio"]);
    const plain = filterNav(NAV_ITEMS, ["gateway", "iptv", "multicast"], true);
    expect(on.filter((i) => i.group === "radio").map((i) => i.key)).toEqual(["radioStations", "radioAudience", "radioSettings"]);
    expect(off.find((i) => i.key === "radioSettings")?.group).toBe("admin");
    // The licenses of both are one page, and only for administrators; the service, which gives them, has its own.
    for (const m of [tv, ["iptv"], ["radio"]]) expect(filterNav(NAV_ITEMS, m, true).filter((i) => i.key === "licenses")).toHaveLength(1);
    expect(filterNav(NAV_ITEMS, tv, false).map((i) => i.key)).not.toContain("licenses");
    expect(filterNav(NAV_ITEMS, ["service", "landing"], true).map((i) => i.key)).not.toContain("licenses");
    expect(on.map((i) => i.key)).toEqual(expect.arrayContaining(["services", "channels", "play", "subscribers", "radioSettings"]));
    // Two entries of one menu never have the same name.
    expect(new Set(on.map((i) => i.label)).size).toBe(on.length);
    // The phone keeps the TV's tabs, and a radio that is off adds only the page that turns it on.
    expect(tabItems(on).map((i) => i.key)).toEqual(tabItems(plain).map((i) => i.key));
    expect(off.filter((i) => i.module === "radio").map((i) => i.key)).toEqual(["radioSettings"]);
    expect(filterNav(NAV_ITEMS, tv, false, undefined, null, ["radio"]).filter((i) => i.module === "radio")).toEqual([]);
    // One permission of a custom role opens the stations and their listeners; without it there are none.
    const keysFor = (areas: Record<string, "read" | "write">) => filterNav(NAV_ITEMS, tv, false, navLimit("custom:x", areas)).filter((i) => i.module === "radio").map((i) => i.key);
    expect(keysFor({ radioStations: "read" })).toEqual(["radioStations", "radioAudience"]);
    expect(keysFor({ subscribers: "write" })).toEqual([]);
  });

  it("show the stations and the server's own pages on the «Radio» edition", () => {
    const radio = filterNav(NAV_ITEMS, ["radio"], true);
    const keys = radio.map((i) => i.key);
    expect(tabItems(radio)[0]?.key).toBe("home");
    expect(keys).toEqual(expect.arrayContaining(["radioStations", "radioAudience", "radioSettings", "users", "system", "audit", "settings"]));
    for (const k of ["services", "channels", "play", "connections", "config", "binaries", "subscribers", "svcCatalog"]) expect(keys).not.toContain(k);
    // Operators run the stations; only administrators move the radio port. A Nodo without the module never shows them.
    expect(filterNav(NAV_ITEMS, ["radio"], false).map((i) => i.key)).toContain("radioStations");
    expect(filterNav(NAV_ITEMS, ["radio"], false).map((i) => i.key)).not.toContain("radioSettings");
    expect(filterNav(NAV_ITEMS, null, true).map((i) => i.key)).not.toContain("radioStations");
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

  it("group Más like the sidebar: the rest of the day, signals, monitoring, administration, advanced", () => {
    const all = filterNav(NAV_ITEMS, null, true);
    const titles = moreGroups(all).map((g) => g.title);
    expect(titles).toEqual(["Día a día", "Señales", "Monitoreo", "Administración", "Avanzado"]);
    expect(moreGroups(all)[0]?.items.map((i) => i.key)).toEqual(["resellers", "collections", "messages"]);
    expect(moreGroups(all).find((g) => g.title === "Avanzado")?.items.map((i) => i.key)).toEqual(["config", "binaries"]);
  });

  it("give a reseller nothing to move between: one page, no Más", () => {
    const reseller = filterNav(NAV_ITEMS, null, false, navLimit("reseller"));
    expect(tabItems(reseller).map((i) => i.key)).toEqual(["home"]);
    expect(moreGroups(reseller)).toEqual([]);
  });

  it("show the front desk only its own work: subscribers, billing, their TVs and who is watching", () => {
    const support = filterNav(NAV_ITEMS, null, false, navLimit("support"));
    expect(support.map((i) => i.key)).toEqual(["home", "subscribers", "collections", "devices", "connections", "quality"]);
    expect(tabItems(support).map((i) => i.key)).toEqual(["home", "subscribers", "devices", "connections"]);
    expect(moreGroups(support).flatMap((g) => g.items.map((i) => i.key))).toEqual(["collections", "quality"]);
  });

  it("show the technician the TVs and the signal side, never the subscribers or billing", () => {
    const tech = filterNav(NAV_ITEMS, ["iptv", "multicast"], false, navLimit("tech"));
    expect(tech.map((i) => i.key)).toEqual(["home", "devices", "services", "channels", "multicast", "connections", "quality"]);
    expect(navLimit("operator")).toBeUndefined();
  });

  it("give each part of IPTV its own screen; only the catalog keeps tabs", () => {
    expect(["subscribers", "anything"].map(areaOf)).toEqual(["subscribers", "subscribers"]);
    expect(["devices", "messages", "quality", "audience", "collections", "import"].map(areaOf))
      .toEqual(["devices", "messages", "quality", "audience", "collections", "import"]);
    expect(areaOf("settings")).toBe("iptvSettings");
    expect(["channels", "packages", "bouquets", "categories"].map(areaOf)).toEqual(Array(4).fill("lineup"));
  });

  it("open Canales y paquetes with its parts as a submenu", () => {
    const lineup = NAV_ITEMS.find((i) => i.key === "lineup");
    expect(lineup?.sub?.map((s) => s.tab)).toEqual(["channels", "categories", "bouquets", "packages", "radios", "logos"]);
    expect(lineup?.sub?.every((s) => areaOf(s.tab) === "lineup")).toBe(true);
  });
});

describe("custom roles in the menu", () => {
  it("shows the start page and only the areas the role opens", () => {
    const only = navLimit("custom:cobranza", { subscribers: "write", collections: "read", audit: "none" });
    expect([...(only ?? [])].sort()).toEqual(["collections", "home", "subscribers"]);
    const keys = filterNav(NAV_ITEMS, null, false, only).map((i) => i.key);
    expect(keys).toContain("subscribers");
    expect(keys).not.toContain("services");
    expect(keys).not.toContain("users");
  });
});
