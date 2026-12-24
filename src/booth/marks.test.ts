import { describe, expect, it } from "vitest";
import type { Track } from "./api";
import { columnsOf, gainOf, marksAt, marksOf, moveMark, parseTime, timeText, viewOf } from "./marks";

const track: Track = { path: "a.mp3", duration: 200, analyzed: true, cueIn: 1.2, cueOut: 198, mix: 190, gain: -4, peak: -2, lufs: -12 };
const m = { in: 1.2, mix: 190, out: 198, trim: 0 };

describe("times", () => {
  it("writes and reads minutes, seconds and hundredths", () => {
    expect(timeText(205.4)).toBe("3:25,40");
    expect(timeText(59.999)).toBe("1:00,00");
    expect(parseTime("3:25,4")).toBeCloseTo(205.4);
    expect(parseTime(" 3:05.25 ")).toBeCloseTo(185.25);
    expect(parseTime("205")).toBe(205);
    for (const bad of ["", "a", "3:75", "1:2:3", "-4"]) expect(parseTime(bad)).toBeNull();
  });
});

describe("marks", () => {
  it("start from the ones by hand, else the measured ones, else the whole track", () => {
    expect(marksOf(track, 200)).toEqual(m);
    expect(marksOf({ ...track, marks: { in: 5, mix: 100, out: 110 } }, 200)).toEqual({ in: 5, mix: 100, out: 110, trim: 0 });
    expect(marksOf({ path: "b.mp3", duration: 10 }, 10)).toEqual({ in: 0, mix: 10, out: 10, trim: 0 });
  });
  it("move only as far as the others and the track let them", () => {
    expect(moveMark(m, "in", 5.004, 200).in).toBe(5);
    expect(moveMark(m, "in", 500, 200).in).toBe(189);
    expect(moveMark(m, "mix", 199, 200).mix).toBe(198);
    expect(moveMark(m, "mix", 100, 200).mix).toBe(168);
    expect(moveMark(m, "out", 500, 200).out).toBe(200);
    expect(moveMark({ in: 0, mix: 0.5, out: 0.5 }, "in", 0.4, 0.5).in).toBe(0);
  });
  it("are picked by nearness, together when they share a place", () => {
    const view = { from: 0, to: 200 };
    expect(marksAt(m, view, 1000, 8, 18)).toEqual(["in"]);
    expect(marksAt(m, view, 1000, 500, 18)).toEqual([]);
    expect(marksAt({ ...m, mix: 198 }, view, 1000, 985, 18)).toEqual(["mix", "out"]);
  });
});

describe("waveform", () => {
  it("shows the view around the marks, inside the track", () => {
    expect(viewOf("all", m, 200)).toEqual({ from: 0, to: 200 });
    expect(viewOf("start", m, 200)).toEqual({ from: 0, to: 10.2 });
    expect(viewOf("end", m, 200)).toEqual({ from: 184, to: 200 });
  });
  it("keeps the highest peak of each column", () => {
    const peaks = new Uint8Array([0, 255, 0, 0, 51, 0, 0, 0]);
    expect(columnsOf(peaks, 0.02, { from: 0, to: 0.16 }, 2)).toEqual([1, 0.2]);
    expect(columnsOf(peaks, 0.02, { from: 0.08, to: 0.1 }, 4)).toEqual([0.2, 0.2, 0.2, 0.2]);
  });
});

describe("gain", () => {
  it("never takes the highest sample over full scale", () => {
    expect(gainOf(track, 0)).toEqual({ db: -4, limited: false });
    expect(gainOf(track, 3)).toEqual({ db: -1, limited: false });
    expect(gainOf(track, 12)).toEqual({ db: 2, limited: true });
  });
});
