import { describe, expect, it } from "vitest";
import { attempts, fitPicture } from "./pictures";

describe("pictures", () => {
  it("lowers the quality before the size, and keeps the shape", () => {
    const all = attempts(4000, 3000, false, { maxWidth: 1920, maxHeight: 1080 });
    expect(all[0]).toEqual({ type: "image/jpeg", width: 1440, height: 1080, quality: 0.92 });
    expect(all[3]).toMatchObject({ width: 1440, quality: 0.66 });
    expect(all[4]).toMatchObject({ width: 1152, height: 864, quality: 0.92 });
    expect(all.length).toBeLessThan(80);
  });
  it("keeps what is seen through, and never makes a picture larger", () => {
    const all = attempts(300, 200, true, { maxWidth: 1920 });
    expect(all[0]).toEqual({ type: "image/png", width: 300, height: 200 });
    expect(all.every((a) => a.type === "image/png" && Math.max(a.width, a.height) >= 64)).toBe(true);
  });
  it("leaves alone what fits, and does not redraw a drawing", async () => {
    const limits = { maxBytes: 100, types: ["image/png", "image/svg+xml"] };
    const png = new File(["x".repeat(90)], "a.png", { type: "image/png" });
    expect(await fitPicture(png, limits)).toBe(png);
    expect(await fitPicture(new File(["x".repeat(200)], "a.svg", { type: "image/svg+xml" }), limits)).toBeNull();
    const moving = { maxBytes: 100, maxWidth: 10, types: ["image/gif"] };
    const gif = new File(["x".repeat(90)], "a.gif", { type: "image/gif" });
    expect(await fitPicture(gif, moving)).toBe(gif);
    expect(await fitPicture(new File(["x".repeat(200)], "a.gif", { type: "image/gif" }), moving)).toBeNull();
  });
});
