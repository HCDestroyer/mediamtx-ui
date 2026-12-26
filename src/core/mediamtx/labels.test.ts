import { describe, expect, it } from "vitest";
import { originOf, protocolOf, readerLabel, sourceLabel } from "./labels";

describe("labels", () => {
  it("translates known types and passes unknown ones through", () => {
    expect(sourceLabel("srtSource")).toBe("SRT (extrae)");
    expect(sourceLabel("rtmpConn")).toBe("RTMP (publicador)");
    expect(sourceLabel("somethingNew")).toBe("somethingNew");
    expect(readerLabel("webRTCSession")).toBe("WebRTC");
    expect(readerLabel("x")).toBe("x");
  });
});

describe("originOf", () => {
  it("tells the protocol and who starts the connection", () => {
    expect(originOf("srtSource")).toEqual({ protocol: "SRT", how: "pulled" });
    expect(originOf("mpegtsSource")).toEqual({ protocol: "MPEG-TS / UDP", how: "pulled" });
    expect(originOf("rtmpConn")).toEqual({ protocol: "RTMP", how: "pushed" });
    expect(originOf("webRTCSession")).toEqual({ protocol: "WebRTC", how: "pushed" });
    expect(originOf("redirect")).toEqual({ protocol: "", how: "local" });
  });
});

describe("protocolOf", () => {
  it("reads it from the address", () => {
    expect(protocolOf(" srt://10.0.0.1:9000")).toBe("SRT");
    expect(protocolOf("rtsps://10.0.0.1/a")).toBe("RTSP");
    expect(protocolOf("udp+mpegts://239.0.0.1:1234")).toBe("UDP (MPEG-TS)");
    expect(protocolOf("https://tv.example/a/index.m3u8")).toBe("HLS");
    expect(protocolOf("ftp://nope")).toBeNull();
  });
});
