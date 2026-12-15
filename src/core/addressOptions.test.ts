import { describe, expect, it } from "vitest";
import { ADDRESS_KINDS } from "./addressHelp";
import { addressKind, applyOptions, checkOptionValue, joinAddress, optionsFor, readOptions, splitAddress, unusedBecause, groupOptions } from "./addressOptions";

const names = (url: string, side: "input" | "output") => optionsFor(url, side).map((o) => o.name);

describe("splitAddress / joinAddress", () => {
  it("leaves an address without # alone", () => {
    expect(splitAddress("udp://enp3s0@239.255.1.74:1234")).toEqual({ base: "udp://enp3s0@239.255.1.74:1234", options: [] });
    expect(joinAddress("udp://enp3s0@239.255.1.74:1234", [])).toBe("udp://enp3s0@239.255.1.74:1234");
    expect(applyOptions("udp://239.1.1.1:1234", {})).toBe("udp://239.1.1.1:1234");
  });

  it("reads bare keys and key=value like the agent", () => {
    expect(splitAddress("udp://enp3s0@239.255.1.74:1234#no_sync&ttl=16").options).toEqual([
      { key: "no_sync", value: null },
      { key: "ttl", value: "16" },
    ]);
    // Only the first = splits: the value keeps the rest (HLS headers, URLs).
    expect(readOptions("https://h/x.m3u8#referer=https://a.b/?q=1")).toEqual({ referer: "https://a.b/?q=1" });
  });

  it("round-trips any address unchanged", () => {
    for (const url of [
      "srt://172.27.2.3:20076#mode=caller&latency=2000",
      "udp://enp3s0@239.255.1.74:1234#no_sync",
      "srt://host:9000?streamid=x&latency=300#latency=500",
      "https://cdn/x/index.m3u8#headers=X-Token: a%26b|Origin: https://s&ua=Mozilla/5.0",
      "udp://239.1.1.1:1234#latency=",
      "udp://239.1.1.1:1234",
      ...ADDRESS_KINDS.flatMap((k) => k.examples),
    ]) {
      const { base, options } = splitAddress(url);
      expect(joinAddress(base, options), url).toBe(url);
      expect(applyOptions(url, readOptions(url)), url).toBe(url);
    }
  });
});

describe("applyOptions", () => {
  it("adds options to an address without #", () => {
    expect(applyOptions("udp://enp3s0@239.255.1.74:1234", { ttl: "16", no_sync: null, pace: undefined })).toBe("udp://enp3s0@239.255.1.74:1234#ttl=16&no_sync");
  });

  it("changes values in place, removes cleared ones and keeps unknown options", () => {
    const url = "srt://172.27.2.3:20076#foo=1&mode=caller&bar&latency=2000";
    expect(applyOptions(url, { mode: "listener", latency: undefined, timeout: "5000" })).toBe("srt://172.27.2.3:20076#foo=1&mode=listener&bar&timeout=5000");
  });

  it("drops the # when every option is removed", () => {
    expect(applyOptions("udp://239.1.1.1:1234#no_sync", { no_sync: undefined })).toBe("udp://239.1.1.1:1234");
  });

  it("keeps the SRT ?query in the base", () => {
    expect(applyOptions("srt://h:9000?streamid=x", { latency: "300" })).toBe("srt://h:9000?streamid=x#latency=300");
  });

  it("writes a repeated key once, with the new value", () => {
    expect(applyOptions("udp://1.2.3.4:5#ttl=1&ttl=2", { ttl: "9" })).toBe("udp://1.2.3.4:5#ttl=9");
  });
});

