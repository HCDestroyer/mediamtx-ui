import { describe, expect, it } from "vitest";
import { addressTypes, applyAddressType, detectAddressType } from "./addressTypes";
import { checkAddress } from "./form";

describe("address types", () => {
  it("every template is a valid address of its role and is detected as its own type", () => {
    const schemes = {
      input: ["udp", "rtp", "http", "https", "mediamtx", "rtsp", "rtsps", "rtmp", "rtmps", "srt", "srtla", "file", "dvb"],
      output: ["udp", "rtp", "http", "mediamtx", "rtmp", "rtmps", "srt", "srtla", "rtsp", "rtsps", "file"],
    } as const;
    for (const role of ["input", "output"] as const) {
      for (const type of addressTypes(role)) {
        expect(checkAddress(type.template, schemes[role], role), type.template).toBeNull();
        expect(detectAddressType(type.template, role), type.template).toBe(type.id);
        expect(type.template).toContain(type.edit);
      }
    }
  });

  it("follows what is typed", () => {
    expect(detectAddressType("", "input")).toBeNull();
    expect(detectAddressType("udp", "input")).toBeNull();
    expect(detectAddressType("udp://eth0@239.1.1.1:1234#pnr=100", "input")).toBe("udp");
    expect(detectAddressType("https://cdn.example.com/x/index.m3u8#variant=720", "input")).toBe("hls");
    expect(detectAddressType("http://10.0.0.1:8000/canal", "input")).toBe("http");
    expect(detectAddressType("srt://203.0.113.10:9000#latency=1000", "input")).toBe("srt-caller");
    expect(detectAddressType("srt://@:9000", "input")).toBe("srt-listener");
    expect(detectAddressType("srt://1.2.3.4:9000#mode=listener", "input")).toBe("srt-listener");
    expect(detectAddressType("srtla://:5000#latency=2000", "input")).toBe("srtla");
    expect(detectAddressType("srtla://tv.example:5000#links=eth0,wan2", "output")).toBe("srtla");
    expect(detectAddressType("rtmp://:1945/live/unidad1", "input")).toBe("rtmp-listener");
    expect(detectAddressType("rtmp://tv.example/live/unidad1", "input")).toBe("rtmp");
    expect(detectAddressType("rtmp://:1945/live/unidad1", "output")).toBe("rtmp");
    expect(detectAddressType("rtsps://cam/x", "input")).toBe("rtsp");
    expect(detectAddressType("dvb://rx1", "output")).toBeNull();
    expect(detectAddressType("https://x/y", "output")).toBeNull();
    expect(detectAddressType("ftp://x/y", "input")).toBeNull();
  });

  it("fills an empty field with the template and selects the part to change", () => {
    const r = applyAddressType("", "srt-caller", "input");
    expect(r.value).toBe("srt://servidor:9000#mode=caller&latency=2000");
    expect(r.value.slice(...r.select!)).toBe("servidor:9000");
    // An untouched template is replaced by another one.
    expect(applyAddressType(r.value, "udp", "input").value).toBe("udp://239.255.1.1:1234");
    expect(applyAddressType("srt://", "hls", "input").value).toBe("https://servidor/canal/index.m3u8");
  });

  it("keeps what was typed and only changes the protocol", () => {
    expect(applyAddressType("udp://10.0.0.5:5000#pnr=3", "srt-caller", "input")).toEqual({ value: "srt://10.0.0.5:5000#mode=caller" });
    expect(applyAddressType("srt://10.0.0.5:5000#mode=caller&latency=800", "srt-listener", "input").value).toBe("srt://10.0.0.5:5000#mode=listener&latency=800");
    expect(applyAddressType("srt://10.0.0.5:5000#latency=800", "srt-listener", "input").value).toBe("srt://10.0.0.5:5000#latency=800&mode=listener");
    expect(applyAddressType("http://cdn/x/index.m3u8#ua=VLC", "hls", "input").value).toBe("https://cdn/x/index.m3u8#ua=VLC");
    expect(applyAddressType("rtsp://cam:554/s1", "rtmp", "input").value).toBe("rtmp://cam:554/s1");
    expect(applyAddressType("rtmp://cam/live/unidad1", "rtmp-listener", "input").value).toBe("rtmp://:1945/live/unidad1");
    expect(applyAddressType("rtsp://cam:554/s1", "rtmp-listener", "input").value).toBe("rtmp://:1945/live/clave-del-canal");
  });
});
