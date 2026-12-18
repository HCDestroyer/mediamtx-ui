/** A value with sorted keys and without the empty ones, so "" and absent, or the order of keys, are not a change. */
export function canonical(v: unknown): unknown {
  if (Array.isArray(v)) return v.map(canonical);
  if (v && typeof v === "object") {
    const out: Record<string, unknown> = {};
    for (const k of Object.keys(v).sort()) {
      const x = canonical((v as Record<string, unknown>)[k]);
      if (x === undefined || x === null || x === "" || (Array.isArray(x) && x.length === 0)) continue;
      if (typeof x === "object" && !Array.isArray(x) && Object.keys(x as object).length === 0) continue;
      out[k] = x;
    }
    return out;
  }
  return v;
}

/** Whether two settings say the same, whatever the order of their keys and wherever an empty value is left out. */
export const sameSettings = (a: unknown, b: unknown) => JSON.stringify(canonical(a)) === JSON.stringify(canonical(b));
