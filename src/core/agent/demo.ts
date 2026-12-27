import { demoBondedLink } from "./bonded";
import type { HttpRequest, HttpResponse, Transport } from "../http";
import { DEFAULT_PLAY_CONFIG, validatePlayConfig } from "./play";
import { createDemoTunnels } from "./demoTunnels";
import { createDemoLanding } from "./demoLanding";
import { demoRestream } from "./demoRestream";
import { createDemoVideos } from "./demoVideos";
import type {
  AgentUser,
  SoftcamServerInput,
  SoftcamServerPublic,
  SoftcamState,
  DvbAdapter,
  DvbView,
  AgentMapRule, AgentCompat, AuditEntry, BinariesState, LinkStats, HostView, MtxConfigState, PlayClient, PlayConfig, ProcessStatus, AgentEvent, AgentInputStatus, AgentMapEntry, AgentProfile, AgentProgram, AgentService, AgentStatus, AgentView, SlateSettings, SlateState,
} from "./types";

/** Agent URL of the demo server; the demo transport answers by path and ignores the host. */
export const DEMO_AGENT_URL = "https://agent.demo.nodo.invalid";
export const DEMO_AGENT_TOKEN = "demo";

/** Two sources of the same channel with other PIDs and the audio languages in another order. */
const PROGRAMS: AgentProgram[] = [
  {
    number: 100, pmtPid: 4096, pcrPid: 1331, version: 0,
    streams: [
      { pid: 1331, type: 27, kind: "video", codec: "h264" },
      { pid: 1332, type: 15, kind: "audio", codec: "aac", lang: "eng" },
      { pid: 1333, type: 15, kind: "audio", codec: "aac", lang: "spa" },
    ],
  },
  {
    number: 7, pmtPid: 4000, pcrPid: 2000, version: 3,
    streams: [
      { pid: 2000, type: 27, kind: "video", codec: "h264" },
      { pid: 2001, type: 15, kind: "audio", codec: "aac", lang: "spa" },
      { pid: 2002, type: 15, kind: "audio", codec: "aac", lang: "eng" },
    ],
  },
];

/** A file input (a looped video, say): its audio carries no language, as FFmpeg muxes a track that has none. */
const UNTAGGED: AgentProgram = {
  number: 1, pmtPid: 4096, pcrPid: 256, version: 0,
  streams: [
    { pid: 256, type: 27, kind: "video", codec: "h264" },
    { pid: 257, type: 15, kind: "audio", codec: "aac" },
  ],
};

/** The program the demo gives input `index`: a file input has untagged audio, the others take turns. */
export const demoProgram = (url: string, index: number): AgentProgram | undefined =>
  url.startsWith("file://") ? UNTAGGED : PROGRAMS[index % PROGRAMS.length];

/** A rule that picks the stream itself (one with only `outLang` leaves that to the profile). */
const selects = (r: AgentMapRule) => Boolean(r.inPid || r.kind || r.lang || r.index);

/** Same states as the agent: ok, missing (some streams absent from the input), empty (nothing can feed the output). */
export function demoCompat(profile: AgentProfile, program: AgentProgram | undefined, rules: AgentMapRule[] = []): AgentCompat {
  if (!program) return { state: "unknown", fed: 0 };
  const entries = resolveMapping(profile, program, rules);
  const fed = entries.filter((e) => e.state !== "missing");
  const wanted = new Map(profile.streams.map((s) => [s.pid, s.lang]));
  const missing = entries.filter((e) => e.state === "missing").map((e) => ({ outPid: e.outPid, kind: e.kind, ...(wanted.get(e.outPid) ? { lang: wanted.get(e.outPid) } : {}) }));
  const state = missing.length === 0 ? "ok" : fed.length === 0 ? "empty" : "missing";
  return { state, fed: fed.length, ...(missing.length ? { missing } : {}), map: fed.map((e) => ({ outPid: e.outPid, inPid: e.inPid! })) };
}

/**
 * Same rules as the agent: exact language first, then the leftovers of the same kind for `fallbackAny`. `lang` is what
 * the output announces (the input's rule, then the profile's `outLang`, then the source, then the selector's language)
 * and `srcLang` what the source gives.
 */
export function resolveMapping(profile: AgentProfile, program: AgentProgram | undefined, allRules: AgentMapRule[] = []): AgentMapEntry[] {
  const entries = resolveStreams(profile, program, allRules.filter(selects));
  return entries.map((e, i) => {
    const want = profile.streams[i]!;
    const src = e.inPid !== undefined ? program?.streams.find((s) => s.pid === e.inPid)?.lang : undefined;
    const chosen = allRules.find((r) => r.outPid === want.pid && r.outLang)?.outLang || want.outLang || "";
    const lang = chosen === "none" ? "" : chosen || src || want.lang?.toLowerCase() || "";
    const { lang: _selector, ...rest } = e;
    return { ...rest, ...(lang ? { lang } : {}), ...(src ? { srcLang: src } : {}) };
  });
}

function resolveStreams(profile: AgentProfile, program: AgentProgram | undefined, rules: AgentMapRule[]): AgentMapEntry[] {
  const taken = new Set<number>();
  const result: AgentMapEntry[] = profile.streams.map((want) => ({
    outPid: want.pid, state: "missing", kind: want.kind, ...(want.lang ? { lang: want.lang } : {}),
  }));
  if (!program) return result;
  // Streams with a rule are assigned first, like the agent does.
  profile.streams.forEach((want, i) => {
    const rule = rules.find((r) => r.outPid === want.pid);
    if (!rule) return;
    const candidates = program.streams.filter((s) => !taken.has(s.pid));
    const hit = rule.inPid
      ? candidates.find((s) => s.pid === rule.inPid)
      : candidates.filter((s) => s.kind === (rule.kind ?? want.kind) && (!rule.lang || s.lang?.toLowerCase() === rule.lang.toLowerCase()))[rule.index ?? 0];
    if (hit) {
      taken.add(hit.pid);
      result[i] = { ...result[i]!, inPid: hit.pid, state: "ok" };
    }
  });
  profile.streams.forEach((want, i) => {
    if (rules.some((r) => r.outPid === want.pid)) return;
    const hit = program.streams.find(
      (s) => !taken.has(s.pid) && s.kind === want.kind && (!want.lang || s.lang?.toLowerCase() === want.lang.toLowerCase()),
    );
    if (hit) {
      taken.add(hit.pid);
      result[i] = { ...result[i]!, inPid: hit.pid, state: "ok" };
    }
  });
  profile.streams.forEach((want, i) => {
    if (result[i]!.state !== "missing" || !want.fallbackAny) return;
    const hit = program.streams.find((s) => !taken.has(s.pid) && s.kind === want.kind);
    if (hit) {
      taken.add(hit.pid);
      result[i] = { ...result[i]!, inPid: hit.pid, state: "fallback" };
    }
  });
  return result;
}

