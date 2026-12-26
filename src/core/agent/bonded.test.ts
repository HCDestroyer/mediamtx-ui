import { describe, expect, it } from "vitest";
import { bondedUrl, clash, demoBondedLink, freePort, newReception, newWord, readBonded, receptions, senderUrl } from "./bonded";
import { validateServiceForm, serviceToForm } from "./form";
import type { AgentService, AgentView } from "./types";

const input = { via: "srtla" as const, port: 5000, latency: 4000, streamid: "movil", passphrase: "abcdefghjk23" };
const view = (id: string, url: string, link?: ReturnType<typeof demoBondedLink>) => ({
  service: { ...newReception(id, input), id, inputs: [{ url: "udp://239.1.1.1:5001" }, { url }] } as AgentService,
  status: { inputs: [{}, { link }] },
}) as unknown as AgentView;

describe("receiving by several links", () => {
  it("writes an address and reads it back", () => {
    expect(bondedUrl(input)).toBe("srtla://:5000#latency=4000&streamid=movil&passphrase=abcdefghjk23");
    expect(readBonded(bondedUrl(input))).toEqual(input);
    expect(readBonded("srtla://0.0.0.0:6000")).toEqual({ via: "srtla", port: 6000, latency: 2000, streamid: "", passphrase: "" });
    expect(readBonded("udp://239.1.1.1:5000")).toBeNull();
  });

  it("knows the ones that wait by one link, and leaves those that call alone", () => {
    const srt = { ...input, via: "srt" as const, latency: 1000 };
    expect(bondedUrl(srt)).toBe("srt://:5000#mode=listener&latency=1000&streamid=movil&passphrase=abcdefghjk23");
    expect(readBonded(bondedUrl(srt))).toEqual(srt);
    expect(readBonded("srt://@:9000#passphrase=0123456789")).toMatchObject({ via: "srt", port: 9000, latency: 120 });
    expect(readBonded("srt://10.0.0.1:9000#mode=listener")).toMatchObject({ port: 9000 });
    for (const url of ["srt://10.0.0.1:9000", "srt://:9000#mode=caller", "rtmp://tv.example/live/clave12", "rtmp://tv.example:1935/live/clave12", "rtmp://:1945/live"]) expect(readBonded(url), url).toBeNull();
    const rtmp = { via: "rtmp" as const, port: 1945, latency: 0, streamid: "clave12", passphrase: "" };
    expect(bondedUrl(rtmp)).toBe("rtmp://:1945/live/clave12");
    expect(readBonded(bondedUrl(rtmp))).toEqual(rtmp);
  });

  it("keeps the options it does not show when an address is edited", () => {
    expect(bondedUrl({ ...input, via: "srt", latency: 500 }, "srt://:5000#pbkeylen=32&mode=listener&latency=120&pnr=3&streamid=movil&passphrase=abcdefghjk23"))
      .toBe("srt://:5000#pbkeylen=32&mode=listener&latency=500&pnr=3&streamid=movil&passphrase=abcdefghjk23");
  });

  it("gives each program its address", () => {
    expect(senderUrl({ ...input, via: "srt", latency: 1000 }, "tv.example")).toBe("srt://tv.example:5000?mode=caller&streamid=movil&passphrase=abcdefghjk23&latency=1000000");
    expect(senderUrl({ via: "rtmp", port: 1945, latency: 0, streamid: "clave12", passphrase: "" }, "2001:db8::1")).toBe("rtmp://[2001:db8::1]:1945/live/clave12");
  });

  it("lets RTMP receptions share their port", () => {
    const rtmp = { ...input, via: "rtmp" as const };
    expect([clash(input, { ...input, via: "srt" }), clash(rtmp, rtmp), clash(rtmp, input)]).toEqual([true, false, false]);
    expect(freePort([view("a", "rtmp://:1945/live/clave12")], "rtmp")).toBe(1945);
  });

  it("gives the sender its address, an IPv6 one in brackets", () => {
    expect(senderUrl(input, "tv.example")).toBe("srtla://tv.example:5000?streamid=movil&passphrase=abcdefghjk23&latency=4000");
    expect(senderUrl({ ...input, streamid: "", passphrase: "" }, "2001:db8::1")).toBe("srtla://[2001:db8::1]:5000?latency=4000");
  });

  it("finds the receptions wherever the input is, and a port nobody has", () => {
    const list = receptions([view("a", bondedUrl(input), demoBondedLink(0, 60_000)), view("b", "srt://10.0.0.1:7000")]);
    expect(list).toHaveLength(1);
    expect(list[0]).toMatchObject({ index: 1, input: { port: 5000 } });
    expect(list[0]!.peer!.links!.reduce((n, l) => n + l.share, 0)).toBeGreaterThan(98);
    expect(freePort([view("a", bondedUrl(input))])).toBe(5002); // 5000 and the 5001 of the other input
  });

  it("creates a channel the editor accepts, with keys of their length", () => {
    const form = serviceToForm({ ...newReception("Móvil", input), id: "movil" });
    expect(validateServiceForm(form)).toEqual({ inputs: [{}], outputs: [], streams: [] });
    // Rebuilt, a channel needs to know its streams.
    expect(validateServiceForm({ ...form, passthrough: false }).general).toBe("streams-required");
    expect(newWord(20)).toMatch(/^[a-z2-9]{20}$/);
    expect(newWord(20)).not.toBe(newWord(20));
  });
});
