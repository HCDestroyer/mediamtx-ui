import { describe, expect, it } from "vitest";
import { parseHash, hrefFor } from "../../router";
import {
  byPlatform, bytesText, duration, emptyBroadcast, hintsOf, hoursByDay, rateText, sessionsSince, sizeText, splitFault, totalsOf,
  type RestreamBroadcastView, type RestreamDestination, type RestreamOutput, type RestreamSession,
} from "./restream";

const dest = (id: string, platform: string): RestreamDestination => ({ id, name: id.toUpperCase(), platform, url: "", hasKey: true, usedBy: [] });
const output = (more: Partial<RestreamOutput>): RestreamOutput => ({
  plan: { copy: true, video: { codec: "h264", width: 1920, height: 1080, fps: 25 }, audioCopy: true }, live: true, kbps: 4000, keyframe: 2, targets: ["tw"], ...more,
});
const view = (outputs: RestreamOutput[], more: Partial<RestreamBroadcastView["status"]> = {}): RestreamBroadcastView => ({
  ...emptyBroadcast(), targets: [{ id: "tw" }, { id: "yt" }], status: { state: "live", from: "main", outputs, targets: {}, ...more },
});
const dests = [dest("tw", "twitch"), dest("yt", "youtube")];
const codes = (b: RestreamBroadcastView) => hintsOf(b, dests).map((h) => h.code);

describe("restream hints", () => {
  it("say nothing when all is well, or when it is off", () => {
    expect(codes(view([output({})]))).toEqual([]);
    expect(codes(view([output({ error: "encoder" })], { state: "off" }))).toEqual([]);
  });

  it("warn of what platforms refuse, the worst first", () => {
    const b = view([output({ kbps: 9000, keyframe: 8 }), output({ targets: ["yt"], kbps: 20000, slow: true })]);
    expect(codes(b)).toEqual(["slow", "keyframe", "tooMuch"]);
    expect(hintsOf(b, dests).find((h) => h.code === "tooMuch")?.what).toEqual({ to: "TW", kbps: 9000, max: 6000 });
  });

  it("tell when an UHD channel comes down on its own, not when it was asked", () => {
    const media = { video: { codec: "hevc", width: 3840, height: 2160 }, audio: [] };
    const low = output({ plan: { copy: false, video: { codec: "h264", height: 1080 }, audioCopy: false } });
    expect(codes(view([low], { media }))).toEqual(["uhdLowered"]);
    const asked = view([low], { media });
    asked.targets = [{ id: "tw", quality: { mode: "encode", height: 1080 } }];
    expect(codes(asked)).toEqual([]);
  });

  it("remind that there is no backup", () => {
    const b = view([output({})]);
    b.backup = { source: { kind: "service", id: "" }, clip: "" };
    expect(codes(b)).toEqual(["noBackup"]);
  });
});

describe("restream statistics", () => {
  const session = (from: string, to: string, more: Partial<RestreamSession> = {}): RestreamSession => ({
    id: from, broadcast: "b", name: "b", by: "manual", from, to, backup: 5, lost: 0, switches: 0, peak: 10, points: null,
    targets: [{ dest: "yt", name: "", platform: "youtube", peak: 7, seconds: 60, bytes: 1000, retries: 1 }], ...more,
  });
  const list = [session("2026-03-01T10:00:00Z", "2026-03-01T12:00:00Z"), session("2026-03-20T10:00:00Z", "2026-03-20T11:00:00Z", { peak: 30, targets: null })];

  it("add up the sessions of a period", () => {
    const now = Date.parse("2026-03-21T00:00:00Z");
    expect(sessionsSince(list, 7, now)).toHaveLength(1);
    expect(sessionsSince(list, 0, now)).toHaveLength(2);
    expect(totalsOf(list)).toEqual({ sessions: 2, seconds: 3 * 3600, bytes: 1000, retries: 1, peak: 30, backup: 10 });
    expect(byPlatform(list)).toEqual([{ platform: "youtube", seconds: 60, bytes: 1000, retries: 1, peak: 7 }]);
  });

  it("split a session that crosses midnight between its two days", () => {
    const from = new Date(2026, 2, 10, 23, 0);
    const to = new Date(2026, 2, 11, 2, 0);
    const days = hoursByDay([session(from.toISOString(), to.toISOString())], 3, new Date(2026, 2, 11, 12));
    expect(days.map((d) => d.hours)).toEqual([0, 1, 2]);
  });
});

it("writes sizes, times and rates as people read them", () => {
  expect([duration(40), duration(840), duration(7500)]).toEqual(["40 s", "14 min", "2 h 05 min"]);
  expect([bytesText(900), bytesText(2_500_000), bytesText(35_000_000_000)]).toEqual(["900 B", "2,5 MB", "35 GB"]);
  expect([rateText(800), rateText(4500)]).toEqual(["800 kbps", "4,5 Mbps"]);
  expect([sizeText({ codec: "h264", width: 1280, height: 720, fps: 50 }), sizeText({ codec: "h264", width: 1080, height: 1920, fps: 25 }), sizeText(undefined)]).toEqual(["720p50", "1080×1920", "—"]);
});

it("reads the server's codes", () => {
  expect(splitFault("account: Token has been revoked")).toEqual({ code: "account", detail: "Token has been revoked" });
  expect(splitFault("quota")).toEqual({ code: "quota", detail: "" });
  expect(splitFault("the title has up to 100 characters")).toBeNull();
});

it("gives each broadcast its own page", () => {
  expect(parseHash("#/restream/live/ab12")).toEqual({ name: "restream", tab: "live", id: "ab12" });
  expect(hrefFor({ name: "restream", tab: "live", id: "ab12" })).toBe("#/restream/live/ab12");
  expect(parseHash("#/restream/stats")).toEqual({ name: "restream", tab: "stats" });
});
