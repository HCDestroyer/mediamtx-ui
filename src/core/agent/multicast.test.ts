import { describe, expect, it } from "vitest";
import { bytesText, checkVerdict, gatewayUrl, lines, type CheckResult } from "./multicast";

describe("multicast helpers", () => {
  it("builds udpxy-style gateway addresses on the gateway's port", () => {
    expect(gatewayUrl(":4022", "10.0.0.2:9980", "239.10.0.5:1234")).toBe("http://10.0.0.2:4022/udp/239.10.0.5:1234");
    expect(gatewayUrl("0.0.0.0:8888", "nodo.local", "239.1.1.1:5000", true, "a b")).toBe("http://nodo.local:8888/rtp/239.1.1.1:5000?token=a%20b");
    expect(gatewayUrl("", "[fd00::1]:9980", "239.1.1.1:1234")).toBe("http://[fd00::1]:4022/udp/239.1.1.1:1234");
  });

  it("reads lists typed one per line or with commas", () => {
    expect(lines(" 10.0.0.0/24\n\n192.168.1.5, 172.16.0.1 ")).toEqual(["10.0.0.0/24", "192.168.1.5", "172.16.0.1"]);
  });

  it("judges a network check", () => {
    const base: CheckResult = { group: "239.1.1.1:1234", seconds: 5, firstMs: -1, datagrams: 0, packets: 0, kbps: 0, ccErrors: 0, rtp: false, sources: [] };
    expect(checkVerdict(base)).toBe("none");
    expect(checkVerdict({ ...base, datagrams: 10, firstMs: 5 })).toBe("ok");
    expect(checkVerdict({ ...base, datagrams: 10, test: { received: 9, lost: 1, lossPct: 10, delayMs: 0 } })).toBe("lossy");
    expect(checkVerdict({ ...base, datagrams: 10, ccErrors: 2 })).toBe("lossy");
  });

  it("writes byte counts briefly", () => {
    expect(bytesText(512)).toBe("512 B");
    expect(bytesText(3 * 1024 * 1024)).toBe("3.0 MB");
  });
});
