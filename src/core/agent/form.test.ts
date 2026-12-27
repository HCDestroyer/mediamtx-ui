import { describe, expect, it } from "vitest";
import {
  checkAddress, DEFAULT_STREAMS, EMPTY_SERVICE_FORM, formToService, hasErrors, isSlateVideo, moveRow, serviceToForm, slateFileKind, slateTakes, structureFromProgram, structureMatches, validateServiceForm,
  type ServiceForm,
} from "./form";

const valid = (over: Partial<ServiceForm> = {}): ServiceForm => ({
  ...EMPTY_SERVICE_FORM,
  name: "Deportes HD",
  inputs: [{ url: "udp://eth0@239.255.1.1:1234#pnr=100", timeoutSec: "" }, { url: "mediamtx://respaldo", timeoutSec: "8" }],
  outputs: [{ url: "udp://239.255.10.1:1234#ttl=32" }],
  streams: DEFAULT_STREAMS.map((s) => ({ ...s })),
  ...over,
});

describe("form <-> service", () => {
  it("sends the logical channel number only when set, and keeps it within 1-1023", () => {
    expect(formToService(valid({ lcn: "105" })).profile.lcn).toBe(105);
    expect("lcn" in formToService(valid()).profile).toBe(false);
    expect(serviceToForm({ id: "x", ...formToService(valid({ lcn: "7" })) } as never).lcn).toBe("7");
    expect(validateServiceForm(valid({ lcn: "1024" })).lcn).toBe("lcn-invalid");
    expect(validateServiceForm(valid({ lcn: "" })).lcn).toBeUndefined();
  });

  it("builds the JSON the agent expects", () => {
    const service = formToService(valid({ provider: "Nodo", cbrKbps: "4000" }));
    expect(service).toEqual({
      name: "Deportes HD", enabled: true,
      inputs: [{ url: "udp://eth0@239.255.1.1:1234#pnr=100" }, { url: "mediamtx://respaldo", timeoutSec: 8 }],
      backup: { mode: "active", returnDelaySec: 30 },
      profile: {
        serviceId: 100, pmtPid: 4096, name: "Deportes HD", provider: "Nodo", cbrKbps: 4000,
        streams: [
          { pid: 256, kind: "video" },
          { pid: 257, kind: "audio", lang: "spa", fallbackAny: true },
          { pid: 258, kind: "audio", lang: "eng" },
        ],
      },
      outputs: [{ url: "udp://239.255.10.1:1234#ttl=32" }],
    });
  });

  it("round-trips an existing service", () => {
    const original = { id: "deportes-hd", ...formToService(valid()) } as ReturnType<typeof formToService> & { id: string };
    const back = formToService(serviceToForm(original as never));
    expect(back).toEqual(original);
  });

  it("omits the id for a new service and lowercases languages", () => {
    const f = valid();
    f.streams[1]!.lang = "SPA";
    const s = formToService(f);
    expect(s).not.toHaveProperty("id");
    expect(s.profile.streams[1]?.lang).toBe("spa");
  });
});

describe("addresses", () => {
  it("accepts the types the agent supports", () => {
    for (const ok of ["udp://239.1.1.1:1234", "udp://eth0@239.1.1.1:1234#pnr=1", "http://h/x.ts", "mediamtx://canal63", "srt://h:9000", "file:///tmp/x.ts#rate=4000"]) {
      expect(checkAddress(ok, ["udp", "http", "mediamtx", "srt", "file"], "input")).toBeNull();
    }
  });

  it("rejects malformed addresses and unsupported types", () => {
    expect(checkAddress("239.1.1.1:1234", ["udp"], "input")).toBe("address-invalid");
    expect(checkAddress("udp://", ["udp"], "input")).toBe("address-invalid");
    expect(checkAddress("", ["udp"], "input")).toBe("address-invalid");
    expect(checkAddress("gopher://x", ["udp"], "input")).toBe("input-scheme");
    expect(checkAddress("http://x", ["udp"], "output")).toBe("output-scheme");
  });

  it("keeps CBR out of outputs, as the agent does", () => {
    expect(checkAddress("udp://239.1.1.1:1#cbr=4000", ["udp"], "output")).toBe("output-cbr");
    expect(checkAddress("udp://239.1.1.1:1#ttl=4&cbr=4000", ["udp"], "output")).toBe("output-cbr");
    expect(checkAddress("udp://239.1.1.1:1#cbr=4000", ["udp"], "input")).toBeNull();
  });
});

