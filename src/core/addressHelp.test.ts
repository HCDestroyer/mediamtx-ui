import { describe, expect, it } from "vitest";
import { ADDRESS_KINDS, ADDRESS_RULES, SERVICE_SWITCHES } from "./addressHelp";
import { checkAddress } from "./agent/form";

const INPUT = ["udp", "rtp", "http", "https", "mediamtx", "rtsp", "rtsps", "rtmp", "rtmps", "srt", "srtla", "file", "dvb"];
const OUTPUT = ["udp", "rtp", "http", "mediamtx", "rtmp", "rtmps", "srt", "srtla", "rtsp", "rtsps", "file"];

/** Option names used in an example, from both `#a=1&b=2` and `?a=1`. */
function usedOptions(example: string): string[] {
  const names: string[] = [];
  const hash = example.split("#")[1];
  if (hash) names.push(...hash.split("&").map((p) => p.split("=")[0]!));
  const query = example.split("#")[0]!.split("?")[1];
  if (query) names.push(...query.split("&").map((p) => p.split("=")[0]!));
  return names;
}

describe("address help", () => {
  it("has the types people use", () => {
    const ids = ADDRESS_KINDS.map((k) => k.id);
    for (const want of ["udp-in", "udp-out", "srt", "hls", "mediamtx"]) expect(ids).toContain(want);
    expect(new Set(ids).size).toBe(ids.length);
  });

  it("explains how to combine options", () => {
    expect(ADDRESS_RULES.join(" ")).toMatch(/&/);
    expect(ADDRESS_RULES.join(" ")).toMatch(/#/);
  });

  it("documents every option once and with a meaning", () => {
    for (const k of ADDRESS_KINDS) {
      const names = k.options.map((o) => o.name);
      expect(new Set(names).size, k.id).toBe(names.length);
      for (const o of k.options) {
        expect(o.text.length, `${k.id}.${o.name}`).toBeGreaterThan(10);
        expect(o.values, `${k.id}.${o.name}`).not.toBe("");
      }
    }
  });

  it("only uses documented options in its examples, and they pass the form's check", () => {
    for (const k of ADDRESS_KINDS) {
      const known = new Set(k.options.map((o) => o.name));
      for (const ex of k.examples) {
        for (const name of usedOptions(ex)) expect(known.has(name), `${ex}: #${name} is not documented in ${k.id}`).toBe(true);
        if (k.where !== "output") expect(checkAddress(ex, INPUT, "input"), ex).toBeNull();
        if (k.where !== "input") expect(checkAddress(ex, OUTPUT, "output"), ex).toBeNull();
      }
    }
  });

  it("lists the switches of the service", () => {
    expect(SERVICE_SWITCHES.map((s) => s.title).join("|")).toMatch(/Búfer.*\|.*automáticamente/);
  });
});
