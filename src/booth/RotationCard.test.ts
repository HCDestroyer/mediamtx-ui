import { describe, expect, it } from "vitest";
import { hoursText } from "./RotationCard";

describe("hoursText", () => {
  it("joins hours in ranges", () => {
    expect(hoursText([12, 6, 7, 8])).toBe("06–08 h, 12 h");
    expect(hoursText([0, 23])).toBe("00 h, 23 h");
  });
  it("says a clock without hours takes the rest", () => {
    expect(hoursText([])).toBe("Las horas que no tiene otro reloj");
    expect(hoursText(undefined)).toBe("Las horas que no tiene otro reloj");
  });
});
