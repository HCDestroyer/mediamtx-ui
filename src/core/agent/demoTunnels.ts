import type { HttpResponse } from "../http";
import { isEndpoint, isIPv4Cidr } from "./tunnels";
import type { NodeMetrics, NodeMetricsPoint, NodeMetricsView, TunnelRemoteConfig, TunnelServerSettings, TunnelSite, TunnelSiteInput, TunnelSiteKind, TunnelView } from "./types";

const ok = (data: unknown, code = 200): HttpResponse => ({ status: code, ok: true, data });
const fail = (code: number, error: string): HttpResponse => ({ status: code, ok: false, data: { error } });

/** Keys of the demo: shaped like WireGuard keys, worth nothing. */
const fakeKey = (seed: number): string => btoa(String.fromCharCode(...Array.from({ length: 32 }, (_, i) => (seed * 31 + i * 7) & 255)));
const LAN = ["192.168.10.0/24"];

/** Túneles in the demo: the same answers as the agent, with a peer that comes up once it is created. */
export function createDemoTunnels(now: () => number) {
  let view: TunnelView = { mode: "", available: true, interface: "nodo-wg" };
  let seq = 0;

  const sec = () => Math.floor(now() / 1000);
  const config = (site: TunnelSite): TunnelRemoteConfig => {
    const endpoint = `${view.endpoint || view.endpointDetected}:${view.listenPort}`;
    const forward = `/ip firewall nat add chain=dstnat protocol=udp dst-port=${view.listenPort} action=dst-nat to-addresses=192.168.10.5 to-ports=${view.listenPort} comment="nodo-wg"`;
    const key = fakeKey(++seq);
    const text = site.kind === "nodo"
      ? `nodo-wg1:${btoa(JSON.stringify({ e: endpoint, demo: true }))}`
      : site.kind === "mikrotik"
        ? `/interface wireguard add name=nodo-wg mtu=1420 private-key="${key}"\n/ip address add address=${site.tunnelIP}/24 interface=nodo-wg\n/interface wireguard peers add interface=nodo-wg public-key="${view.publicKey}" endpoint-address=${view.endpoint || view.endpointDetected} endpoint-port=${view.listenPort} allowed-address=10.255.0.0/24 persistent-keepalive=25s`
        : `[Interface]\nPrivateKey = ${key}\nAddress = ${site.tunnelIP}/24\nMTU = 1420\n\n[Peer]\nPublicKey = ${view.publicKey}\nEndpoint = ${endpoint}\nAllowedIPs = 10.255.0.0/24\nPersistentKeepalive = 25\n`;
    return { kind: site.kind, text, portForward: forward, warning: view.endpoint ? undefined : "the detected address 192.168.10.5 is private: set the public address or name and forward the port" };
  };
  // A site of the demo shows traffic as soon as it exists.
  const live = (): TunnelView => ({
    ...view,
    sites: view.sites?.map((s) => ({ ...s, up: true, lastHandshake: sec() - 12, rxBytes: 52_428_800, txBytes: 734_003_200, rxMbps: 0.4, txMbps: 8.2, endpoint: "198.51.100.20:40112", registered: true })),
  });

  // An hour of made-up consumption: smooth waves, different for every node, the same on every call.
  const metrics = (): NodeMetricsView => {
    const every = 15;
    const count = 240;
    const end = sec() - (sec() % every);
    const wave = (seed: number, i: number, base: number, swing: number) =>
      Math.max(0, base + swing * Math.sin((i + seed * 17) / 9) + (swing / 3) * Math.sin((i * (seed + 2)) / 3.7));
    const series = (seed: number, host: boolean, tunnel: boolean): NodeMetricsPoint[] =>
      Array.from({ length: count }, (_, i) => {
        const p: NodeMetricsPoint = { t: end - (count - 1 - i) * every };
        if (host) {
          p.cpu = Math.min(100, wave(seed, i, 22 + seed * 6, 9));
          p.mem = Math.min(100, wave(seed, i / 6, 41 + seed * 4, 3));
          p.rxBps = wave(seed, i, 180e6 - seed * 30e6, 25e6);
          p.txBps = wave(seed + 1, i, 150e6 - seed * 25e6, 20e6);
        }
        if (tunnel) {
          p.tunRxBps = wave(seed, i, 8.2e6, 1.5e6);
          p.tunTxBps = wave(seed, i, 0.4e6, 0.1e6);
        }
        return p;
      });
    if (view.mode !== "server") return { intervalSec: every, windowSec: every * count, nodes: [] };
    const nodes: NodeMetrics[] = [{ id: "", name: "", kind: "nodo", self: true, reporting: true, points: series(0, true, false) }];
    (view.sites ?? []).forEach((site, n) => {
      const reporting = site.kind === "nodo";
      const points = series(n + 1, reporting, true);
      nodes.push({
        id: site.id, name: site.name, kind: site.kind, reporting, points,
        ...(reporting ? { last: { cpu: points[count - 1]!.cpu!, memUsedKB: 3_200_000, memTotalKB: 8_000_000, rxBps: points[count - 1]!.rxBps!, txBps: points[count - 1]!.txBps!, version: "demo" }, lastAt: end } : {}),
      });
    });
    return { intervalSec: every, windowSec: every * count, nodes };
  };

  return (method: string, path: string, body: unknown): HttpResponse => {
    if (path === "/api/v1/tunnels" && method === "GET") return ok(live());
    if (path === "/api/v1/tunnels/metrics" && method === "GET") return ok(metrics());
    if (path === "/api/v1/tunnels" && method === "DELETE") {
      view = { mode: "", available: true, interface: "nodo-wg" };
      return ok(view);
    }
    if (path === "/api/v1/tunnels/local-networks" && method === "GET") return ok({ networks: LAN });
    if (path === "/api/v1/tunnels/server" && method === "POST") {
      if (view.mode === "client") return fail(422, "this node is a client: leave the server first");
      const s = (body ?? {}) as TunnelServerSettings;
      if (s.endpoint !== undefined && !isEndpoint(s.endpoint)) return fail(422, "invalid endpoint");
      if (s.networks?.some((n) => !isIPv4Cidr(n))) return fail(422, "invalid network");
      if (s.networks?.some((n) => n.startsWith("10.255.0."))) return fail(422, "a network overlaps the tunnel subnet");
      view = {
        ...view,
        mode: "server",
        publicKey: view.publicKey ?? fakeKey(1),
        address: s.address || view.address || "10.255.0.1/24",
        listenPort: s.listenPort || view.listenPort || 51820,
        endpoint: s.endpoint ?? view.endpoint,
        endpointDetected: "192.168.10.5",
        endpointPrivate: true,
        networks: s.networks ?? LAN,
        networksAuto: !s.networks,
        sites: view.sites ?? [],
      };
      view.portForward = `/ip firewall nat add chain=dstnat protocol=udp dst-port=${view.listenPort} action=dst-nat to-addresses=192.168.10.5 to-ports=${view.listenPort} comment="nodo-wg"`;
      return ok(live());
    }
    if (path === "/api/v1/tunnels/sites" && method === "POST") {
      if (view.mode !== "server") return fail(422, "turn the server on first");
      const input = body as TunnelSiteInput;
      const name = (input.name ?? "").trim();
      if (!name || name.length > 40) return fail(422, "the name must have 1 to 40 characters");
      const kind: TunnelSiteKind = input.kind ?? "nodo";
      if (input.networks?.some((n) => !isIPv4Cidr(n))) return fail(422, "invalid network");
      if (input.networks?.some((n) => (view.networks ?? []).includes(n))) return fail(422, `${input.networks.find((n) => (view.networks ?? []).includes(n))} overlaps a network of this server`);
      const used = new Set((view.sites ?? []).map((s) => s.tunnelIP));
      let host = 2;
      while (used.has(`10.255.0.${host}`)) host++;
      const site: TunnelSite = {
        id: name.toLowerCase().replace(/[^a-z0-9]+/g, "-").replace(/^-|-$/g, "") || "site",
        name, kind, tunnelIP: `10.255.0.${host}`, networks: kind === "nodo" ? undefined : input.networks,
        registered: kind !== "nodo", up: false, rxBytes: 0, txBytes: 0, rxMbps: 0, txMbps: 0,
      };
      if ((view.sites ?? []).some((s) => s.id === site.id)) site.id += `-${host}`;
      view = { ...view, sites: [...(view.sites ?? []), site] };
      return ok({ site, config: config(site) }, 201);
    }
    const regen = /^\/api\/v1\/tunnels\/sites\/([^/]+)\/regenerate$/.exec(path);
    if (regen && method === "POST") {
      const site = view.sites?.find((s) => s.id === decodeURIComponent(regen[1] ?? ""));
      return site ? ok({ config: config(site) }) : fail(404, "no such site");
    }
    const one = /^\/api\/v1\/tunnels\/sites\/([^/]+)$/.exec(path);
    if (one && method === "DELETE") {
      const id = decodeURIComponent(one[1] ?? "");
      if (!view.sites?.some((s) => s.id === id)) return fail(404, "no such site");
      view = { ...view, sites: view.sites.filter((s) => s.id !== id) };
      return ok(live());
    }
    if (path === "/api/v1/tunnels/join" && method === "POST") {
      if (view.mode === "server") return fail(422, "this node is a server: turn it off before joining another");
      const { code, networks } = body as { code?: string; networks?: string[] };
      if (!(code ?? "").replace(/\s+/g, "").startsWith("nodo-wg1:")) return fail(422, "not a Nodo join code");
      if (networks?.some((n) => !isIPv4Cidr(n))) return fail(422, "invalid network");
      view = {
        mode: "client", available: true, interface: "nodo-wg", publicKey: fakeKey(9), address: "10.255.0.2/24",
        server: {
          allowed: ["10.255.0.0/24", "192.168.50.0/24"], announce: networks ?? LAN, autoNets: !networks, registered: true,
          up: true, lastHandshake: sec() - 5, endpoint: "203.0.113.7:51820", rxBytes: 1_048_576, txBytes: 2_097_152, rxMbps: 0.1, txMbps: 0.2,
        },
      };
      return ok(view);
    }
    if (path === "/api/v1/tunnels/client/networks" && method === "PUT") {
      if (view.mode !== "client" || !view.server) return fail(422, "this node has not joined a server");
      const { networks } = body as { networks: string[] | null };
      if (networks?.some((n) => !isIPv4Cidr(n))) return fail(422, "invalid network");
      view = { ...view, server: { ...view.server, announce: networks ?? LAN, autoNets: networks === null } };
      return ok(view);
    }
    return fail(404, "not found");
  };
}