describe("automatic constant bitrate", () => {
  it("sends cbrAuto and no rate", () => {
    const p = formToService(valid({ cbrAuto: true, cbrKbps: "4000" })).profile;
    expect(p.cbrAuto).toBe(true);
    expect(p.cbrKbps).toBeUndefined();
    expect(serviceToForm({ ...formToService(valid({ cbrAuto: true })), id: "x" } as never).cbrAuto).toBe(true);
    expect(formToService(valid({ cbrKbps: "4000" })).profile.cbrAuto).toBeUndefined();
  });
  it("does not validate a manual rate that is not used", () => {
    expect(validateServiceForm(valid({ cbrAuto: true, cbrKbps: "abc" })).cbrKbps).toBeUndefined();
    expect(validateServiceForm(valid({ cbrAuto: false, cbrKbps: "abc" })).cbrKbps).toBe("cbr-invalid");
  });
});

describe("pacing by timestamps and hidden captions", () => {
  const back = (f: Partial<Parameters<typeof valid>[0]>) => serviceToForm({ ...formToService(valid(f)), id: "x" } as never);
  it("sends paceByTimestamps only with a constant rate", () => {
    expect(formToService(valid({ paceByTimestamps: true, cbrKbps: "6000" })).profile.paceByTimestamps).toBe(true);
    expect(formToService(valid({ paceByTimestamps: true, cbrAuto: true })).profile.paceByTimestamps).toBe(true);
    expect(formToService(valid({ paceByTimestamps: true })).profile.paceByTimestamps).toBeUndefined();
    expect(formToService(valid({ cbrKbps: "6000" })).profile.paceByTimestamps).toBeUndefined();
    expect(back({ paceByTimestamps: true, cbrAuto: true }).paceByTimestamps).toBe(true);
  });
  it("sends hideCaptions when set and reads it back", () => {
    expect(formToService(valid({ hideCaptions: true })).profile.hideCaptions).toBe(true);
    expect(formToService(valid({})).profile.hideCaptions).toBeUndefined();
    expect(back({ hideCaptions: true }).hideCaptions).toBe(true);
    expect(back({}).hideCaptions).toBe(false);
  });
});

describe("quality failover", () => {
  it("is sent only when on, and read back", () => {
    expect(formToService(valid({ qualityFailover: true })).qualityFailover).toBe(true);
    expect(formToService(valid()).qualityFailover).toBeUndefined();
    expect(serviceToForm({ ...formToService(valid({ qualityFailover: true })), id: "x" } as never).qualityFailover).toBe(true);
    expect(EMPTY_SERVICE_FORM.qualityFailover).toBe(false);
  });
});

describe("continuity buffer", () => {
  it("is sent in milliseconds and read back in seconds", () => {
    const svc = formToService(valid({ bufferSec: "8" }));
    expect(svc.bufferMs).toBe(8000);
    expect(serviceToForm({ ...svc, id: "x" } as never).bufferSec).toBe("8");
    expect(formToService(valid({ bufferSec: "" })).bufferMs).toBeUndefined();
    expect(formToService(valid({ bufferSec: "0" })).bufferMs).toBeUndefined();
  });
  it("accepts empty or 0 to 30 seconds and refuses the rest", () => {
    for (const ok of ["", "0", "1", "30"]) expect(validateServiceForm(valid({ bufferSec: ok })).bufferSec).toBeUndefined();
    for (const bad of ["31", "x", "-1", "2.5"]) expect(validateServiceForm(valid({ bufferSec: bad })).bufferSec).toBe("buffer-invalid");
  });
});

