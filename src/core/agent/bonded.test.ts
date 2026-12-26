import { describe, expect, it } from "vitest";
import { bondedUrl, demoBondedLink, freePort, newReception, newWord, readBonded, receptions, senderUrl } from "./bonded";
import { validateServiceForm, serviceToForm } from "./form";
import type { AgentService, AgentView } from "./types";

const input = { port: 5000, latency: 4000, streamid: "movil", passphrase: "abcdefghjk23" };
const view = (id: string, url: string, link?: ReturnType<typeof demoBondedLink>) => ({
  service: { ...newReception(id, input), id, inputs: [{ url: "udp://239.1.1.1:5001" }, { url }] } as AgentService,
  status: { inputs: [{}, { link }] },
}) as unknown as AgentView;

describe("receiving by several links", () => {
  it("writes an address and reads it back", () => {
    expect(bondedUrl(input)).toBe("srtla://:5000#latency=4000&streamid=movil&passphrase=abcdefghjk23");
    expect(readBonded(bondedUrl(input))).toEqual(input);
    expect(readBonded("srtla://0.0.0.0:6000")).toEqual({ port: 6000, latency: 2000, streamid: "", passphrase: "" });
    expect(readBonded("srt://:5000")).toBeNull();
  });

  it("gives the sender its address, an IPv6 one in brackets", () => {
    expect(senderUrl(input, "tv.example")).toBe("srtla://tv.example:5000?streamid=movil&passphrase=abcdefghjk23&latency=4000");
    expect(senderUrl({ ...input, streamid: "", passphrase: "" }, "2001:db8::1")).toBe("srtla://[2001:db8::1]:5000?latency=4000");
  });

  it("finds the receptions wherever the input is, and a port nobody has", () => {
    const list = receptions([view("a", bondedUrl(input), demoBondedLink(0, 60_000)), view("b", "srt://:7000")]);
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
