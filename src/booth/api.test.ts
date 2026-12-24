import { describe, expect, it } from "vitest";
import { inNetworks, meterShare, minutes, outputHost, parseTarget, targetUrl, totalKbps, trackName, withHost } from "./api";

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

describe("booth tunnel", () => {
  it("knows which outputs go through the tunnel", () => {
    expect(outputHost("srt://10.255.0.1:8890?streamid=live:pw")).toBe("10.255.0.1");
    expect(outputHost("icecast://source:p%40ss@radio.example:8000/live")).toBe("radio.example");
    expect(inNetworks("10.255.0.1", ["10.255.0.0/24"])).toBe(true);
    expect(inNetworks("10.255.1.1", ["10.255.0.0/24", "192.168.0.0/16"])).toBe(false);
    expect(inNetworks("192.168.40.2", ["10.255.0.0/24", "192.168.0.0/16"])).toBe(true);
    expect(inNetworks("radio.example", ["0.0.0.0/0"])).toBe(false);
  });
  it("moves an output to the tunnel keeping its password and options", () => {
    expect(withHost("srt://radio.example:8890?streamid=live:a.b&latency=400", "radio.example", "10.255.0.1"))
      .toBe("srt://10.255.0.1:8890?streamid=live:a.b&latency=400");
    expect(withHost("icecast://source:radio.example@radio.example:8000/live", "radio.example", "10.255.0.1"))
      .toBe("icecast://source:radio.example@10.255.0.1:8000/live");
    expect(withHost("icecast://source:x@radio.example.org:8000/live", "radio.example", "10.255.0.1"))
      .toBe("icecast://source:x@radio.example.org:8000/live");
  });
});

describe("automation", () => {
  it("names a track by its tags or its file", () => {
    expect(trackName({ path: "D:\\Música\\a.mp3", artist: "Artista", title: "Tema", duration: 1 })).toBe("Artista - Tema");
    expect(trackName({ path: "/srv/musica/Otro tema.flac", duration: 1 })).toBe("Otro tema");
    expect(trackName({ path: "x.mp3", title: "Solo título", duration: 1 })).toBe("Solo título");
  });
  it("shows minutes and seconds", () => {
    expect(minutes(0)).toBe("0:00");
    expect(minutes(201.4)).toBe("3:21");
    expect(minutes(-3)).toBe("0:00");
  });
});
