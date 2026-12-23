import { describe, expect, it } from "vitest";
import { meterShare, parseTarget, targetUrl, totalKbps } from "./api";

describe("booth targets", () => {
  it("writes and reads back an SRT address", () => {
    const url = targetUrl({ protocol: "srt", host: "radio.example", port: "", mount: "live", password: "a:b c" });
    expect(url).toBe("srt://radio.example:8890?streamid=live%3Aa%3Ab%20c");
    expect(parseTarget(url)).toEqual({ protocol: "srt", host: "radio.example", port: "8890", mount: "live", password: "a:b c", meta: "8000" });
    const other = targetUrl({ protocol: "srt", host: "10.0.0.1", port: "8890", mount: "live", password: "pw", meta: "18100" });
    expect(other).toBe("srt://10.0.0.1:8890?streamid=live%3Apw&meta=18100");
    expect(parseTarget(other)?.meta).toBe("18100");
  });
  it("writes and reads back an Icecast address", () => {
    const url = targetUrl({ protocol: "icecast", host: "10.0.0.1", port: "8000", mount: "/live", password: "p@ss/1" });
    expect(url).toBe("icecast://source:p%40ss%2F1@10.0.0.1:8000/live");
    expect(parseTarget(url)).toEqual({ protocol: "icecast", host: "10.0.0.1", port: "8000", mount: "live", password: "p@ss/1" });
  });
  it("reads the addresses people paste", () => {
    expect(parseTarget("https://source:x@radio.example/live")).toMatchObject({ protocol: "icecasts", port: "443", mount: "live" });
    expect(parseTarget("srt://radio.example:9001?streamid=publish:live:secret")).toMatchObject({ port: "9001", mount: "live", password: "secret" });
    expect(parseTarget("srt://:secret@radio.example/live")).toMatchObject({ mount: "live", password: "secret" });
    expect(parseTarget("ftp://radio.example/live")).toBeNull();
    expect(parseTarget("not an address")).toBeNull();
  });
  it("adds the outputs that are on and scales the meter", () => {
    expect(totalKbps([{ id: "a", url: "", codec: "aac", kbps: 96 }, { id: "b", url: "", codec: "mp3", kbps: 128, disabled: true }])).toBe(96);
    expect(meterShare(0)).toBe(1);
    expect(meterShare(-90)).toBe(0);
    expect(meterShare(-30)).toBe(0.5);
  });
});
