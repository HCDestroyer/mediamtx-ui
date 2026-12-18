import { describe, expect, it } from "vitest";
import { exitsOf, sourceRouting, subnetOf } from "./sourceRouting";
import type { HostInterface } from "./types";

const iface = (name: string, addrs: string[], up = true) => ({ name, up, addrs, virtual: false, speedMbps: 1000 }) as unknown as HostInterface;

describe("source routing", () => {
  it("finds the exits, main route first, and which are covered", () => {
    const exits = exitsOf({
      rates: [iface("eth1", ["10.20.0.5/24", "fe80::1/64"]), iface("eth0", ["192.168.1.10/24"]), iface("docker0", ["172.17.0.1/16"]), iface("eth2", ["192.168.9.2/24"], false), iface("lo", ["127.0.0.1/8"])],
      exits: { defaults: [{ iface: "eth0", gateway: "192.168.1.1", metric: 100 }, { iface: "eth1", gateway: "10.20.0.1", metric: 200 }], rules: [{ from: "10.20.0.5", table: "101" }], rulesKnown: true },
    });
    expect(exits.map((e) => [e.iface, e.gateway, e.main, e.covered])).toEqual([["eth0", "192.168.1.1", true, false], ["eth1", "10.20.0.1", false, true]]);
    expect(exits[1]?.subnet).toBe("10.20.0.0/24");
  });

  it("writes one table and one rule per exit, now and for netplan", () => {
    const { now, netplan } = sourceRouting([
      { iface: "eth0", ip: "192.168.1.10", subnet: "192.168.1.0/24", gateway: "192.168.1.1" },
      { iface: "eth1", ip: "10.20.0.5", subnet: "10.20.0.0/24", gateway: "10.20.0.1" },
    ]);
    expect(now).toContain("sudo ip route replace default via 10.20.0.1 dev eth1 table 102");
    expect(now).toContain("sudo ip rule add from 192.168.1.10 table 101 priority 1101");
    expect(now).toContain("rp_filter=2");
    expect(netplan).toContain("    eth1:\n      routes:\n        - to: 10.20.0.0/24");
    expect(netplan).toContain("        - from: 10.20.0.5\n          table: 102");
  });

  it("computes networks", () => {
    expect(subnetOf("172.16.5.77/20")).toBe("172.16.0.0/20");
    expect(subnetOf("10.0.0.1/32")).toBe("10.0.0.1/32");
  });
});