describe("validateServiceForm", () => {
  it("accepts the reference form", () => {
    expect(hasErrors(validateServiceForm(valid()))).toBe(false);
  });

  it("reports each problem where it is", () => {
    const f = valid({
      name: " ", serviceId: "0", pmtPid: "5", cbrKbps: "abc", returnDelaySec: "x",
      inputs: [{ url: "nonsense", timeoutSec: "0" }],
      outputs: [{ url: "ftp://x" }],
      streams: [
        { pid: "256", kind: "video", lang: "", fallbackAny: false, outLang: "" },
        { pid: "256", kind: "audio", lang: "es", fallbackAny: false, outLang: "" },
        { pid: "99999", kind: "audio", lang: "", fallbackAny: false, outLang: "" },
      ],
    });
    const e = validateServiceForm(f);
    expect(e.name).toBe("name-required");
    expect(e.serviceId).toBe("service-id-invalid");
    expect(e.pmtPid).toBe("pid-invalid");
    expect(e.cbrKbps).toBe("cbr-invalid");
    expect(e.returnDelaySec).toBe("delay-invalid");
    expect(e.inputs[0]).toEqual({ url: "address-invalid", timeoutSec: "timeout-invalid" });
    expect(e.outputs[0]).toEqual({ url: "output-scheme" });
    expect(e.streams[1]).toEqual({ pid: "pid-duplicate", lang: "lang-invalid" });
    expect(e.streams[2]).toEqual({ pid: "pid-invalid" });
    expect(hasErrors(e)).toBe(true);
  });

  it("does not let a stream take the PMT PID", () => {
    const e = validateServiceForm(valid({ pmtPid: "257" }));
    expect(e.streams[1]?.pid).toBe("pid-duplicate");
  });

  it("requires at least one input, output and stream", () => {
    expect(validateServiceForm(valid({ inputs: [] })).general).toBe("inputs-required");
    // No output is valid: the service is watched through HTTP play.
    expect(hasErrors(validateServiceForm(valid({ outputs: [] })))).toBe(false);
    expect(validateServiceForm(valid({ streams: [] })).general).toBe("streams-required");
  });

  it("ignores the return delay in manual mode", () => {
    expect(validateServiceForm(valid({ backupMode: "manual", returnDelaySec: "x" })).returnDelaySec).toBeUndefined();
  });
});

describe("channel number", () => {
  const base = () => ({ ...structuredClone(EMPTY_SERVICE_FORM), name: "Canal", inputs: [{ url: "udp://239.1.1.1:1234", timeoutSec: "" }] });
  it("is optional and travels as a number", () => {
    expect(validateServiceForm(base()).number).toBeUndefined();
    expect(formToService(base()).number).toBeUndefined();
    expect(formToService({ ...base(), number: " 101 " }).number).toBe(101);
  });
  it("must be 1-9999 and unused", () => {
    for (const bad of ["0", "10000", "abc", "-5", "1.5"]) expect(validateServiceForm({ ...base(), number: bad }).number).toBe("number-invalid");
    expect(validateServiceForm({ ...base(), number: "101" }, { 101: "Cine" }).number).toBe("number-taken");
    expect(validateServiceForm({ ...base(), number: "102" }, { 101: "Cine" }).number).toBeUndefined();
  });
  it("round-trips through the form", () => {
    const svc = formToService({ ...base(), number: "250" });
    expect(serviceToForm({ ...svc, id: "x" } as never).number).toBe("250");
  });
  it("accepts a satellite input", () => {
    const f = { ...base(), inputs: [{ url: "dvb://hispasat#pnr=100", timeoutSec: "" }] };
    expect(validateServiceForm(f).inputs[0]).toEqual({});
  });
});