describe("optionsFor", () => {
  it("picks the options the agent reads for each type and side", () => {
    expect(names("udp://239.1.1.1:1234", "input")).toEqual(["pnr"]);
    expect(names("rtp://239.1.1.1:1234", "output")).toEqual(["ttl", "pkt", "pace", "no_sync", "rate", "delay", "dscp", "tos"]);
    expect(names("srt://@:9000", "input")).toEqual(["mode", "latency", "passphrase", "pbkeylen", "streamid", "timeout", "engine", "pnr"]);
    expect(names("srt://h:9000", "output")).toEqual(["mode", "latency", "passphrase", "pbkeylen", "streamid", "timeout", "delay", "no_sync", "engine"]);
    expect(names("https://cdn/a/index.m3u8?t=1", "input")).toEqual(["ua", "variant", "referer", "cookies", "headers", "pnr"]);
    expect(names("http://10.0.0.1:8000/canal", "input")).toEqual(["pnr"]);
    expect(names("http://0.0.0.0:8100/canal.m3u8", "output")).toEqual([]);
    expect(names("file:///x.ts", "input")).toEqual(["rate"]);
    expect(names("file:///x.ts", "output")).toEqual([]);
    expect(names("dvb://rx1", "input")).toEqual(["pnr"]);
  });

  it("knows nothing about addresses the agent does not read there", () => {
    expect(addressKind("", "input")).toBeNull();
    expect(addressKind("239.1.1.1:1234", "input")).toBeNull();
    expect(addressKind("ftp://x/y", "input")).toBeNull();
    expect(addressKind("dvb://rx1", "output")).toBeNull();
    expect(addressKind("https://cdn/x.m3u8", "output")).toBeNull();
  });

  it("gives every option a readable name and a control", () => {
    for (const k of ADDRESS_KINDS) for (const o of k.options) {
      expect(o.label.length, `${k.id}.${o.name}`).toBeGreaterThan(1);
      expect(o.control.type, `${k.id}.${o.name}`).toBeTruthy();
    }
  });
});

describe("checkOptionValue", () => {
  const latency = optionsFor("srt://h:1", "input").find((o) => o.name === "latency")!;
  const headers = optionsFor("https://h/x.m3u8", "input").find((o) => o.name === "headers")!;
  it("checks numbers against the agent's range", () => {
    expect(checkOptionValue(latency, "2000")).toBeNull();
    expect(checkOptionValue(latency, "10")).toBe("range");
    expect(checkOptionValue(latency, "2s")).toBe("number");
    expect(checkOptionValue(latency, undefined)).toBeNull();
  });
  it("refuses & and # (they would cut the option), but not their encoded forms", () => {
    expect(checkOptionValue(headers, "X-A: 1&2")).toBe("separator");
    expect(checkOptionValue(headers, "X-A: 1%262")).toBeNull();
  });
  it("checks the SRT passphrase length (10-79)", () => {
    const pass = optionsFor("srt://h:1", "input").find((o) => o.name === "passphrase")!;
    expect(checkOptionValue(pass, "abc")).toBe("length");
    expect(checkOptionValue(pass, "0123456789")).toBeNull();
    expect(checkOptionValue(pass, "x".repeat(80))).toBe("length");
  });
});

describe("unusedBecause", () => {
  const opt = (url: string, side: "input" | "output", name: string) => optionsFor(url, side).find((o) => o.name === name)!;
  it("knows pace and delay do nothing with no_sync, and delay nothing with pace=0", () => {
    const pace = opt("udp://1.1.1.1:1", "output", "pace");
    const delay = opt("udp://1.1.1.1:1", "output", "delay");
    expect(unusedBecause(pace, {})).toEqual([]);
    expect(unusedBecause(pace, { no_sync: null })).toEqual(["no_sync"]);
    expect(unusedBecause(delay, { pace: "0" })).toEqual(["pace=0"]);
    expect(unusedBecause(delay, { pace: "1" })).toEqual([]);
    expect(unusedBecause(opt("srt://h:1", "output", "delay"), { no_sync: null })).toEqual(["no_sync"]);
    expect(unusedBecause(opt("srt://h:1", "output", "latency"), { no_sync: null })).toEqual([]);
  });
});

describe("groupOptions", () => {
  const tabs = (url: string, side: "input" | "output") => groupOptions(optionsFor(url, side)).map((g) => `${g.group}:${g.options.map((o) => o.name).join(",")}`);
  it("splits the options into subject tabs, without empty ones", () => {
    expect(tabs("srt://h:1", "output")).toEqual(["connection:mode,latency,timeout,engine", "security:passphrase,pbkeylen,streamid", "pacing:delay,no_sync"]);
    expect(tabs("udp://239.1.1.1:1", "output")).toEqual(["network:ttl,pkt,dscp,tos", "pacing:pace,no_sync,rate,delay"]);
    expect(tabs("https://h/x.m3u8", "input")).toEqual(["request:ua,referer,cookies,headers", "content:variant,pnr"]);
    expect(tabs("udp://239.1.1.1:1", "input")).toEqual(["content:pnr"]);
  });
  it("puts every documented option somewhere", () => {
    for (const k of ADDRESS_KINDS) expect(groupOptions(k.options).flatMap((g) => g.options).length, k.id).toBe(k.options.length);
  });
});
