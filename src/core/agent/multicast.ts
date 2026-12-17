import type { AgentClient } from "./api";

/** Multicast plan (module `multicast`) and multicast to HTTP gateway (module `gateway`). */

export interface McChannel {
  id: string;
  name: string;
  number?: number;
  serviceId?: number;
  running: boolean;
  hidden: boolean;
  ip?: string;
  port?: number;
  manual?: boolean;
  on: boolean;
  others?: string[];
  lcn?: number;
  conflict?: string;
}

export interface McSettings {
  range: string;
  port: number;
  ttl: number;
  interface?: string;
  rtp: boolean;
  dscp: number;
  lcn?: boolean;
}

export interface McWarning { code: string; value?: string }

export interface McPlan extends McSettings {
  channels: McChannel[];
  warnings: McWarning[];
  capacity: number;
}

export interface GatewayConfig {
  listen: string;
  interface?: string;
  allowIps?: string[];
  extraGroups?: string[];
  maxClients?: number;
}

export interface GatewayView extends GatewayConfig {
  hasToken: boolean;
  listening: boolean;
  plan: boolean;
}

export interface TestStatus { active: boolean; group?: string; url?: string; kbps?: number; until?: number; packets?: number; error?: string; suggested?: string }

export interface CheckResult {
  group: string;
  interface?: string;
  seconds: number;
  firstMs: number;
  datagrams: number;
  packets: number;
  kbps: number;
  ccErrors: number;
  rtp: boolean;
  sources: string[];
  service?: string;
  provider?: string;
  lcn?: number;
  streams?: string[];
  test?: { received: number; lost: number; lossPct: number; delayMs: number };
}

/** How a check went, for the badge: nothing arrived, arrived with losses or errors, or clean. */
export function checkVerdict(r: CheckResult): "none" | "lossy" | "ok" {
  if (r.datagrams === 0) return "none";
  if ((r.test && r.test.lost > 0) || r.ccErrors > 0) return "lossy";
  return "ok";
}

export interface GatewayGroup { group: string; rtp: boolean; viewers: string[]; since: number; bytes: number; error?: string }

export function multicastApi(client: AgentClient) {
  const r = client.request.bind(client);
  return {
    plan: () => r<McPlan>("GET", "/api/v1/multicast"),
    saveSettings: (s: McSettings, reassign: boolean) => r<McPlan>("PUT", "/api/v1/multicast", { ...s, reassign }),
    setChannel: (id: string, change: { ip?: string; port?: number; on?: boolean }) => r<McChannel>("PUT", `/api/v1/multicast/channels/${encodeURIComponent(id)}`, change),
    setAll: (on: boolean) => r<McPlan>("POST", "/api/v1/multicast/all", { on }),
    exportCsv: () => r<string>("GET", "/api/v1/multicast/export.csv"),
    playlist: () => r<string>("GET", "/api/v1/multicast/playlist.m3u"),
    check: (group: string, iface: string, seconds: number) =>
      r<CheckResult>("POST", "/api/v1/multicast/check", { group, interface: iface, seconds }, (seconds + 10) * 1000),
    testStatus: () => r<TestStatus>("GET", "/api/v1/multicast/test"),
    startTest: (group: string, kbps: number, minutes: number) => r<TestStatus>("POST", "/api/v1/multicast/test", { group, kbps, minutes }),
    stopTest: () => r<TestStatus>("DELETE", "/api/v1/multicast/test"),
    gateway: () => r<GatewayView>("GET", "/api/v1/gateway"),
    saveGateway: (c: GatewayConfig) => r<GatewayView>("PUT", "/api/v1/gateway", c),
    rotateGatewayToken: () => r<{ token: string }>("POST", "/api/v1/gateway/token"),
    gatewayStatus: () => r<GatewayGroup[]>("GET", "/api/v1/gateway/status"),
  };
}

export type MulticastApi = ReturnType<typeof multicastApi>;

/** Lines of a textarea as a list, without blanks. */
export function lines(text: string): string[] {
  return text.split(/[\s,]+/).map((s) => s.trim()).filter(Boolean);
}

/** The gateway address of a group, as players and udpxy lists write it. */
export function gatewayUrl(listen: string, host: string, group: string, rtp = false, token = ""): string {
  const port = /:(\d+)$/.exec(listen.trim())?.[1] ?? "4022";
  const name = host.startsWith("[") ? host.slice(1, host.indexOf("]")) : host.split(":").length === 2 ? host.replace(/:\d+$/, "") : host;
  const shown = name.includes(":") ? `[${name}]` : name;
  return `http://${shown}:${port}/${rtp ? "rtp" : "udp"}/${group}${token ? `?token=${encodeURIComponent(token)}` : ""}`;
}

/** Bytes as a short human figure. */
export function bytesText(n: number): string {
  if (n < 1024) return `${n} B`;
  if (n < 1024 ** 2) return `${(n / 1024).toFixed(0)} KB`;
  if (n < 1024 ** 3) return `${(n / 1024 ** 2).toFixed(1)} MB`;
  return `${(n / 1024 ** 3).toFixed(2)} GB`;
}

/** Saves text as a file in the browser. */
export function download(name: string, text: string, type: string) {
  const url = URL.createObjectURL(new Blob([text], { type }));
  const a = document.createElement("a");
  a.href = url;
  a.download = name;
  a.click();
  setTimeout(() => URL.revokeObjectURL(url), 1000);
}