describe("card server of a service", () => {
  it("is sent only while descrambling is on and survives a round trip", () => {
    expect(formToService(valid({ descramble: true, cam: "new" }))).toMatchObject({ descramble: true, cam: "new" });
    expect("cam" in formToService(valid({ descramble: false, cam: "new" }))).toBe(false);
    expect("cam" in formToService(valid({ descramble: true, cam: "" }))).toBe(false);
    const svc = { id: "a", ...formToService(valid({ descramble: true, cam: "new" })) };
    expect(serviceToForm(svc as never)).toMatchObject({ descramble: true, cam: "new" });
  });
});

describe("passthrough", () => {
  it("is sent only when on and survives a round trip", () => {
    expect("passthrough" in formToService(valid({ passthrough: false }))).toBe(false);
    const svc = { id: "a", ...formToService(valid({ passthrough: true })) };
    expect(svc).toMatchObject({ passthrough: true });
    expect(serviceToForm(svc as never)).toMatchObject({ passthrough: true });
  });
});

describe("moveRow", () => {
  it("swaps a row with its neighbour", () => {
    expect(moveRow(["a", "b", "c"], 1, -1)).toEqual(["b", "a", "c"]);
    expect(moveRow(["a", "b", "c"], 1, 1)).toEqual(["a", "c", "b"]);
  });

  it("leaves the list alone at the ends and out of range, and never mutates the input", () => {
    const rows = ["a", "b"];
    expect(moveRow(rows, 0, -1)).toEqual(["a", "b"]);
    expect(moveRow(rows, 1, 1)).toEqual(["a", "b"]);
    expect(moveRow(rows, 5, -1)).toEqual(["a", "b"]);
    expect(moveRow(rows, 1, -1)).toEqual(["b", "a"]);
    expect(rows).toEqual(["a", "b"]);
  });
});

