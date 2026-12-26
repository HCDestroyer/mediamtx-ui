// Project rules that a test can hold (see CLAUDE.md): small files, and the panel's controls from HeroUI.
import { execFileSync } from "node:child_process";
import { readFileSync } from "node:fs";
import { describe, expect, it, vi } from "vitest";

/** No file of our own code may pass this many lines: past it, split it by theme. */
export const MAX_LINES = 800;

const CODE = /\.(go|ts|tsx|js|cjs|mjs|kt|kts|css|sh)$/;

/** Not ours or not written by hand: vendored code, built output, and tv.js (generated from agent/modules/iptv/tvsrc). */
const NOT_OURS = [
  /^agent\/third_party\//,
  /^agent\/internal\/web\/dist\//,
  /\.min\.js$/,
  /^agent\/modules\/iptv\/tv\/qrcode\.js$/,
  /^agent\/modules\/iptv\/tv\/tv\.js$/,
];

/**
 * Files still over the limit, each with the size it may not pass while it waits to be split. Splitting them needs a
 * redesign, not a move: WatchScreen is one composable of about 1100 lines, and the rest of AppModel uses its private
 * state. Lower a ceiling when a file shrinks; remove the entry once it is under MAX_LINES.
 */
const PENDING: Record<string, number> = {
  "apps/android/app/src/main/java/com/nodo/tv/ui/Watch.kt": 1218,
  "apps/android/app/src/main/java/com/nodo/tv/ui/AppModel.kt": 1081,
};

const tracked = (): string[] =>
  execFileSync("git", ["ls-files", "-z"], { encoding: "utf8", maxBuffer: 64 << 20 }).split("\0").filter(Boolean);

const lines = (text: string) => text.split("\n").length - (text.endsWith("\n") ? 1 : 0);

/** Native form controls in a .tsx file, unless a `native:` comment on that line or the one above says why. */
export function nativeControls(text: string): number[] {
  const rows = text.split("\n");
  const found: number[] = [];
  rows.forEach((row, i) => {
    if (/<(button|input|select|textarea)(\s|>|$)/.test(row) && !/native:/.test(row) && !/native:/.test(rows[i - 1] ?? "")) found.push(i + 1);
  });
  return found;
}

// These read every file of the repository: a slow disk is no reason to fail.
vi.setConfig({ testTimeout: 30_000 });

describe("project rules", () => {
  const files = tracked();

  it(`no file of our own code passes ${MAX_LINES} lines`, () => {
    const big = files
      .filter((f) => CODE.test(f) && !NOT_OURS.some((r) => r.test(f)))
      .map((f) => ({ f, n: lines(readFileSync(f, "utf8")) }))
      .filter(({ f, n }) => n > (PENDING[f] ?? MAX_LINES))
      .map(({ f, n }) => `${f}: ${n} lines`);
    expect(big, `split these by theme into files under ${MAX_LINES} lines`).toEqual([]);
  });

  it("the files waiting to be split are still there and still over the limit", () => {
    for (const [f, ceiling] of Object.entries(PENDING)) {
      const n = lines(readFileSync(f, "utf8"));
      expect(n, `${f} is under ${MAX_LINES} lines now: remove it from PENDING`).toBeGreaterThan(MAX_LINES);
      expect(n).toBeLessThanOrEqual(ceiling);
    }
  });

  it("the panel uses HeroUI controls, not native ones", () => {
    const native = files
      .filter((f) => /^src\/.*\.tsx$/.test(f))
      .flatMap((f) => nativeControls(readFileSync(f, "utf8")).map((n) => `${f}:${n}`));
    expect(native, "use @heroui/react (Button, Checkbox, Select, ToggleButtonGroup, Tabs, Link…), or justify with a `native:` comment").toEqual([]);
  });

  it("the native-control check sees controls and accepts a justified one", () => {
    expect(nativeControls('<div>\n  <button type="button">x</button>\n</div>')).toEqual([2]);
    expect(nativeControls('<input type="checkbox" />')).toEqual([1]);
    expect(nativeControls("<button\n  type=\"button\">x</button>")).toEqual([1]);
    expect(nativeControls("{/* native: hidden file picker */}\n<input type=\"file\" hidden />")).toEqual([]);
    expect(nativeControls("<Button>x</Button>\n<Input />\n<buttonish>")).toEqual([]);
  });
});
