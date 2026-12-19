// How alike two channel names are, the way Nodo's migration and logo matching compare them: lower case, no accents,
// no quality tags or file extensions, also without a short leading or trailing tag (a country, "TV"), and never across
// different numbers ("Canal 5" is not "Canal 7"). The score is the Dice coefficient of letter pairs, from 0 to 1.

const DROP = new Set(["hd", "fhd", "sd", "uhd", "4k", "hevc", "h264", "h265", "hq", "lq", "backup", "bk", "logo", "png", "jpg", "jpeg", "svg", "webp", "gif"]);

export function nameWords(s: string): string[] {
  return s.toLowerCase().normalize("NFD").replace(/\p{Mn}/gu, "").split(/[^\p{L}\p{N}]+/u).filter((w) => w && !DROP.has(w));
}

const digitsOf = (words: string[]) => (words.join(" ").match(/\d+/g) ?? []).join(" ");
const shortTag = (w: string) => w.length <= 3 && /^\p{L}+$/u.test(w);

function forms(words: string[]): string[] {
  const out = [words.join("")];
  const n = words.length;
  if (n > 1 && shortTag(words[0]!)) out.push(words.slice(1).join(""));
  if (n > 1 && shortTag(words[n - 1]!)) out.push(words.slice(0, -1).join(""));
  if (n > 2 && shortTag(words[0]!) && shortTag(words[n - 1]!)) out.push(words.slice(1, -1).join(""));
  return out;
}

function dice(a: string, b: string): number {
  if (a === b) return 1;
  if (a.length < 3 || b.length < 3) return 0;
  const pairs = new Map<string, number>();
  for (let i = 0; i + 1 < a.length; i++) pairs.set(a.slice(i, i + 2), (pairs.get(a.slice(i, i + 2)) ?? 0) + 1);
  let shared = 0;
  for (let i = 0; i + 1 < b.length; i++) {
    const k = b.slice(i, i + 2);
    const n = pairs.get(k) ?? 0;
    if (n > 0) {
      shared++;
      pairs.set(k, n - 1);
    }
  }
  return (2 * shared) / (a.length - 1 + b.length - 1);
}

/** How alike two names are, from 0 to 1. */
export function likeness(a: string, b: string): number {
  const wa = nameWords(a), wb = nameWords(b);
  if (digitsOf(wa) !== digitsOf(wb)) return 0;
  let best = 0;
  for (const x of forms(wa)) for (const y of forms(wb)) if (x && y) best = Math.max(best, dice(x, y));
  return best;
}

/** The items whose name is like `name` (at least `min`), most alike first. */
export function mostAlike<T>(name: string, items: T[], nameOf: (t: T) => string, min = 0.6): T[] {
  return items.map((t) => ({ t, s: likeness(name, nameOf(t)) })).filter((x) => x.s >= min).sort((a, b) => b.s - a.s).map((x) => x.t);
}
