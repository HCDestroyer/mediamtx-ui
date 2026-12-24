import { describe, expect, it } from "vitest";
import { handshakeAge, isEndpoint, isIPv4Cidr, joinLink, looksLikeJoinCode, parseNetworkList, shortAge, shortBytes } from "./tunnels";

describe("tunnel helpers", () => {
  it("accepts IPv4 networks only", () => {
    expect(isIPv4Cidr("192.168.1.0/24")).toBe(true);
    expect(isIPv4Cidr("10.0.0.0/8")).toBe(true);
    expect(isIPv4Cidr("10.0.0.0/0")).toBe(false);
    expect(isIPv4Cidr("10.0.0.0/33")).toBe(false);
    expect(isIPv4Cidr("300.0.0.0/8")).toBe(false);
    expect(isIPv4Cidr("fd00::/64")).toBe(false);
    expect(isIPv4Cidr("10.0.0.1")).toBe(false);
  });

  it("splits a typed list and reports the bad entries", () => {
    expect(parseNetworkList("192.168.1.0/24, 10.0.0.0/8\n192.168.1.0/24 nope")).toEqual({
      networks: ["192.168.1.0/24", "10.0.0.0/8"],
      bad: ["nope"],
    });
    expect(parseNetworkList("  ")).toEqual({ networks: [], bad: [] });
  });

  it("checks endpoints", () => {
    expect(isEndpoint("")).toBe(true);
    expect(isEndpoint("vpn.example.com")).toBe(true);
    expect(isEndpoint("203.0.113.5:51820")).toBe(true);
    expect(isEndpoint("a b")).toBe(false);
    expect(isEndpoint("x;reboot")).toBe(false);
    expect(isEndpoint("-x")).toBe(false);
  });

  it("describes ages and sizes", () => {
    expect(handshakeAge(undefined, 100)).toBeNull();
    expect(handshakeAge(90, 100)).toBe(10);
    expect(shortAge(10)).toBe("10 s");
    expect(shortAge(240)).toBe("4 min");
    expect(shortAge(3 * 3600)).toBe("3 h");
    expect(shortAge(2 * 86400)).toBe("2 d");
    expect(shortBytes(512)).toBe("512 B");
    expect(shortBytes(1536)).toBe("1.5 KB");
    expect(shortBytes(200 * 1024 * 1024)).toBe("200 MB");
  });

  it("recognises a join code", () => {
    expect(looksLikeJoinCode(" nodo-wg1:abc")).toBe(true);
    expect(looksLikeJoinCode("[Interface]")).toBe(false);
    expect(joinLink("nodo-wg1:abc\n")).toBe("nodocabina://tunel?c=nodo-wg1:abc");
  });
});
