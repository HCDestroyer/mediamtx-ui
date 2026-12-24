import { describe, expect, it } from "vitest";
import { dayText, isoDay, moved, parseTimes, rangeDays, spotState } from "./lists";
import { engineError } from "./common";

describe("the booth's lists and advertising", () => {
  it("reads the hours of a break however they are written", () => {
    expect(parseTimes("9:00, 08.30 8  21h15,08:00").times).toEqual(["08:00", "08:30", "09:00", "21:15"]);
    expect(parseTimes("")).toEqual({ times: [] });
    expect(parseTimes("08:00 24:00").bad).toBe("24:00");
    expect(parseTimes("8:5").bad).toBe("8:5");
  });
  it("knows the days of the report's shortcuts", () => {
    const now = new Date(2027, 0, 3, 23, 30);
    expect(rangeDays("today", now)).toEqual({ from: "2027-01-03", to: "2027-01-03" });
    expect(rangeDays("week", now)).toEqual({ from: "2026-12-28", to: "2027-01-03" });
    expect(rangeDays("month", now)).toEqual({ from: "2027-01-01", to: "2027-01-03" });
    expect(rangeDays("last", now)).toEqual({ from: "2026-12-01", to: "2026-12-31" });
    expect(dayText(isoDay(now))).toBe("03/01/2027");
  });
  it("says whether a spot runs, both days included", () => {
    const s = { id: "a", advertiser: "x", name: "x", path: "x", from: "2026-12-10", to: "2026-12-20" };
    expect(["2026-12-09", "2026-12-10", "2026-12-20", "2026-12-21"].map((d) => spotState(s, d))).toEqual(["waiting", "running", "running", "over"]);
    expect(spotState({ ...s, disabled: true }, "2026-12-10")).toBe("off");
  });
  it("moves an element", () => {
    expect(moved(["a", "b", "c"], 2, 0)).toEqual(["c", "a", "b"]);
  });
  it("puts the program's errors in words", () => {
    expect(engineError("no file at D:\\Cuñas\\x.mp3")).toBe("No hay ningún archivo en D:\\Cuñas\\x.mp3");
    expect(engineError("the event of 10:00 plays this list: change that event first")).toContain("evento");
    expect(engineError("the break has no spots for today")).toContain("vigente");
    expect(engineError("the list is an M3U, M3U8 or PLS file")).toContain("PLS");
    expect(engineError("the title file of a cloud booth is a .txt")).toContain(".txt");
  });
});