const slug = (name: string) =>
  name.normalize("NFD").replace(/[̀-ͯ]/g, "").toLowerCase().replace(/[^a-z0-9]+/g, "-").replace(/^-+|-+$/g, "").slice(0, 40);

interface Sim {
  service: AgentService;
  startedAt: number;
  active: number;
  pinned?: boolean;
  events: AgentEvent[];
}

const INITIAL: AgentService = {
  id: "deportes-hd", name: "Deportes HD", enabled: true,
  inputs: [{ url: "udp://eth0@239.255.1.1:1234#pnr=100", timeoutSec: 5 }, { url: "mediamtx://respaldo_srt" }],
  backup: { mode: "active", returnDelaySec: 30 },
  profile: {
    serviceId: 100, pmtPid: 4096, name: "Deportes HD", provider: "Nodo", cbrKbps: 0,
    streams: [
      { pid: 256, kind: "video" },
      { pid: 257, kind: "audio", lang: "spa", fallbackAny: true },
      { pid: 258, kind: "audio", lang: "eng" },
    ],
  },
  outputs: [{ url: "udp://239.255.10.1:1234#ttl=32" }, { url: "mediamtx://deportes_hd" }, { url: "srt://:9100#mode=listener" }],
};

/** In-memory stand-in for nodo-agent, used by demo mode. */
export function createDemoAgentTransport(now: () => number = Date.now): Transport {
  const sims = new Map<string, Sim>();
  let auditSeq = 3;
  const auditLog: AuditEntry[] = [
    { id: 3, at: new Date(now() - 60_000).toISOString(), kind: "service", level: "warn", service: "canal63", message: "Entrada 1 sin datos: se pasa a la entrada 2" },
    { id: 2, at: new Date(now() - 3_600_000).toISOString(), kind: "change", level: "info", actor: "admin", ip: "10.0.0.10", service: "canal63", action: "service.update", message: "service edited", detail: ["outputs", "profile"] },
    { id: 1, at: new Date(now() - 7_200_000).toISOString(), kind: "system", level: "info", action: "agent.start", message: "agent started" },
  ];
  const record = (e: Omit<AuditEntry, "id" | "at" | "level"> & { level?: AuditEntry["level"] }) =>
    auditLog.unshift({ id: ++auditSeq, at: new Date(now()).toISOString(), level: "info", ...e });
  const start = (service: AgentService): Sim => ({
    service, startedAt: now(), active: 0,
    events: [{ at: new Date(now()).toISOString(), level: "info", message: "Servicio iniciado" }],
  });
  // Additional MediaMTX configuration file, with the same one-step undo as the real agent.
  const mtx = { overlay: "", prev: null as string | null };
  /** Path changes received, in order: lets tests check what the panel persisted. */
  const mtxPaths: string[] = [];
  const mtxState = (): MtxConfigState => ({
    basePath: "/etc/mediamtx/mediamtx.yml", baseFound: true, outPath: "/etc/nodo/nodo/mediamtx/mediamtx.yml",
    outFound: true, overlay: mtx.overlay, validator: true, canUndo: mtx.prev !== null,
  });
  /** Mirrors the real checks that matter for the demo: unknown parameters and tab indentation. */
  const mtxProblem = (overlay: string): string | null => {
    if (overlay.includes("\t")) return "the additional configuration is not valid YAML: tabs cannot indent";
    const bad = /^\s*(badParam|unknownParam)\s*:/m.exec(overlay);
    return bad ? `json: unknown field "${bad[1]}"` : null;
  };
  // MediaMTX binaries and the supervised process.
  const bins = { installed: ["v1.21.4", "v1.20.2"], current: "v1.21.4", enabled: true, running: true, restarts: 0, startedAt: now() - 2 * 3600_000 };
  const procLogs = ["--- started v1.21.4", "INF MediaMTX v1.21.4", "INF [API] listener opened on :9997", "INF [RTSP] listener opened on :8554 (TCP)"];
  const versionOf = (v: string) => /^v\d+\.\d+\.\d+$/.test(v);
  const newest = () => [...bins.installed, "v1.21.5"].sort().at(-1)!;
  const procStatus = (): ProcessStatus => ({
    state: bins.running ? "running" : "stopped", enabled: bins.enabled, restarts: bins.restarts,
    ...(bins.running ? { pid: 4242, since: Math.floor(bins.startedAt / 1000), binary: `/etc/nodo/nodo/bin/mediamtx/versions/${bins.current}/mediamtx` } : {}),
  });
  const binSnapshot = () => ({ installed: [...bins.installed].sort().reverse(), current: bins.current, process: procStatus() });
  const binState = (): BinariesState => ({
    mediamtx: binSnapshot(),
    tools: [
      { id: "ffmpeg", found: true, path: "/usr/bin/ffmpeg", version: "ffmpeg version 6.1.1" },
      { id: "tsduck", found: false },
      { id: "dvblast", found: false },
    ],
  });
  const restartLog = () => {
    bins.startedAt = now();
    procLogs.push(`--- started ${bins.current}`, `INF MediaMTX ${bins.current}`);
  };
  // HTTP play: configuration is kept (and validated like the agent does); viewers come from a fixed list.
  let play: PlayConfig = structuredClone(DEFAULT_PLAY_CONFIG);
  const newToken = () => Array.from({ length: 32 }, () => "0123456789abcdef"[Math.floor(Math.random() * 16)]).join("");
  const playClients = (): PlayClient[] => {
    if (!play.enabled) return [];
    const since = Math.floor((now() - 25 * 60_000) / 1000);
    const viewers: PlayClient[] = [
      { id: 1, service: "deportes-hd", ip: "192.168.1.50", user: play.users[0]?.name, since, bytes: Math.floor((now() - since * 1000) * 700) },
      { id: 2, service: "deportes-hd", ip: "203.0.113.77", since: since + 600, bytes: Math.floor((now() - since * 1000 - 600_000) * 700) },
    ];
    // The agent refuses blocked addresses; the demo hides them the same way for single-address rules.
    const blocked = new Set(play.rules.filter((r) => r.action === "deny" && r.address).map((r) => r.address));
    return viewers.filter((v) => !blocked.has(v.ip));
  };

  /** A machine that has a few things worth advising on, so the demo shows each kind of recommendation. */
  const hostView = (): HostView => {
    const t = now() / 1000;
    const wave = (period: number, phase = 0) => 0.5 + 0.5 * Math.sin(t / period + phase);
    const eth = (name: string, rx: number, tx: number) => ({
      name, up: true, speedMbps: 1000, virtual: false, rxBytes: 9e11, txBytes: 4e12,
      rxBps: Math.round(rx * 1e6), txBps: Math.round(tx * 1e6), recentErrors: 0,
    });
    return {
      cpu: { model: "Intel(R) Xeon(R) E-2236 CPU @ 3.40GHz", cores: 6 },
      cpuUsage: 18 + 22 * wave(7),
      memory: { totalKB: 32_000_000, availableKB: Math.round(21_000_000 - 2_000_000 * wave(11)) },
      uptimeSec: 18 * 86400 + 4 * 3600,
      load: [1.2 + wave(9), 1.1, 0.9],
      rates: [
        { ...eth("eth0", 38 + 14 * wave(5), 96 + 30 * wave(6, 1)), addrs: ["192.168.1.10/24"] },
        { ...eth("eth1", 4 + 2 * wave(4), 12 + 5 * wave(5)), addrs: ["10.20.0.5/24"] },
        { ...eth("docker0", 0.1, 0.1), virtual: true, speedMbps: 0 },
        { ...eth("lo", 2, 2), virtual: true, speedMbps: 0 },
      ],
      udp: { inDatagrams: 91_000_000, inErrors: 12, rcvbufErrors: 12 },
      recentUdpDrops: 12,
      exits: { defaults: [{ iface: "eth0", gateway: "192.168.1.1", metric: 100 }, { iface: "eth1", gateway: "10.20.0.1", metric: 200 }], rules: [], rulesKnown: true },
      gpus: [],
      dvb: [],
      pciCards: [{ vendor: "tbs", device: "544d:6205" }],
      findings: [
        { id: "net-rmem-low", level: "warn", params: { drops: 12, rmemMax: 212992 } },
        { id: "dvb-driver-missing", level: "warn", params: { vendor: "tbs", device: "544d:6205" } },
        { id: "net-multi-exit", level: "info", params: { exits: 2, uncovered: 2 } },
        { id: "cpu-governor", level: "info", params: { governor: "powersave" } },
        { id: "gpu-none", level: "info" },
      ],
    };
  };
  const first = start(INITIAL);
  first.startedAt = now() - 3 * 3600_000;
  sims.set(INITIAL.id, first);

  const demoLink = (remote: string, startedAt: number, mbps: number): LinkStats => ({
    peers: 1, rttMs: 18, mbps, lost: 3, retransmitted: 3, dropped: 0, lossPct: 0.4,
    win10: { lossPct: 2.1, retransPct: 1.9, droppedPkts: 12, droppedPct: 0.12, pkts: 10000 },
    win60: { lossPct: 1.6, retransPct: 1.4, droppedPkts: 58, droppedPct: 0.1, pkts: 60000 },
    latencyMs: 60,
    findings: [{ code: "drops-continuous", severity: "bad", params: { buckets: 6, of: 12, dropped: 58 } }, { code: "latency-low", severity: "warn", params: { latencyMs: 60, rttMs: 18, minMs: 72 } }],
    conns: [{
      remote, since: Math.floor(startedAt / 1000), mbps, rttMs: 18, lossPct: 0.4,
      win10: { lossPct: 2.1, retransPct: 1.9, droppedPkts: 12, droppedPct: 0.12, pkts: 10000 },
      win60: { lossPct: 1.6, retransPct: 1.4, droppedPkts: 58, droppedPct: 0.1, pkts: 60000 },
      latencyMs: 60, bufferMs: 48, flight: 210, capacityMbps: 40, rttJitterMs: 3.2,
      history: Array.from({ length: 60 }, (_, i) => ({ lossPct: i % 7 === 0 ? 2.4 : 0.3, dropped: i > 40 && i % 3 === 0 ? 4 : 0, mbps, rttMs: 18 + (i % 5) })),
      findings: [{ code: "drops-continuous", severity: "bad", params: { buckets: 6, of: 12, dropped: 58 } }, { code: "latency-low", severity: "warn", params: { latencyMs: 60, rttMs: 18, minMs: 72 } }],
    }],
    rejected: [{ host: "192.0.2.55", reason: "bad-passphrase", count: 4, last: Math.floor(now() / 1000) - 90 }],
  });

  // Waiting screen: off unless turned on, like the real agent.
  const SLATE_BACKGROUNDS = ["dark", "bars", "gradient", "grid"];
  const tunnelRoutes = createDemoTunnels(now);
  const landingRoutes = createDemoLanding(now);
  const restreamRoutes = demoRestream(now);
  const loops = createDemoVideos(now, (path) => [...sims.values()].find((sim) => sim.service.inputs.some((i) => i.url.startsWith(path)))?.service.name);
  let slateDefault: SlateSettings = { enabled: false };
  /** Uploaded pictures and videos: the thumbnail each shows (a video's is a drawn poster). */
  const slateImages = new Map<string, { contentType: string; data: string }>();
  const videoPoster = btoa(`<svg xmlns="http://www.w3.org/2000/svg" width="640" height="360"><rect width="640" height="360" fill="#1e293b"/><polygon points="290,140 290,220 360,180" fill="#94a3b8"/></svg>`);
  const slateOn = (service: AgentService) => (service.slate?.mode === "on") || ((!service.slate?.mode || service.slate.mode === "inherit") && slateDefault.enabled);
  const slateState = (): SlateState => ({ default: slateDefault, images: [...slateImages.keys()].sort(), available: true, maxBytes: 2 << 20, maxWidth: 1920, maxHeight: 1080, maxVideoBytes: 40 << 20, maxVideoSec: 60 });
  const slateRoutes = (method: string, path: string, body: unknown): HttpResponse => {
    if (path === "/api/v1/slate" && method === "GET") return ok(slateState());
    if (path === "/api/v1/slate" && method === "PUT") {
      const next = body as SlateSettings;
      if (next.afterSec && (next.afterSec < 3 || next.afterSec > 300)) return fail(422, "the slate delay must be between 3 and 300 seconds");
      if ((next.text ?? "").length > 60) return fail(422, "the slate text is limited to 60 characters");
      if (next.image && !slateImages.has(next.image)) return fail(422, `the slate image ${next.image} does not exist`);
      if (next.background && !SLATE_BACKGROUNDS.includes(next.background)) return fail(422, `unknown slate background ${next.background}`);
      slateDefault = next;
      return ok(slateState());
    }
    if (path === "/api/v1/slate/preview" && method === "POST") {
      const card = body as { title?: string; text?: string; background?: string; image?: string; hideText?: boolean };
      // Like the agent: empty background and picture take the default's, its picture included.
      const general = !card.background && !card.image;
      const image = general ? slateDefault.image : card.image;
      const hideText = general ? slateDefault.hideText : card.hideText;
      if (image && !slateImages.has(image)) return fail(404, "no such picture");
      const fill = { bars: "#3f3f46", gradient: "#1e3a8a", grid: "#111827" }[(general ? slateDefault.background : card.background) ?? ""] ?? "#0f172a";
      const esc = (v: string) => v.replace(/[<>&"]/g, (c) => `&#${c.charCodeAt(0)};`);
      const title = (y: number) => `<text x="240" y="${y}" fill="#fff" font-family="sans-serif" font-size="28" font-weight="bold" text-anchor="middle">${esc(card.title ?? "")}</text>`;
      const line = (y: number) => `<text x="240" y="${y}" fill="#e5e7eb" font-family="sans-serif" font-size="16" text-anchor="middle">${esc(card.text || slateDefault.text || "Sin señal")}</text>`;
      const svg = `<svg xmlns="http://www.w3.org/2000/svg" width="480" height="270">`
        + (image
          ? `<rect width="480" height="270" fill="#000"/><image href="data:${slateImages.get(image)?.contentType};base64,${slateImages.get(image)?.data}" width="480" height="270" preserveAspectRatio="xMidYMid meet"/>`
            + (hideText ? "" : `<rect y="176" width="480" height="83" fill="rgba(0,0,0,0.6)"/>${title(210)}${line(242)}`)
          : `<rect width="480" height="270" fill="${fill}"/>${title(125)}${line(165)}`)
        + `</svg>`;
      const bytes = new TextEncoder().encode(svg);
      return ok({ contentType: "image/svg+xml", data: btoa(String.fromCharCode(...bytes)) });
    }
    if (path === "/api/v1/slate/images" && method === "POST") {
      const loop = (body as { video?: string }).video;
      if (loop) {
        if (!loops.take(loop)) return fail(404, "no such video");
        const id = `${loop.padStart(16, "0")}.mts`;
        slateImages.set(id, { contentType: "image/svg+xml", data: videoPoster });
        return ok({ id }, 201);
      }
      const data = (body as { data?: string }).data ?? "";
      if (!data) return fail(422, "invalid image: empty file");
      // Like the agent, the file's own bytes say what it is: an MP4/MOV ("ftyp" at byte 4) or a transport stream is a video.
      let head = "";
      try {
        head = atob(data.length > 1020 ? data.slice(0, 1020) : data);
      } catch {
        return fail(400, "the picture is not valid base64");
      }
      const ext = head.slice(4, 8) === "ftyp" ? "mp4" : head.charCodeAt(0) === 0x47 && head.charCodeAt(188) === 0x47 ? "mts" : "png";
      const id = `${Math.abs([...data].reduce((h, c) => (h * 31 + c.charCodeAt(0)) | 0, 7)).toString(16).padStart(16, "0").slice(0, 16)}.${ext}`;
      slateImages.set(id, ext === "png" ? { contentType: "image/png", data } : { contentType: "image/svg+xml", data: videoPoster });
      return ok({ id }, 201);
    }
    const id = decodeURIComponent(path.slice("/api/v1/slate/images/".length));
    if (method === "GET") return slateImages.has(id) ? ok(slateImages.get(id)) : fail(404, "no such picture");
    if (method === "DELETE") {
      if (slateDefault.image === id) return fail(409, "the picture is the agent's default slate");
      if ([...sims.values()].some((sim) => sim.service.slate?.image === id)) return fail(409, "a service uses this picture; change its waiting screen first");
      slateImages.delete(id);
      return { status: 204, ok: true, data: null };
    }
    return fail(405, "method not allowed");
  };

  const status = (sim: Sim): AgentStatus => {
    const { service } = sim;
    const running = service.enabled;
    const t = now();
    const inputs: AgentInputStatus[] = service.inputs.map((input, index) => {
      const program = demoProgram(input.url, index);
      return {
        index, url: input.url.replace(/(passphrase|key|pass)=[^&#]*/g, "$1=***"), up: running, active: running && index === sim.active,
        kbps: running ? 5200 + 400 * Math.sin(t / 3000 + index) : 0, ccErrors: running ? index * 3 : 0,
        lastDataMs: running ? 20 + Math.floor(40 * Math.abs(Math.sin(t / 700 + index))) : -1,
        ...(running && program ? { program } : {}),
        ...(running ? { compat: demoCompat(service.profile, program, input.map) } : {}),
        ...(input.live?.enabled ? { live: { signal: true, state: "open" as const, ...(index === sim.active ? { onAir: true } : {}) } } : {}),
        ...(running && service.qualityFailover ? { quality: index === 0 ? { state: "ok" as const } : { state: "degraded" as const, reason: "39 errores de continuidad en 10 s" } } : {}),
        ...(running && input.url.startsWith("srtla://") ? { link: demoBondedLink(sim.startedAt, t) } : {}),
        ...(running && input.url.startsWith("srt://") ? { link: demoLink("203.0.113.20:41000", sim.startedAt, 5.2) } : {}),
      };
    });
    const activeProgram = running ? inputs[sim.active]?.program : undefined;
    return {
      state: running ? "running" : "stopped",
      activeInput: running ? sim.active : -1,
      uptimeSec: running ? Math.floor((t - sim.startedAt) / 1000) : 0,
      outKbps: running ? (service.profile.cbrKbps || 5600) + 30 * Math.sin(t / 2000) : 0,
      pmtVersion: 0,
      inputs,
      mapping: resolveMapping(service.profile, activeProgram, running ? service.inputs[sim.active]?.map : []),
      ...(running && sim.pinned ? { pinned: true } : {}),
      outputs: service.outputs.map((o, index) => ({
        index, url: o.url, up: running, dropped: 0,
        ...(running && o.url.startsWith("srt://") ? { link: demoLink("198.51.100.8:52311", sim.startedAt, 5.6) } : {}),
      })),
      events: [...sim.events].reverse(),
      ...(running && service.profile.cbrAuto ? { cbrAuto: true, cbrKbps: 6450 } : {}),
      ...(running && slateOn(service) ? { slate: { ready: true, active: false, afterSec: service.slate?.afterSec || slateDefault.afterSec || 10 } } : {}),
      ...(running && service.bufferMs ? { buffer: { targetMs: service.bufferMs, fillMs: Math.round(service.bufferMs * (0.9 + 0.1 * Math.sin(t / 4000))), playing: true, underruns: 0 } } : {}),
    };
  };
  let softcamServers: SoftcamServerPublic[] = [{ id: "principal", name: "Principal", host: "servidor.ejemplo.net", port: 59002, user: "cliente", hasPassword: true, hasKey: true }];
  const softcamState = (): SoftcamState => ({
    servers: softcamServers,
    status: softcamServers.map((s) => ({ name: s.name || s.id, addr: `${s.host}:${s.port}`, state: "online", cards: [{ caid: 0x0604 }], requests: 120, answers: 118, notFound: 2, timeouts: 0, lastMs: 85 })),
  });
  const softcamRoute = (method: string, body: unknown): HttpResponse => {
    if (method === "GET") return ok(softcamState());
    const list = (body as { servers: SoftcamServerInput[] }).servers;
    const problem = list.find((s) => !s.host || !s.user || !(s.port > 0));
    if (problem) return fail(422, `server ${problem.id}: the host, port and user are required`);
    softcamServers = list.map((s) => ({ id: s.id, ...(s.name ? { name: s.name } : {}), host: s.host, port: s.port, user: s.user, hasPassword: true, hasKey: true }));
    return ok(softcamState());
  };
  const dvbCards: DvbView[] = [
    { adapter: { id: "hispasat", name: "Hispasat 30W", adapter: 0, tune: { system: "dvbs2", freqMhz: 11880, pol: "H", symbolRateKsps: 27500, modulation: "auto", fec: "auto", rolloff: "auto", pilot: "auto", inversion: "auto", lnb: { type: "universal" }, diseqc: { port: 1 } } }, state: "locked", status: { lock: true, signal: 82, quality: 74 }, subscribers: 2, bitrateKbps: 38200 },
  ];
  const dvbRoutes = (method: string, path: string, body: unknown): HttpResponse => {
    if (path === "/api/v1/dvb/devices") return ok([{ adapter: 0, frontend: 0, name: "TBS 6909X DVB-S/S2/S2X" }, { adapter: 1, frontend: 0, name: "TBS 6909X DVB-S/S2/S2X" }]);
    if (path === "/api/v1/dvb/adapters" && method === "GET") return ok(dvbCards);
    const adapter = body as DvbAdapter;
    if (path === "/api/v1/dvb/adapters" && method === "POST") {
      if (dvbCards.some((c) => c.adapter.id === adapter.id)) return fail(409, "a dvb adapter with that id already exists");
      const card: DvbView = { adapter, state: "idle", status: { lock: false, signal: 0, quality: 0 }, subscribers: 0, bitrateKbps: 0 };
      dvbCards.push(card);
      return ok(card, 201);
    }
    const card = dvbCards.find((c) => path.endsWith(`/${c.adapter.id}`));
    if (!card) return fail(404, "dvb adapter not found");
    if (method === "PUT") {
      card.adapter = adapter;
      return ok(card);
    }
    if (method === "DELETE") {
      dvbCards.splice(dvbCards.indexOf(card), 1);
      return { status: 204, ok: true, data: null };
    }
    return fail(405, "method not allowed");
  };
  // Accounts: a fixed demo code (123456) stands in for the authenticator app.
  const DEMO_CODE = "123456";
  const accounts: AgentUser[] = [
    { name: "admin", role: "admin", disabled: false, twoFactor: false, recoveryLeft: 0, created: 1700000000, lastLogin: 1700500000 },
    { name: "operador", role: "operator", disabled: false, twoFactor: false, recoveryLeft: 0, created: 1700000100 },
  ];
  let pendingSecret = false;
  const demoCodes = () => Array.from({ length: 10 }, (_, i) => `DEMO${i}-ABCDE`);
  const accountRoutes = (method: string, path: string, body: unknown): HttpResponse => {
    const me = accounts[0]!;
    const b = (body ?? {}) as Record<string, string>;
    const sub = path.slice("/api/v1/auth/".length);
    if (sub === "me") return ok(me);
    if (sub === "logout" || sub === "logout-all") return ok({});
    if (sub === "2fa/setup") {
      pendingSecret = true;
      return ok({ secret: "JBSWY3DPEHPK3PXP", uri: "otpauth://totp/Nodo:admin?secret=JBSWY3DPEHPK3PXP&issuer=Nodo" });
    }
    if (sub === "2fa/enable") {
      if (!pendingSecret || b.code !== DEMO_CODE) return fail(401, "invalid code");
      pendingSecret = false;
      me.twoFactor = true;
      me.recoveryLeft = 10;
      return ok({ recoveryCodes: demoCodes() });
    }
    if (sub === "2fa/disable" || sub === "2fa/recovery") {
      if (b.code !== DEMO_CODE) return fail(401, "invalid code");
      if (sub === "2fa/disable") {
        me.twoFactor = false;
        me.recoveryLeft = 0;
        return ok({});
      }
      me.recoveryLeft = 10;
      return ok({ recoveryCodes: demoCodes() });
    }
    if (sub === "users" && method === "GET") return ok({ users: accounts });
    if (sub === "users" && method === "POST") {
      if (accounts.some((a) => a.name === b.name)) return fail(409, "that user already exists");
      const user: AgentUser = { name: b.name ?? "", role: (b.role as AgentUser["role"]) || "viewer", disabled: false, twoFactor: false, recoveryLeft: 0, created: Math.floor(now() / 1000) };
      accounts.push(user);
      return ok(user, 201);
    }
    const match = /^users\/([^/]+)(?:\/(password|2fa\/reset))?$/.exec(sub);
    const user = match ? accounts.find((a) => a.name === decodeURIComponent(match[1]!)) : undefined;
    if (!match || !user) return fail(404, "no such user");
    if (match[2] === "password") return ok({});
    if (match[2] === "2fa/reset") {
      user.twoFactor = false;
      user.recoveryLeft = 0;
      return ok({});
    }
    if (method === "PUT") {
      const change = (body ?? {}) as Partial<AgentUser>;
      if (change.role) user.role = change.role;
      if (typeof change.disabled === "boolean") user.disabled = change.disabled;
      return ok(user);
    }
    if (method === "DELETE") {
      accounts.splice(accounts.indexOf(user), 1);
      return ok({});
    }
    return fail(405, "method not allowed");
  };
  const view = (sim: Sim): AgentView => ({ service: sim.service, status: status(sim) });
  const ok = (data: unknown, code = 200): HttpResponse => ({ status: code, ok: true, data });
  const fail = (code: number, error: string): HttpResponse => ({ status: code, ok: false, data: { error } });

  return async (request: HttpRequest): Promise<HttpResponse> => {
    const method = request.method ?? "GET";
    const path = new URL(request.url).pathname;
    if (request.headers?.Authorization !== `Bearer ${DEMO_AGENT_TOKEN}`) return fail(401, "missing or wrong token");

    if (path === "/api/v1/info") return ok({ version: "0.1.0-demo", ffmpeg: "ffmpeg version 6.1.1", mediamtx: true, startedAt: Math.floor(now() / 1000), edition: "full", modules: ["descramble", "dvb", "landing", "restream"] });
    if (path === "/api/v1/play/config" && method === "GET") return ok(play);
    if (path === "/api/v1/play/config" && method === "PUT") {
      const next = request.body as PlayConfig;
      const problem = validatePlayConfig(next)[0];
      if (problem) return fail(422, `invalid configuration (${problem.code})`);
      play = { ...next, users: next.users.map((u) => ({ ...u, token: u.token || newToken() })) };
      return ok(play);
    }
    if (path === "/api/v1/play/clients" && method === "GET") return ok(playClients());
    if (path === "/api/v1/softcam") return softcamRoute(method, request.body);
    if (path === "/api/v1/tunnels" || path.startsWith("/api/v1/tunnels/")) return tunnelRoutes(method, path, request.body);
    if (path === "/api/v1/slate" || path.startsWith("/api/v1/slate/")) return slateRoutes(method, path, request.body);
    if (path === "/api/v1/videos" || path.startsWith("/api/v1/videos/")) return loops.routes(method, path, new URL(request.url).searchParams, request.body);
    // «Sitio web»: in the demo next to the Nodo pages, so its screens can be tried without a service.
    if (path === "/api/v1/restream" || path.startsWith("/api/v1/restream/")) return restreamRoutes(method, path, request.body);
    if (path.startsWith("/api/v1/landing/")) return landingRoutes(method, path, request.url, request.body);
    if (path === "/api/v1/probe" && method === "POST") {
      const url = String((request.body as { url?: string }).url ?? "").trim();
      if (!/^[a-z]+:\/\//.test(url)) return fail(422, "invalid input address");
      if (/[#&]pnr=102(&|$)/.test(url)) {
        return ok({
          source: "read",
          programs: [101, 102],
          program: { number: 102, pmtPid: 1431, pcrPid: 1432, version: 0, streams: [
            { pid: 1432, type: 2, kind: "video", codec: "mpeg2" },
            { pid: 1433, type: 3, kind: "audio", codec: "mp2", lang: "spa" },
          ] },
        });
      }
      return ok({
        source: "read",
        programs: [101, 102],
        program: { number: 101, pmtPid: 1331, pcrPid: 1332, version: 0, streams: [
          { pid: 1332, type: 27, kind: "video", codec: "h264" },
          { pid: 1333, type: 15, kind: "audio", codec: "aac", lang: "spa" },
          { pid: 1334, type: 15, kind: "audio", codec: "aac", lang: "eng" },
        ] },
      });
    }
    if (path.startsWith("/api/v1/dvb/")) return dvbRoutes(method, path, request.body);
    if (path.startsWith("/api/v1/auth/")) return accountRoutes(method, path, request.body);
    if (path === "/api/v1/host" && method === "GET") return ok(hostView());
    if (path === "/api/v1/host/benchmark" && method === "POST") {
      return ok({ cores: 8, seconds: 9, cpuMBps: 2400, diskWriteMBps: 420, diskReadMBps: 1800, loopbackPps: 410000, loopbackMbps: 4300, loopbackLossPct: 0, channels8Mbps: 168, limit: "cpu", notes: [] });
    }
    if (path.startsWith("/api/v1/audit") && method === "GET") {
      const q = new URL(request.url).searchParams;
      const svc = q.get("service");
      const text = (q.get("q") ?? "").toLowerCase();
      const entries = auditLog.filter(
        (e) => (!svc || e.service === svc) && (!q.get("kind") || e.kind === q.get("kind")) && (!q.get("level") || e.level !== "info") && (!text || `${e.message} ${e.actor ?? ""} ${e.service ?? ""}`.toLowerCase().includes(text)),
      );
      return ok({ entries: entries.slice(0, Number(q.get("limit") ?? 100)) });
    }
    if (path === "/api/v1/binaries" && method === "GET") return ok(binState());
    if (path === "/api/v1/binaries/mediamtx/latest") return ok({ version: newest() });
    if (path === "/api/v1/binaries/mediamtx/install" && method === "POST") {
      let version = (request.body as { version?: string }).version ?? "";
      if (version === "latest" || version === "") version = newest();
      if (!versionOf(version)) return fail(400, "the version must look like v1.21.4");
      if (version > "v1.21.5") return fail(502, "download failed: status 404");
      if (!bins.installed.includes(version)) bins.installed.push(version);
      return ok(binSnapshot());
    }
    if (path === "/api/v1/binaries/mediamtx/use" && method === "POST") {
      const version = (request.body as { version?: string }).version ?? "";
      if (!bins.installed.includes(version)) return fail(404, "that version is not installed");
      bins.current = version;
      if (bins.enabled) restartLog();
      return ok(binSnapshot());
    }
    const removal = /^\/api\/v1\/binaries\/mediamtx\/(v[^/]+)$/.exec(path);
    if (removal && method === "DELETE") {
      const version = decodeURIComponent(removal[1]!);
      if (version === bins.current) return fail(409, "that version is the one in use; switch to another first");
      if (!bins.installed.includes(version)) return fail(404, "that version is not installed");
      bins.installed = bins.installed.filter((v) => v !== version);
      return ok(binSnapshot());
    }
    if (path === "/api/v1/mediamtx/process" && method === "GET") return ok({ status: procStatus(), logs: [...procLogs] });
    const control = /^\/api\/v1\/mediamtx\/process\/(start|stop|restart)$/.exec(path);
    if (control && method === "POST") {
      if (control[1] === "stop") {
        bins.enabled = false;
        bins.running = false;
        procLogs.push("--- stopped");
      } else {
        bins.enabled = true;
        bins.running = true;
        restartLog();
      }
      return ok({ status: procStatus(), logs: [...procLogs] });
    }
    if (path === "/api/v1/mediamtx/config" && method === "GET") return ok(mtxState());
    if (path === "/api/v1/mediamtx/_paths") return ok(mtxPaths); // demo only
    if (path === "/api/v1/mediamtx/validate" && method === "POST") {
      const overlay = (request.body as { overlay?: string }).overlay ?? "";
      const problem = mtxProblem(overlay);
      return ok(problem ? { ok: false, error: problem } : { ok: true, merged: `# Generated by nodo-agent\napi: yes\n${overlay}` });
    }
    if (path === "/api/v1/mediamtx/config" && method === "PUT") {
      const overlay = (request.body as { overlay?: string }).overlay ?? "";
      const problem = mtxProblem(overlay);
      if (problem) return fail(422, problem);
      if (overlay !== mtx.overlay) mtx.prev = mtx.overlay;
      mtx.overlay = overlay;
      return ok(mtxState());
    }
    if (path === "/api/v1/mediamtx/undo" && method === "POST") {
      if (mtx.prev === null) return fail(409, "there is nothing to undo");
      mtx.overlay = mtx.prev;
      mtx.prev = null;
      return ok(mtxState());
    }
    if (path.startsWith("/api/v1/mediamtx/paths/") && ["PUT", "PATCH", "DELETE"].includes(method)) {
      const conf = (request.body as { conf?: Record<string, unknown> } | undefined)?.conf;
      if (method !== "DELETE" && !conf) return fail(400, "conf is required");
      if (conf && "badParam" in conf) return fail(422, `json: unknown field "badParam"`);
      mtxPaths.push(`${method} ${decodeURIComponent(path.slice("/api/v1/mediamtx/paths/".length))}`);
      return ok(null, 204);
    }
    if (path.startsWith("/api/v1/config/export") && method === "GET") {
      const secrets = new URL(request.url).searchParams.get("secrets") !== "0";
      const doc = {
        format: "nodo-config" as const, version: 1, exportedAt: new Date().toISOString(), agentVersion: "demo", containsSecrets: secrets,
        services: [...sims.values()].map((sim) => sim.service),
        play,
        softcam: { servers: softcamServers.map((s) => ({ id: s.id, host: s.host, port: s.port, user: s.user })) },
        accounts: [{ name: "admin", role: "admin" }],
      };
      record({ kind: "change", actor: "admin", action: "config.export", message: secrets ? "configuration exported WITH passwords and secrets" : "configuration exported without secrets" });
      return ok(doc);
    }
    if (path.startsWith("/api/v1/config/import") && method === "POST") {
      const doc = request.body as { format?: string; version?: number; services?: AgentService[]; softcam?: unknown; play?: unknown; accounts?: unknown[] } | undefined;
      if (doc?.format !== "nodo-config") return fail(400, "this is not a Nodo configuration file");
      if (doc.version !== 1) return fail(400, `configuration file version ${doc.version} is not supported (this agent reads version 1)`);
      const query = new URL(request.url).searchParams;
      const replace = query.get("mode") === "replace";
      const dry = query.get("dryRun") === "1";
      if (replace && !dry && query.get("confirm") !== "1") return fail(400, "replacing the configuration needs confirm=1");
      const empty = () => ({ created: 0, updated: 0, skipped: 0, removed: 0, warnings: [] as string[], errors: [] as string[] });
      const sections: Record<string, ReturnType<typeof empty>> = {};
      if (doc.services) {
        const sec = (sections.services = empty());
        const ids = new Set(doc.services.map((s) => s.id));
        for (const svc of doc.services) {
          if (!svc.id || !svc.name?.trim()) {
            sec.errors.push(`service "${svc.id ?? ""}": name is required`);
            continue;
          }
          if (sims.has(svc.id)) sec.updated++;
          else sec.created++;
        }
        if (replace) sec.removed = [...sims.keys()].filter((id) => !ids.has(id)).length;
        if (!dry && sec.errors.length === 0) {
          for (const svc of doc.services) sims.set(svc.id, start({ ...svc, enabled: false }));
          if (replace) for (const id of [...sims.keys()]) if (!ids.has(id)) sims.delete(id);
        }
      }
      if (doc.play) sections.play = { ...empty(), updated: 1 };
      if (doc.softcam) sections.softcam = { ...empty(), skipped: 1, warnings: ["card server \"principal\" was skipped: the file has no password for it (add it in the Softcam page)"] };
      if (doc.accounts) sections.accounts = { ...empty(), skipped: doc.accounts.length };
      const failed = Object.values(sections).some((s) => s.errors.length > 0);
      if (!dry && !failed) record({ kind: "change", actor: "admin", action: "config.restore", message: "node configuration imported from a file" });
      return ok({ dryRun: dry, mode: replace ? "replace" : "merge", applied: !dry && !failed, sections, errors: [] }, failed ? 422 : 200);
    }
    if (path.startsWith("/api/v1/services/import/astra") && method === "POST") {
      const raw = request.body as { make_stream?: Array<{ id?: string; name?: string }> } | undefined;
      const items = (raw?.make_stream ?? []).map((s) => ({ sourceId: s.id ?? "", name: s.name ?? s.id ?? "", status: "ok" as const }));
      if (items.length === 0) return fail(400, "no streams found: expected a \"make_stream\" list in the file");
      return ok({ dryRun: path.includes("dryRun=1"), created: path.includes("dryRun=1") ? 0 : items.length, items });
    }
    if (path === "/api/v1/services" && method === "GET") return ok([...sims.values()].map(view));
    if (path === "/api/v1/services" && method === "POST") {
      const body = request.body as Partial<AgentService>;
      if (!body.name?.trim()) return fail(400, "name is required");
      const id = body.id || slug(body.name);
      if (sims.has(id)) return fail(409, "a service with that id already exists");
      const service = { ...(body as AgentService), id, enabled: body.enabled ?? true };
      const sim = start(service);
      sims.set(id, sim);
      record({ kind: "change", actor: "admin", service: id, action: "service.create", message: "service created" });
      return ok(view(sim), 201);
    }
    const match = /^\/api\/v1\/services\/([^/]+)(?:\/(enable|disable|switch|release))?$/.exec(path);
    if (!match) return fail(404, "not found");
    const id = decodeURIComponent(match[1]!);
    const sim = sims.get(id);
    if (!sim) return fail(404, "service not found");
    const action = match[2];

    if (!action && method === "GET") return ok(view(sim));
    if (!action && method === "DELETE") {
      sims.delete(id);
      record({ kind: "change", actor: "admin", service: id, action: "service.delete", message: "service deleted" });
      return ok(null, 204);
    }
    if (!action && method === "PUT") {
      const body = request.body as AgentService;
      if (!body.name?.trim()) return fail(400, "name is required");
      const changed = (Object.keys(body) as Array<keyof AgentService>).filter((k) => JSON.stringify(body[k]) !== JSON.stringify(sim.service[k]));
      record({ kind: "change", actor: "admin", service: id, action: "service.update", message: "service edited", detail: changed.map(String) });
      sim.service = { ...body, id };
      sim.active = Math.min(sim.active, sim.service.inputs.length - 1);
      return ok(view(sim));
    }
    if (method === "POST" && (action === "enable" || action === "disable")) {
      sim.service = { ...sim.service, enabled: action === "enable" };
      if (action === "enable") Object.assign(sim, start(sim.service), { events: sim.events });
      sim.events.push({ at: new Date(now()).toISOString(), level: "info", message: action === "enable" ? "Servicio iniciado" : "Servicio detenido" });
      return ok(view(sim));
    }
    if (method === "POST" && action === "switch") {
      const input = (request.body as { input?: number } | undefined)?.input;
      if (typeof input !== "number" || input < 0 || input >= sim.service.inputs.length) return fail(400, `input ${input} does not exist`);
      if (!sim.service.enabled) return fail(400, "service is not running");
      sim.pinned = true;
      if (input !== sim.active) {
        sim.active = input;
        sim.events.push({ at: new Date(now()).toISOString(), level: "info", message: `Entrada activa: ${input + 1} (cambio manual). La salida mantiene sus PIDs.` });
      }
      return ok(view(sim));
    }
    if (method === "POST" && action === "release") {
      if (!sim.service.enabled) return fail(400, "service is not running");
      if (sim.pinned) {
        sim.pinned = false;
        sim.events.push({ at: new Date(now()).toISOString(), level: "info", message: "Entrada liberada: vuelve el orden normal de prioridad" });
      }
      return ok(view(sim));
    }
    return fail(404, "not found");
  };
}
