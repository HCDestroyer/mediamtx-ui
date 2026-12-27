import { describe, expect, it } from "vitest";
import { byPriority, hasHls, embedCode, pageColor, encoderSetup, listenUrl, mountOf, newPassword, phoneLink, radioEndpoint, silentSources, since, linkError, outputName, canAddStation, recordError, recordedBytes, recordedSpan, recordingUrl, type RadioLicense, type RadioInput } from "./radio";

const input: RadioInput = { id: "main", name: "Estudio", password: "s3cretPass", priority: 0 };

describe("radio helpers", () => {
  it("reach the radio port on the panel's host, or at the public address", () => {
    const ep = radioEndpoint({ port: 8000, shoutcastPort: 0, srtPort: 8890 }, "http://10.0.0.1:9980");
    expect(ep).toEqual({ url: "http://10.0.0.1:8000", host: "10.0.0.1", port: 8000, shoutcastPort: 8001, srtPort: 8890, direct: "http://10.0.0.1:8000" });
    expect(listenUrl(ep, "/radio-live-abcdefghijklmnop")).toBe("http://10.0.0.1:8000/radio-live-abcdefghijklmnop");
    const pub = radioEndpoint({ port: 8000, shoutcastPort: -1, publicUrl: "https://radio.example" }, "http://10.0.0.1:9980");
    expect(pub).toEqual({ url: "https://radio.example", host: "radio.example", port: 443, shoutcastPort: 0, srtPort: 0, direct: "http://radio.example:8000" });
    expect(radioEndpoint({ port: 9000, shoutcastPort: 9100 }, "http://tv.example").shoutcastPort).toBe(9100);
  });

  it("show and address the recordings of the air", () => {
    expect(recordedSpan({ start: "15:00:00", seconds: 3599.6 })).toEqual({ from: "15:00", to: "16:00" });
    expect(recordedSpan({ start: "23:40:10", seconds: 1190 })).toEqual({ from: "23:40", to: "00:00" });
    expect(recordedBytes(128, 1)).toBe(1_382_400_000);
    expect(recordingUrl("http://10.0.0.1:9980", "live", "2026-01-02", "15-00-00.mp3", "9.ab")).toBe(
      "http://10.0.0.1:9980/api/v1/radio/recordings/live/2026-01-02/15-00-00.mp3?t=9.ab");
    expect(recordingUrl("", "live", "2026-01-02", "15-00-00.mp3", "9.ab", true)).toBe("/api/v1/radio/recordings/live/2026-01-02/15-00-00.mp3?dl=1&t=9.ab");
    expect(recordError("the disk is almost full")).toBe("el disco está casi lleno");
    expect(recordError("write /x: no space left on device")).toBe("el disco está casi lleno");
    expect(recordError("otra cosa")).toBe("otra cosa");
  });

  it("give each encoder program what it asks for", () => {
    const ep = radioEndpoint({ port: 8000, shoutcastPort: 0 }, "http://tv.example");
    // ZaraRadio speaks SHOUTcast v1: the base port, no mount point, only the password.
    expect(encoderSetup("zara", ep, "live", input)).toMatchObject({ type: "SHOUTcast", port: 8000, mount: "", user: "", password: "s3cretPass" });
    expect(encoderSetup("butt", ep, "live", input)).toMatchObject({ type: "Icecast 2", port: 8000, mount: "/live", user: "source" });
    expect(encoderSetup("ffmpeg", ep, "live", input).command).toContain("icecast://source:s3cretPass@tv.example:8000/live");
    const srt = encoderSetup("srt", { ...ep, srtPort: 8890 }, "live", input);
    expect(srt).toMatchObject({ port: 8890, streamId: "live:s3cretPass", url: "srt://tv.example:8890?streamid=live:s3cretPass" });
    expect(srt.command).toContain("-f mpegts");
    // A SHOUTcast port of its own: the encoder is given the port before it.
    const own = radioEndpoint({ port: 8000, shoutcastPort: 8010 }, "http://tv.example");
    expect(encoderSetup("zara", own, "live", input).port).toBe(8009);
    // Behind a web proxy the encoders still go straight to the radio port: the proxy does not pass them.
    const pub = radioEndpoint({ port: 8000, shoutcastPort: 0, publicUrl: "https://radio.example" }, "http://tv.example");
    expect(encoderSetup("butt", pub, "live", input)).toMatchObject({ host: "radio.example", port: 8000 });
    expect(encoderSetup("ffmpeg", pub, "live", input).command).toContain("@radio.example:8000/live");
    // SHOUTcast off: ZaraRadio uses Icecast 2.
    const off = radioEndpoint({ port: 8000, shoutcastPort: -1 }, "http://tv.example");
    expect(encoderSetup("zara", off, "live", input)).toMatchObject({ type: "Icecast 2", mount: "/live" });
  });

  it("give the phone app its link, straight to the radio port", () => {
    const ep = radioEndpoint({ port: 8000, shoutcastPort: 0, publicUrl: "https://radio.example" }, "http://tv.example");
    const u = new URL(phoneLink(ep, { id: "live", name: "Radio & Más" }, { ...input, password: "a+b&c d" }));
    expect(`${u.protocol}//${u.host || u.pathname.replace(/^\/\//, "")}`).toBe("nodocabina://emisora");
    expect(Object.fromEntries(u.searchParams)).toEqual({ v: "1", u: "http://radio.example:8000", m: "live", k: "a+b&c d", n: "Radio & Más", i: "main", b: "Estudio" });
    expect(radioEndpoint({ port: 8000, shoutcastPort: 0, publicUrl: "http://radio.example:9000" }, "http://tv.example").direct).toBe("http://radio.example:9000");
  });

  it("order inputs by priority, earlier first on a tie", () => {
    const list = [{ ...input, id: "a" }, { ...input, id: "b", priority: 10 }, { ...input, id: "c" }];
    expect(byPriority(list).map((i) => i.id)).toEqual(["b", "a", "c"]);
  });

  it("make mount points and passwords encoders accept", () => {
    expect(mountOf("Radio Ejemplo FM")).toBe("radio-ejemplo-fm");
    expect(mountOf("  Canción ñandú! ")).toBe("cancion-nandu");
    const p = newPassword();
    expect(p).toMatch(/^[A-Za-z0-9]{16}$/);
    expect(p).not.toMatch(/[0O1lI]/);
  });

  it("say how long ago", () => {
    const now = Date.parse("2026-12-23T12:00:00Z");
    expect(since("2026-12-23T11:59:30Z", now)).toBe("30 s");
    expect(since("2026-12-23T11:00:00Z", now)).toBe("1 h");
    expect(since(undefined, now)).toBe("");
  });
});