describe("waiting screen", () => {
  it("is not saved unless it differs from following the agent's default", () => {
    expect(formToService(valid())).not.toHaveProperty("slate");
    expect(formToService(valid({ slateMode: "off" })).slate).toEqual({ mode: "off" });
    expect(formToService(valid({ slateMode: "on" })).slate).toEqual({ mode: "on" });
    expect(formToService(valid({ slateMode: "on", slateText: " Mantenimiento ", slateBackground: "image", slateImage: "0123456789abcdef.png", slateAfterSec: "20" })).slate)
      .toEqual({ mode: "on", text: "Mantenimiento", image: "0123456789abcdef.png", afterSec: 20 });
  });

  it("round-trips through the form", () => {
    const service = formToService(valid({ slateMode: "on", slateText: "Pronto", slateAfterSec: "5" }));
    const form = serviceToForm({ id: "x", ...service } as Parameters<typeof serviceToForm>[0]);
    expect([form.slateMode, form.slateText, form.slateAfterSec]).toEqual(["on", "Pronto", "5"]);
    expect(serviceToForm({ id: "x", ...formToService(valid()) } as Parameters<typeof serviceToForm>[0]).slateMode).toBe("inherit");
  });

  it("validates only a screen of the channel's own", () => {
    expect(hasErrors(validateServiceForm(valid({ slateMode: "inherit", slateAfterSec: "1", slateText: "x".repeat(99) })))).toBe(false);
    expect(validateServiceForm(valid({ slateMode: "on", slateAfterSec: "2" })).slateAfterSec).toBe("slate-after-invalid");
    expect(validateServiceForm(valid({ slateMode: "on", slateAfterSec: "301" })).slateAfterSec).toBe("slate-after-invalid");
    expect(validateServiceForm(valid({ slateMode: "on", slateAfterSec: "3" })).slateAfterSec).toBeUndefined();
    expect(validateServiceForm(valid({ slateMode: "on", slateText: "x".repeat(61) })).slateText).toBe("slate-text-invalid");
    expect(validateServiceForm(valid({ slateMode: "on", slateText: "a\nb" })).slateText).toBe("slate-text-invalid");
    expect(validateServiceForm(valid({ slateMode: "on", passthrough: true })).slate).toBeUndefined();
    expect(validateServiceForm(valid({ slateMode: "on", slateBackground: "image" })).slate).toBe("slate-image-missing");
    expect(validateServiceForm(valid({ slateMode: "inherit", slateTitle: "x".repeat(33) })).slateTitle).toBe("slate-title-invalid");
    expect(validateServiceForm(valid({ slateMode: "off", slateTitle: "x".repeat(33) })).slateTitle).toBeUndefined();
  });

  it("keeps a title and a drawn background", () => {
    expect(formToService(valid({ slateMode: "inherit", slateTitle: " Canal 5 " })).slate).toEqual({ title: "Canal 5" });
    expect(formToService(valid({ slateMode: "on", slateBackground: "bars", slateImage: "0123456789abcdef.png" })).slate)
      .toEqual({ mode: "on", background: "bars" });
    const form = serviceToForm({ id: "x", ...formToService(valid({ slateMode: "on", slateTitle: "T", slateBackground: "grid" })) } as Parameters<typeof serviceToForm>[0]);
    expect([form.slateTitle, form.slateBackground]).toEqual(["T", "grid"]);
  });

  it("tells pictures from videos", () => {
    expect(slateFileKind({ type: "image/png", name: "a.png" })).toBe("image");
    expect(slateFileKind({ type: "video/mp4", name: "a.mp4" })).toBe("video");
    expect(slateFileKind({ type: "video/quicktime", name: "a.mov" })).toBe("video");
    expect(slateFileKind({ type: "", name: "canal.TS" })).toBe("video");
    expect(slateFileKind({ type: "image/webp", name: "a.webp" })).toBe("image");
    expect(slateFileKind({ type: "image/svg+xml", name: "a.svg" })).toBeNull();
    expect(slateFileKind({ type: "video/x-matroska", name: "a.mkv" })).toBe("video");
    expect(slateFileKind({ type: "", name: "a.AVI" })).toBe("video");
    expect(slateFileKind({ type: "text/plain", name: "a.ts" })).toBeNull();
    const takes = (type: string, name: string, size = 5) => slateTakes({ type, name, size }, 10);
    expect([takes("video/mp4", "a.mp4"), takes("", "a.ts"), takes("video/mp4", "a.mp4", 11), takes("video/x-matroska", "a.mkv"), takes("", "a.avi")]).toEqual([true, true, false, false, false]);
    expect([isSlateVideo("0123456789abcdef.mp4"), isSlateVideo("0123456789abcdef.mts"), isSlateVideo("0123456789abcdef.png")]).toEqual([true, true, false]);
  });

  it("shows the text over a picture unless told not to", () => {
    const pic = { slateMode: "on" as const, slateText: "Pronto", slateBackground: "image" as const, slateImage: "0123456789abcdef.png" };
    expect(formToService(valid(pic)).slate).toEqual({ mode: "on", text: "Pronto", image: "0123456789abcdef.png" });
    const hidden = formToService(valid({ ...pic, slateHideText: true }));
    expect(hidden.slate).toEqual({ mode: "on", text: "Pronto", image: "0123456789abcdef.png", hideText: true });
    expect(serviceToForm({ id: "x", ...hidden } as Parameters<typeof serviceToForm>[0]).slateHideText).toBe(true);
    // Without a picture there is nothing to hide the text in front of.
    expect(formToService(valid({ ...pic, slateBackground: "bars", slateHideText: true })).slate).toEqual({ mode: "on", text: "Pronto", background: "bars" });
  });
});

