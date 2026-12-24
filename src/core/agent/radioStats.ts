import { csvText } from "./iptv";

/** What an amount of time of a station's audience adds up to. */
export interface RadioAudience {
  /** "2026-01-02", "2026-01-02 15", "15:05" or "15"; absent in the totals. */
  at?: string;
  /** Average listeners at once while the server counted. */
  average: number;
  peak: number;
  sessions: number;
  /** Hours listened, everyone's added up. */
  hours: number;
  /** Seconds the server counted, and the station was on the air. */
  measured: number;
  air: number;
  /** Different listeners; only for a day. */
  unique?: number;
}

export interface RadioShare {
  /** "" when it is unknown. */
  name: string;
  hours: number;
}

export interface RadioStats {
  from: string;
  to: string;
  /** The server's date. */
  today: string;
  total: RadioAudience;
  peakAt?: string;
  sessionMinutes: number;
  days: RadioAudience[];
  /** Every hour, for a range of up to 92 days. */
  hours?: RadioAudience[];
  /** Every five minutes of a single day. */
  slots?: RadioAudience[];
  byHour: RadioAudience[];
  players: RadioShare[];
  outputs: RadioShare[];
}

export type StatsRange = "today" | "yesterday" | "7" | "30" | "90" | "365" | "custom";

/** A date some days later (or before), "2026-01-02" to "2026-01-02". */
export function addDays(day: string, n: number): string {
  const d = new Date(`${day}T00:00:00Z`);
  d.setUTCDate(d.getUTCDate() + n);
  return d.toISOString().slice(0, 10);
}

/** The days a preset covers, today included. */
export function rangeDays(range: Exclude<StatsRange, "custom">, today: string): { from: string; to: string } {
  if (range === "today") return { from: today, to: today };
  if (range === "yesterday") return { from: addDays(today, -1), to: addDays(today, -1) };
  return { from: addDays(today, 1 - Number(range)), to: today };
}

/** This device's date, until the server says its own. */
export function localDay(now = new Date()): string {
  const two = (n: number) => String(n).padStart(2, "0");
  return `${now.getFullYear()}-${two(now.getMonth() + 1)}-${two(now.getDate())}`;
}

export interface StatsPoint {
  /** Minutes from the start of the range. */
  x: number;
  data: RadioAudience;
}

export interface StatsSeries {
  points: StatsPoint[];
  /** Minutes each point covers, and the whole range does. */
  step: number;
  span: number;
}

const dayMinutes = 1440;
const daysBetween = (a: string, b: string) => Math.round((Date.parse(`${b}T00:00:00Z`) - Date.parse(`${a}T00:00:00Z`)) / 86400000);

/** The line of a report: every five minutes for a day, by the hour up to two weeks, by the day beyond. */
export function statsSeries(s: RadioStats): StatsSeries {
  const days = daysBetween(s.from, s.to) + 1;
  const span = days * dayMinutes;
  if (days === 1) {
    const at = (t: string) => Number(t.slice(0, 2)) * 60 + Number(t.slice(3, 5));
    return { step: 5, span, points: (s.slots ?? []).map((a) => ({ x: at(a.at ?? ""), data: a })) };
  }
  if (days <= 14 && s.hours) {
    return { step: 60, span, points: s.hours.map((a) => ({ x: daysBetween(s.from, (a.at ?? "").slice(0, 10)) * dayMinutes + Number((a.at ?? "").slice(11, 13)) * 60, data: a })) };
  }
  return { step: dayMinutes, span, points: s.days.map((a) => ({ x: daysBetween(s.from, a.at ?? "") * dayMinutes, data: a })) };
}

/** Runs of points with nothing missing between them: the line breaks where the server was not counting. */
export function statsRuns(s: StatsSeries): StatsPoint[][] {
  const out: StatsPoint[][] = [];
  for (const p of s.points) {
    const last = out[out.length - 1];
    const prev = last?.[last.length - 1];
    if (last && prev && p.x - prev.x <= s.step * 1.5) last.push(p);
    else out.push([p]);
  }
  return out;
}

/** Up to five round values from 0 to above the largest one, a whole listener apart at least. */
export function axisTicks(max: number): number[] {
  let step = 1;
  for (let unit = 1; max > step * 4; unit *= 10) {
    step = [unit, 2 * unit, 5 * unit].find((s) => max <= s * 4) ?? 10 * unit;
  }
  return Array.from({ length: Math.max(1, Math.ceil(max / step)) + 1 }, (_, i) => i * step);
}

/** Where the time axis has its texts, in minutes: every few hours of a day, or at the start of some of the days. */
export function dayMarks(span: number, most: number): number[] {
  const unit = span <= dayMinutes ? 180 : dayMinutes;
  const step = unit * Math.ceil(span / unit / most);
  return Array.from({ length: Math.ceil(span / step) }, (_, i) => i * step);
}

/** A report for a spreadsheet; the shares of the time on the air are 0 to 100. */
export function statsCsv(rows: readonly RadioAudience[], header: readonly string[]): string {
  const n = (v: number) => String(Math.round(v * 100) / 100);
  const lines = rows.map((a) => {
    const at = a.at ?? "";
    return [
      at.slice(0, 10), at.length > 10 ? `${at.slice(11, 13)}:00` : "", n(a.average), a.peak, a.sessions, n(a.hours), a.unique ?? "",
      a.measured ? n((100 * a.air) / a.measured) : "",
    ].join(",");
  });
  return `\uFEFF${[header.map(csvText).join(","), ...lines].join("\r\n")}\r\n`;
}
