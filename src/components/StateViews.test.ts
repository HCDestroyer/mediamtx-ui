import { describe, expect, it } from "vitest";
import { AgentError } from "../core/agent/api";
import { problemOf } from "./StateViews";

describe("what went wrong, in plain words", () => {
  it("tells a server that does not answer from one that refuses", () => {
    expect(problemOf(new AgentError(0, "offline", null)).kind).toBe("offline");
    expect(problemOf(new AgentError(503, "down", "restarting")).kind).toBe("offline");
    expect(problemOf(new TypeError("Failed to fetch")).kind).toBe("offline");
    expect(problemOf(new AgentError(403, "no", "your role (support) cannot do this")).kind).toBe("forbidden");
    expect(problemOf(new AgentError(401, "no", null)).kind).toBe("session"); // the saved sign-in stopped working
    expect(problemOf(new AgentError(403, "no", null)).kind).toBe("forbidden");
  });

  it("keeps the server's reason for support, and nothing invented", () => {
    expect(problemOf(new AgentError(500, "boom", "database is locked"))).toEqual({ kind: "error", detail: "database is locked" });
    expect(problemOf(new AgentError(500, "boom", null))).toEqual({ kind: "error", detail: undefined });
    expect(problemOf("weird").kind).toBe("error");
  });
});
