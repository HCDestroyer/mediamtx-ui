import type { HostView } from "./types";

/** One way out of the machine: an interface with an IPv4 address, and the router behind it when known. */
export interface Exit {
  iface: string;
  /** The interface's address as CIDR, e.g. 192.168.20.10/24. */
  addr: string;
  ip: string;
  /** The interface's network, e.g. 192.168.20.0/24. */
  subnet: string;
  /** The router of this exit from the main table; "" when the interface has no default route of its own. */
  gateway: string;
  /** It holds the main default route (the lowest metric): replies leave by it unless a rule says otherwise. */
  main: boolean;
  /** A source rule already sends this address's traffic to its own table. */
  covered: boolean;
}

const SKIP = /^(lo|docker|veth|br-|virbr|cni|flannel|kube|tailscale|zt)/;

function ipToInt(ip: string): number {
  return ip.split(".").reduce((n, p) => (n << 8) + Number(p), 0) >>> 0;
}
function intToIp(n: number): string {
  return [24, 16, 8, 0].map((s) => (n >>> s) & 255).join(".");
}
export function isIPv4(s: string): boolean {
  const m = /^(\d{1,3})\.(\d{1,3})\.(\d{1,3})\.(\d{1,3})$/.exec(s.trim());
  return !!m && m.slice(1).every((p) => Number(p) <= 255);
}
export function subnetOf(cidr: string): string {
  const [ip = "0.0.0.0", len = "32"] = cidr.split("/");
  const bits = Math.min(32, Math.max(0, Number(len)));
  const mask = bits === 0 ? 0 : (0xffffffff << (32 - bits)) >>> 0;
  return `${intToIp((ipToInt(ip) & mask) >>> 0)}/${bits}`;
}

/** The exits of a host: every interface that is up with a routable IPv4 address, main route first. */
export function exitsOf(view: Pick<HostView, "rates" | "exits">): Exit[] {
  const defaults = view.exits?.defaults ?? [];
  const covered = new Set((view.exits?.rules ?? []).map((r) => r.from.split("/")[0] ?? ""));
  const out: Exit[] = [];
  for (const i of view.rates) {
    if (!i.up || SKIP.test(i.name)) continue;
    const addr = (i.addrs ?? []).find((a) => isIPv4(a.split("/")[0] ?? "") && !a.startsWith("127.") && !a.startsWith("169.254."));
    if (!addr) continue;
    const ip = addr.split("/")[0] ?? "";
    const route = defaults.find((d) => d.iface === i.name);
    out.push({ iface: i.name, addr, ip, subnet: subnetOf(addr), gateway: route?.gateway ?? "", main: defaults[0]?.iface === i.name, covered: covered.has(ip) });
  }
  return out.sort((a, b) => Number(b.main) - Number(a.main) || Number(!!b.gateway) - Number(!!a.gateway) || a.iface.localeCompare(b.iface));
}

/** The table each exit gets: 101, 102… in the order shown. */
export const exitTable = (index: number) => 101 + index;

/**
 * The commands that send each reply back through the router its request came in by: one table per exit with its own
 * default route, and a rule that picks the table by source address. "now" applies at once and is gone after a reboot;
 * "netplan" is what to add to each interface in /etc/netplan to keep it.
 */
export function sourceRouting(exits: Array<Pick<Exit, "iface" | "ip" | "subnet" | "gateway">>): { now: string; netplan: string } {
  const now: string[] = ["# Las respuestas salen por el router por el que entró cada pedido", "sudo sysctl -w net.ipv4.conf.all.rp_filter=2"];
  const plan: string[] = ["network:", "  version: 2", "  ethernets:"];
  exits.forEach((e, i) => {
    const table = exitTable(i);
    now.push(
      "",
      `# ${e.iface} (${e.ip}) por el router ${e.gateway}`,
      `sudo ip route replace ${e.subnet} dev ${e.iface} src ${e.ip} table ${table}`,
      `sudo ip route replace default via ${e.gateway} dev ${e.iface} table ${table}`,
      `sudo ip rule del from ${e.ip} table ${table} 2>/dev/null; sudo ip rule add from ${e.ip} table ${table} priority ${1000 + table}`,
    );
    plan.push(
      `    ${e.iface}:`,
      "      routes:",
      `        - to: ${e.subnet}`,
      "          scope: link",
      `          table: ${table}`,
      "        - to: default",
      `          via: ${e.gateway}`,
      `          table: ${table}`,
      "      routing-policy:",
      `        - from: ${e.ip}`,
      `          table: ${table}`,
      `          priority: ${1000 + table}`,
    );
  });
  now.push("", "sudo ip route flush cache");
  return { now: now.join("\n"), netplan: plan.join("\n") };
}
