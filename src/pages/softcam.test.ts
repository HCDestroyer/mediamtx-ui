import { describe, expect, it } from "vitest";
import { toInput } from "./SoftcamPage";

describe("toInput", () => {
  it("sends a password and key only when they were typed", () => {
    const base = { id: " principal ", name: "", host: " h.example.net ", port: "59002", user: "u", password: "", key: "" };
    const kept = toInput(base);
    expect(kept).toEqual({ id: "principal", host: "h.example.net", port: 59002, user: "u" });
    expect("password" in kept || "key" in kept).toBe(false);
    const typed = toInput({ ...base, password: "p", key: " 0a0b " });
    expect(typed.password).toBe("p");
    expect(typed.key).toBe("0a0b");
  });
  it("turns an unreadable port into 0 so the agent refuses it", () => {
    expect(toInput({ id: "a", name: "", host: "h", port: "abc", user: "u", password: "p", key: "" }).port).toBe(0);
  });
});
