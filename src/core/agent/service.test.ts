import { describe, expect, it } from "vitest";
import { humanBytes, list, usageBy, type ServiceUsage } from "./service";

describe("service use", () => {
  it("reads bytes as people do", () => {
    expect(humanBytes(0)).toBe("0 B");
    expect(humanBytes(1500)).toBe("1,5 KB");
    expect(humanBytes(52_428_800_000)).toBe("52 GB");
  });

  it("adds the use by license, biggest first", () => {
    const rows: ServiceUsage[] = [
      { day: "2026-12-17", license: "a", nodo: "n1", server: "tv1", bytes: 100, sessions: 1 },
      { day: "2026-12-18", license: "b", nodo: "n2", server: "tv1", bytes: 500, sessions: 2 },
      { day: "2026-12-18", license: "a", nodo: "n1", server: "tv2", bytes: 300, sessions: 4 },
    ];
    expect(usageBy(rows, "license")).toEqual([{ id: "b", bytes: 500, sessions: 2 }, { id: "a", bytes: 400, sessions: 5 }]);
    expect(usageBy(rows, "server").map((r) => r.id)).toEqual(["tv1", "tv2"]);
  });
});

describe("service lists", () => {
  it("reads null as an empty list", async () => {
    expect(await list(Promise.resolve(null))).toEqual([]);
    expect(await list(Promise.resolve([1]))).toEqual([1]);
  });
});
