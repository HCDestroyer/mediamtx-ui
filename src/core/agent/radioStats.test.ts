import { describe, expect, it } from "vitest";
import { addDays, axisTicks, dayMarks, rangeDays, statsCsv, statsRuns, statsSeries, type RadioAudience, type RadioStats } from "./radioStats";

const a = (at: string, average = 1, more: Partial<RadioAudience> = {}): RadioAudience => ({ at, average, peak: 2, sessions: 3, hours: average, measured: 3600, air: 1800, ...more });
const report = (from: string, to: string, more: Partial<RadioStats>): RadioStats => ({
  from, to, today: to, total: a(""), sessionMinutes: 1, days: [], byHour: [], players: [], outputs: [], ...more,
});

describe("a station's audience", () => {
  it("covers the days of each preset, today included", () => {
    expect(rangeDays("today", "2026-03-01")).toEqual({ from: "2026-03-01", to: "2026-03-01" });
    expect(rangeDays("yesterday", "2026-03-01")).toEqual({ from: "2026-02-28", to: "2026-02-28" });
    expect(rangeDays("7", "2026-03-01")).toEqual({ from: "2026-02-23", to: "2026-03-01" });
    expect(addDays("2026-12-31", 1)).toBe("2027-01-01");
  });

  it("draws a day by five minutes, two weeks by the hour and more by the day", () => {
    const day = statsSeries(report("2026-03-01", "2026-03-01", { slots: [a("15:05")] }));
    expect(day).toMatchObject({ step: 5, span: 1440 });
    expect(day.points[0]?.x).toBe(905);
    const week = statsSeries(report("2026-03-01", "2026-03-07", { hours: [a("2026-03-02 15")] }));
    expect(week).toMatchObject({ step: 60, span: 7 * 1440 });
    expect(week.points[0]?.x).toBe(1440 + 900);
    const month = statsSeries(report("2026-03-01", "2026-03-30", { hours: [a("2026-03-02 15")], days: [a("2026-03-03")] }));
    expect(month).toMatchObject({ step: 1440 });
    expect(month.points[0]?.x).toBe(2880);
  });

  it("breaks the line where the server was not counting", () => {
    const s = statsSeries(report("2026-03-01", "2026-03-01", { slots: [a("15:00"), a("15:05"), a("16:00")] }));
    expect(statsRuns(s).map((r) => r.length)).toEqual([2, 1]);
  });

  it("has round axes, with the dates at the start of their day", () => {
    expect(axisTicks(0)).toEqual([0, 1]);
    expect(axisTicks(3.2)).toEqual([0, 1, 2, 3, 4]);
    expect(axisTicks(51)).toEqual([0, 20, 40, 60]);
    expect(axisTicks(900)).toEqual([0, 500, 1000]);
    expect(axisTicks(8)).toEqual([0, 2, 4, 6, 8]);
    expect(dayMarks(1440, 8)).toEqual([0, 180, 360, 540, 720, 900, 1080, 1260]);
    expect(dayMarks(1440, 4)).toEqual([0, 360, 720, 1080]);
    expect(dayMarks(7 * 1440, 8)).toHaveLength(7);
    expect(dayMarks(30 * 1440, 8).map((x) => x / 1440)).toEqual([0, 4, 8, 12, 16, 20, 24, 28]);
  });

  it("goes to a spreadsheet by day or by hour", () => {
    const csv = statsCsv([a("2026-03-01", 1.234, { unique: 7 }), a("2026-03-01 05")], ["Día", "Hora", "Promedio", "Pico", "Escuchas", "Horas", "Distintos", "Al aire %"]);
    expect(csv).toBe("\uFEFFDía,Hora,Promedio,Pico,Escuchas,Horas,Distintos,Al aire %\r\n2026-03-01,,1.23,2,3,1.23,7,50\r\n2026-03-01,05:00,1,2,3,1,,50\r\n");
  });
});
