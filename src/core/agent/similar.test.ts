import { describe, expect, it } from "vitest";
import { likeness, mostAlike } from "./similar";

describe("similar names", () => {
  it("matches names that differ in tags, accents and small typos", () => {
    expect(likeness("MX: Canal Once", "Canal Once HD")).toBe(1);
    expect(likeness("Tele Antioquia", "teleantioquia.png")).toBe(1);
    expect(likeness("HBO Familia", "HBO Family")).toBeGreaterThan(0.75);
  });
  it("never matches different numbers", () => {
    expect(likeness("Canal 5", "Canal 7")).toBe(0);
    expect(likeness("ESPN", "ESPN 2")).toBe(0);
  });
  it("orders by likeness", () => {
    const logos = ["Cartoon", "Noticias 24 logo", "Noticia 24"];
    expect(mostAlike("NOTICIAS 24 FHD", logos, (s) => s)).toEqual(["Noticias 24 logo", "Noticia 24"]);
  });
});
