import { describe, expect, it } from "vitest";
import { nameInAddress, parseTarget } from "../../booth/api";
import { radioEndpoint, type RadioInput, type RadioSource, type RadioStationView } from "./radio";
import { boothsOf, boothState, cabinaAddress, pick, stationBody, withBooth } from "./radioConnect";

const main: RadioInput = { id: "main", name: "Estudio", password: "one", priority: 0 };
const second: RadioInput = { id: "cabina2", name: "Cabina 2", password: "two", priority: 10 };
const relay: RadioInput = { id: "cabina3", name: "Relevo", password: "", priority: 50, url: "http://radio.example/otra" };
const live = { onAir: false, listeners: 0, peak: 0, sessions: 0, bytesOut: 0, switches: 0, sources: [] as RadioSource[] };
const station = (id: string, inputs: RadioInput[]): RadioStationView => ({ id, name: id.toUpperCase(), inputs, live, listenPath: `/${id}-key` });

describe("which booth the connect screen shows", () => {
  it("offers every booth, never a relay: the station fetches that one by itself", () => {
    expect(boothsOf({ inputs: [main, relay, second] }).map((b) => b.id)).toEqual(["cabina2", "main"]);
    expect(pick([station("a", [main, relay])], "a", "").booth?.id).toBe("main");
    expect(pick([station("a", [relay])], "a", "").booth).toBeUndefined();
  });

  it("gives the details of the booth asked for, of the station asked for", () => {
    const list = [station("a", [main, second]), station("b", [{ ...main, password: "three" }])];
    expect(pick(list, "a", "main").booth?.password).toBe("one");
    expect(pick(list, "a", "cabina2").booth?.password).toBe("two");
    expect(pick(list, "b", "").booth?.password).toBe("three");
  });

  it("waits for a booth just made instead of showing another one's password", () => {
    const before = pick([station("a", [main])], "a", "cabina2");
    expect(before.booth).toBeUndefined();
    expect(before.booths).toHaveLength(1);
    expect(pick([station("a", [main, second])], "a", "cabina2").booth?.password).toBe("two");
    expect(pick([], "a", "").station).toBeUndefined();
  });
});

describe("one more booth", () => {
  it("goes over or under the others, with an id of its own", () => {
    const over = withBooth([main, second], " Móvil ", "over", "pw");
    expect(over.booth).toEqual({ id: "cabina3", name: "Móvil", password: "pw", priority: 20 });
    expect(over.inputs).toHaveLength(3);
    expect(withBooth([main, second], "Respaldo", "under", "pw").booth.priority).toBe(-10);
    expect(withBooth([], "Estudio", "over", "pw").booth.priority).toBe(0);
  });

  it("counts again from zero when the priorities reach the server's limit", () => {
    const { inputs, booth } = withBooth([{ ...main, priority: 1000 }, { ...second, priority: 995 }], "Móvil", "over", "pw");
    expect(inputs.map((i) => [i.id, i.priority])).toEqual([["cabina3", 20], ["main", 10], ["cabina2", 0]]);
    expect(booth.priority).toBe(20);
  });

  it("goes back to the server without the view's fields", () => {
    const body = stationBody({ ...station("a", [main]), genre: "Pop", outputPaths: {} });
    expect(body).toEqual({ id: "a", name: "A", genre: "Pop", inputs: [main] });
  });
});

describe("the address for Nodo Radio Cabina", () => {
  it("is one the program understands whole, by SRT and by Icecast", () => {
    const booth = { ...second, password: "a:b&c d" };
    const ep = radioEndpoint({ port: 9000, shoutcastPort: 0, srtPort: 8890 }, "http://radio.example");
    const got = cabinaAddress(ep, { id: "live", name: "Radio & Más" }, booth);
    expect(parseTarget(got.main)).toEqual({ protocol: "srt", host: "radio.example", port: "8890", mount: "live", password: "a:b&c d", meta: "9000" });
    expect(parseTarget(got.other ?? "")).toEqual({ protocol: "icecast", host: "radio.example", port: "9000", mount: "live", password: "a:b&c d" });
    expect(nameInAddress(got.main)).toBe("Radio & Más · Cabina 2");
    expect(nameInAddress(got.other ?? "")).toBe("Radio & Más · Cabina 2");
  });

  it("goes straight to the radio port, and by Icecast with SRT off", () => {
    const ep = radioEndpoint({ port: 8000, shoutcastPort: 0, srtPort: 0, publicUrl: "https://radio.example" }, "http://10.0.0.1:9980");
    const got = cabinaAddress(ep, { id: "live", name: "" }, main);
    expect(got.other).toBeUndefined();
    expect(parseTarget(got.main)).toMatchObject({ protocol: "icecast", host: "radio.example", port: "8000" });
  });
});

describe("how a booth is doing", () => {
  it("says when it arrives", () => {
    const src = { input: "main", name: "", since: "", bytes: 0, alive: true, onAir: true, priority: 0 } as RadioSource;
    const s = (sources: RadioSource[]) => ({ live: { ...live, sources } });
    expect(boothState(s([]), main)).toBe("waiting");
    expect(boothState(s([src]), main)).toBe("onAir");
    expect(boothState(s([src]), second)).toBe("waiting");
    expect(boothState(s([{ ...src, onAir: false }]), main)).toBe("ready");
    expect(boothState(s([{ ...src, onAir: false, alive: false }]), main)).toBe("stalled");
    expect(boothState(s([{ ...src, hold: true }]), main)).toBe("waiting");
  });
});
