import { describe, expect, it } from "vitest";
import { formatMoney, parseMoney } from "./iptv";

describe("money in the panel", () => {
  it("writes cents with the currency's symbol", () => {
    expect(formatMoney(15000)).toBe("Q 150.00");
    expect(formatMoney(123456789, "USD")).toBe("US$ 1,234,567.89");
    expect(formatMoney(-500)).toBe("-Q 5.00");
    expect(formatMoney(5, "HNL")).toBe("HNL 0.05");
  });

  it("reads what a person types at the front desk", () => {
    expect(parseMoney("150")).toBe(15000);
    expect(parseMoney("150.5")).toBe(15050);
    expect(parseMoney("Q 1,500.25")).toBe(150025);
    expect(parseMoney("150,50")).toBe(15050);
    expect(parseMoney("")).toBeNull();
    expect(parseMoney("12.345")).toBeNull();
    expect(parseMoney("-5")).toBeNull();
    expect(parseMoney("abc")).toBeNull();
  });
});