describe("structure from an input", () => {
  const program = {
    number: 101, pmtPid: 1331, pcrPid: 1332, version: 3,
    streams: [
      { pid: 1332, type: 27, kind: "video" as const, codec: "h264" },
      { pid: 1333, type: 15, kind: "audio" as const, codec: "aac", lang: "spa" },
      { pid: 1334, type: 15, kind: "audio" as const, codec: "aac", lang: "eng" },
    ],
  };

  it("copies number, PMT and streams, the first audio taking any language", () => {
    expect(structureFromProgram(program)).toEqual({
      serviceId: "101", pmtPid: "1331",
      streams: [
        { pid: "1332", kind: "video", lang: "", fallbackAny: false, outLang: "" },
        { pid: "1333", kind: "audio", lang: "spa", fallbackAny: true, outLang: "" },
        { pid: "1334", kind: "audio", lang: "eng", fallbackAny: false, outLang: "" },
      ],
    });
    expect(hasErrors(validateServiceForm(valid(structureFromProgram(program))))).toBe(false);
  });

  it("tells whether the output already matches", () => {
    expect(structureMatches(valid(structureFromProgram(program)), program)).toBe(true);
    expect(structureMatches(valid(), program)).toBe(false);
    expect(structureMatches(valid({ ...structureFromProgram(program), pmtPid: "4096" }), program)).toBe(false);
    // Languages and the fallback switch are the user's choice: only numbers and kinds decide.
    const mine = structureFromProgram(program);
    mine.streams[2] = { ...mine.streams[2]!, lang: "por", fallbackAny: true };
    expect(structureMatches(valid(mine), program)).toBe(true);
  });
});

describe("PID map and event input", () => {
  const withInput = (extra: Record<string, unknown>) => valid({ inputs: [{ url: "udp://239.1.1.1:1234", timeoutSec: "", ...extra }] });

  it("leaves a plain input exactly as it was", () => {
    expect(formToService(valid()).inputs).toEqual([{ url: "udp://eth0@239.255.1.1:1234#pnr=100" }, { url: "mediamtx://respaldo", timeoutSec: 8 }]);
  });

  it("round-trips a map and an event window", () => {
    const service = formToService(withInput({
      map: [{ outPid: "257", inPid: "2001", lang: "", index: "" }, { outPid: "258", inPid: "", lang: "DEU", index: "1" }],
      liveEnabled: true, liveFrom: "2030-01-01T10:00", liveTo: "2030-01-01T12:30", liveTakeAfterSec: "0", liveHoldSec: "90",
    }));
    const input = service.inputs[0]!;
    expect(input.map).toEqual([{ outPid: 257, inPid: 2001 }, { outPid: 258, lang: "deu", index: 1 }]);
    expect(input.live).toMatchObject({ enabled: true, takeAfterSec: 0, holdSec: 90 });
    expect(new Date(input.live!.from!).getTime()).toBe(new Date("2030-01-01T10:00").getTime());
    const back = formToService(serviceToForm({ id: "x", ...service } as never));
    expect(back.inputs).toEqual(service.inputs);
  });

  it("omits the defaults of the event input so the agent applies its own", () => {
    const input = formToService(withInput({ liveEnabled: true })).inputs[0]!;
    expect(input.live).toEqual({ enabled: true });
  });

  it("catches mistakes in the map and the window", () => {
    const err = (extra: Record<string, unknown>) => validateServiceForm(withInput(extra)).inputs[0]!;
    expect(err({ map: [{ outPid: "999", inPid: "2001", lang: "", index: "" }] }).map).toBe("map-out-invalid");
    expect(err({ map: [{ outPid: "257", inPid: "2001", lang: "", index: "" }, { outPid: "257", inPid: "2002", lang: "", index: "" }] }).map).toBe("map-duplicate");
    expect(err({ map: [{ outPid: "257", inPid: "9000", lang: "", index: "" }] }).map).toBe("map-in-invalid");
    expect(err({ map: [{ outPid: "257", inPid: "", lang: "", index: "" }] }).map).toBe("map-empty");
    expect(err({ map: [{ outPid: "257", inPid: "", lang: "english", index: "" }] }).map).toBe("map-lang-invalid");
    expect(err({ liveEnabled: true, liveFrom: "2030-01-02T10:00", liveTo: "2030-01-01T10:00" }).live).toBe("live-window-invalid");
    expect(err({ liveEnabled: true, liveTakeAfterSec: "31" }).live).toBe("live-take-invalid");
    expect(err({ liveEnabled: true, liveHoldSec: "99999" }).live).toBe("live-hold-invalid");
    expect(err({ map: [{ outPid: "257", inPid: "2001", lang: "", index: "" }], liveEnabled: false }).live).toBeUndefined();
    const pass = validateServiceForm({ ...withInput({ map: [{ outPid: "257", inPid: "2001", lang: "", index: "" }] }), passthrough: true });
    expect(pass.inputs[0]!.map).toBe("map-passthrough");
  });
});

