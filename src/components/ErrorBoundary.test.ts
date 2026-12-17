import { describe, expect, it } from "vitest";
import { isChunkError } from "./ErrorBoundary";

describe("isChunkError", () => {
  it("tells a page whose files are gone from a bug", () => {
    expect(isChunkError(new TypeError("Failed to fetch dynamically imported module: http://x/assets/IptvPage-abc.js"))).toBe(true);
    expect(isChunkError(new TypeError("Importing a module script failed."))).toBe(true);
    expect(isChunkError(new Error("Unable to preload CSS for /assets/x.css"))).toBe(true);
    expect(isChunkError(new TypeError("Cannot read properties of undefined (reading 'map')"))).toBe(false);
  });
});
