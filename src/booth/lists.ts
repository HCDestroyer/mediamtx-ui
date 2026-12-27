import type { AdSpot } from "./api";

/** The list with one of its elements at another place. */
export function moved<T>(list: T[], from: number, to: number): T[] {
  const out = [...list];
  const [x] = out.splice(from, 1);
  out.splice(to, 0, x as T);
  return out;
}

/** The hours written in a field («8:00, 08.30 9»), as HH:MM in order; `bad` is the first one that is none. */
export function parseTimes(text: string): { times: string[]; bad?: string } {
  const times = new Set<string>();
  for (const word of text.split(/[\s,;]+/).filter(Boolean)) {
    const m = /^(\d{1,2})(?:[:.h](\d{2}))?$/.exec(word);
    if (!m || Number(m[1]) > 23 || Number(m[2] ?? 0) > 59) return { times: [], bad: word };
    times.add(`${m[1]!.padStart(2, "0")}:${m[2] ?? "00"}`);
  }
  return { times: [...times].sort() };
}

/** A day as YYYY-MM-DD in the computer's own time. */
export function isoDay(d: Date): string {
  return `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, "0")}-${String(d.getDate()).padStart(2, "0")}`;
}

/** YYYY-MM-DD as people here write it. */
export function dayText(iso: string): string {
  const [y, m, d] = iso.split("-");
  return `${d}/${m}/${y}`;
}

export type ReportRange = "today" | "week" | "month" | "last";

/** The first and last day of the report's shortcuts. */
export function rangeDays(range: ReportRange, now: Date): { from: string; to: string } {
  const at = (y: number, m: number, d: number) => isoDay(new Date(y, m, d));
  const [y, m, d] = [now.getFullYear(), now.getMonth(), now.getDate()];
  switch (range) {
    case "today": return { from: at(y, m, d), to: at(y, m, d) };
    case "week": return { from: at(y, m, d - 6), to: at(y, m, d) };
    case "month": return { from: at(y, m, 1), to: at(y, m, d) };
    case "last": return { from: at(y, m - 1, 1), to: at(y, m, 0) };
  }
}

/** Whether a spot plays on a day, and why not. */
export function spotState(s: AdSpot, today: string): "running" | "waiting" | "over" | "off" {
  if (s.disabled) return "off";
  if (s.from && today < s.from) return "waiting";
  if (s.to && today > s.to) return "over";
  return "running";
}

/** Whether two names are the same category: capitals make no difference. */
export function isCategory(a: string | undefined, b: string): boolean {
  return a !== undefined && a.toLowerCase() === b.toLowerCase();
}

/** What to save of the songs marked (true) and unmarked (false) in a category. */
export function categoryChanges(marked: Map<string, boolean>): { add: string[]; remove: string[] } {
  const all = [...marked];
  return { add: all.filter(([, v]) => v).map(([p]) => p), remove: all.filter(([, v]) => !v).map(([p]) => p) };
}
