import { describe, expect, it } from "vitest";
import { joinPieces } from "./talk";

const piece = (...v: number[]) => new Uint8Array(v).buffer;

describe("joinPieces", () => {
  it("keeps the order", () => {
    expect([...joinPieces([piece(1, 2), piece(3), piece(4, 5)])]).toEqual([1, 2, 3, 4, 5]);
  });
  it("leaves the oldest out when too many wait", () => {
    expect([...joinPieces([piece(1), piece(2), piece(3)], 2)]).toEqual([2, 3]);
  });
});