describe("audio language of the output", () => {
  it("saves the chosen language of each audio and leaves the rest following the source", () => {
    const f = valid();
    f.streams[1]!.outLang = "spa";
    f.streams[2]!.outLang = "none";
    const s = formToService(f);
    expect(s.profile.streams).toEqual([
      { pid: 256, kind: "video" },
      { pid: 257, kind: "audio", lang: "spa", fallbackAny: true, outLang: "spa" },
      { pid: 258, kind: "audio", lang: "eng", outLang: "none" },
    ]);
    expect(serviceToForm({ id: "x", ...s } as never).streams.map((st) => st.outLang)).toEqual(["", "spa", "none"]);
  });

  it("does not send a language for video or data", () => {
    const f = valid();
    f.streams[0]!.outLang = "spa";
    expect(formToService(f).profile.streams[0]).toEqual({ pid: 256, kind: "video" });
  });

  it("checks a typed code", () => {
    const f = valid();
    f.streams[1]!.outLang = "es";
    expect(validateServiceForm(f).streams[1]!.outLang).toBe("lang-invalid");
    expect(hasErrors(validateServiceForm(f))).toBe(true);
    f.streams[1]!.outLang = "GLG";
    expect(validateServiceForm(f).streams[1]!.outLang).toBeUndefined();
    expect(formToService(f).profile.streams[1]!.outLang).toBe("glg");
  });

  it("saves an input's language as map rules, merged with its PID map", () => {
    const f = valid({
      inputs: [{
        url: "file:///srv/salvapantallas.ts", timeoutSec: "",
        map: [{ outPid: "258", inPid: "2002", lang: "", index: "" }],
        langs: { "257": "spa", "258": "deu", "256": "eng", "999": "fra" },
      }],
    });
    const input = formToService(f).inputs[0]!;
    // 256 is the video and 999 is not in the structure: neither is sent.
    expect(input.map).toEqual([{ outPid: 258, inPid: 2002, outLang: "deu" }, { outPid: 257, outLang: "spa" }]);
    const back = serviceToForm({ id: "x", ...formToService(f) } as never).inputs[0]!;
    expect(back.map).toEqual([{ outPid: "258", inPid: "2002", lang: "", index: "" }]);
    expect(back.langs).toEqual({ "257": "spa", "258": "deu" });
  });

  it("an input that only chooses a language has no PID map", () => {
    const input = formToService(valid({ inputs: [{ url: "udp://239.1.1.1:1234", timeoutSec: "", langs: { "257": "spa", "258": "" } }] })).inputs[0]!;
    expect(input.map).toEqual([{ outPid: 257, outLang: "spa" }]);
    expect(serviceToForm({ id: "x", ...formToService(valid({ inputs: [{ url: "udp://239.1.1.1:1234", timeoutSec: "", langs: { "257": "spa" } }] })) } as never).inputs[0]!.map).toBeUndefined();
  });

  it("drops an input's languages in passthrough instead of blocking the save", () => {
    const f = valid({ passthrough: true, inputs: [{ url: "udp://239.1.1.1:1234", timeoutSec: "", langs: { "257": "spa" } }] });
    expect(validateServiceForm(f).inputs[0]!.map).toBeUndefined();
    expect(formToService(f).inputs[0]!.map).toBeUndefined();
  });

  it("checks an input's typed code", () => {
    const f = valid({ inputs: [{ url: "udp://239.1.1.1:1234", timeoutSec: "", langs: { "257": "xx" } }] });
    expect(validateServiceForm(f).inputs[0]!.map).toBe("map-lang-invalid");
  });
});