describe("hasHls", () => {
  it("needs MP3 or AAC somewhere", () => {
    const live = (format: "mp3" | "ogg") => ({ onAir: true, format, listeners: 0, peak: 0, sessions: 0, bytesOut: 0, switches: 0, sources: [] });
    expect(hasHls({ live: live("mp3") })).toBe(true);
    expect(hasHls({ live: live("ogg") })).toBe(false);
    expect(hasHls({ live: live("ogg"), outputs: [{ id: "a", codec: "opus", kbps: 48 }] })).toBe(false);
    expect(hasHls({ live: live("ogg"), outputs: [{ id: "a", codec: "aac", kbps: 48 }] })).toBe(true);
  });
});

describe("a station's public page", () => {
  it("takes a color however it is typed", () => {
    expect(pageColor("B8FF3D")).toBe("#b8ff3d");
    expect(pageColor(" #abc ")).toBe("#aabbcc");
    expect(["", "#12", "rojo", "#12345g"].map(pageColor)).toEqual(["", "", "", ""]);
  });
  it("goes into another website with its name safe inside the code", () => {
    expect(embedCode("http://radio.example:8000/escuchar/live", 'Radio "Uno" <1>', "oscuro"))
      .toBe('<iframe src="http://radio.example:8000/escuchar/live/mini?tema=oscuro" title="Radio &quot;Uno&quot; &lt;1>" width="100%" height="96" style="border:0;border-radius:20px" allow="autoplay"></iframe>');
    expect(embedCode("http://radio.example/escuchar/live", "Uno", "")).toContain('src="http://radio.example/escuchar/live/mini"');
  });
});

describe("silentSources", () => {
  it("lists the booths quiet for too long, never the waiting audio", () => {
    const base = { name: "", since: "", bytes: 0, alive: true, onAir: false, priority: 0 };
    const got = silentSources([
      { ...base, input: "main", silent: true },
      { ...base, input: "booth" },
      { ...base, input: "", hold: true, silent: true },
    ]);
    expect(got.map((s) => s.input)).toEqual(["main"]);
  });
});

describe("linkError", () => {
  it("says the agent's link errors in Spanish, and keeps unknown ones", () => {
    expect(linkError("wrong user or password")).toBe("usuario o contraseña incorrectos");
    expect(linkError('the server answered "HTTP/1.0 404 Not Found"')).toBe("el servidor respondió «HTTP/1.0 404 Not Found»");
    expect(linkError("dial tcp 10.0.0.1:8000: connect: connection refused")).toBe("el servidor rechazó la conexión");
    expect(linkError("something new")).toBe("something new");
    expect(linkError(undefined)).toBe("");
  });
});

describe("outputName", () => {
  it("names a quality the way people say it", () => {
    expect(outputName({ codec: "aac", kbps: 48, mono: true }, "mono")).toBe("AAC 48 kbps · mono");
    expect(outputName({ codec: "opus", kbps: 32 }, "mono")).toBe("Opus 32 kbps");
  });
});

describe("canAddStation", () => {
  const lic = (mode: RadioLicense["mode"], stations: number, used: number): RadioLicense => ({
    mode, limits: { stations, listeners: 10, outputs: 1 }, demo: { stations: 1, listeners: 10, outputs: 1 }, canCheck: true,
    used: { stations: used, listeners: 0, outputs: 0 },
  });
  it("follows the license's station limit, and refuses while it lapsed", () => {
    expect(canAddStation(null)).toBe(true);
    expect(canAddStation(lic("demo", 1, 0))).toBe(true);
    expect(canAddStation(lic("demo", 1, 1))).toBe(false);
    expect(canAddStation(lic("active", 0, 40))).toBe(true);
    expect(canAddStation(lic("lapsed", 5, 1))).toBe(false);
  });
});
