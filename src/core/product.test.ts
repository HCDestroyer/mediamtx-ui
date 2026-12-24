import { describe, expect, it } from "vitest";
import { productOf } from "./product";

describe("productOf", () => {
  it("follows the server in use", () => {
    expect(productOf("radio", undefined)).toBe("radio");
    expect(productOf("full", "radio")).toBe("nodo");
  });
  it("is the page's own until the server is known", () => {
    expect(productOf(null, "radio")).toBe("radio");
    expect(productOf(null, undefined)).toBe("nodo");
  });
});
