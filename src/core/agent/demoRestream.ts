import type { HttpResponse } from "../http";
import type {
  AppsView, BondingLicense, DestinationInput, RestreamBroadcast, RestreamDestination, RestreamForeign, RestreamPoint, RestreamSession, RestreamStatus, RestreamTargetState,
} from "./restream";
import { platformOf } from "./restream";

const ok = (data: unknown, status = 200): HttpResponse => ({ status, ok: true, data });
const fail = (status: number, error: string): HttpResponse => ({ status, ok: false, data: { error } });

type Stored = RestreamBroadcast & { since?: number };

/** «Retransmisión» in the demo: a news channel on the air with three platforms, and one that waits for its time. */
export function demoRestream(now: () => number) {
  const start = now();
  const none = { kind: "service" as const, id: "" };
  let nextId = 1;
  let apps: AppsView = { youtube: { id: "demo.apps.example", hasSecret: true }, facebook: { id: "", hasSecret: false, crosspost: true } };
  let foreign: RestreamForeign[] = [
    { kind: "broadcast", id: "x1", name: "Partido del sábado", owner: "beatriz", on: true },
    { kind: "destination", id: "x2", name: "Página del club", platform: "facebook", owner: "beatriz" },
    { kind: "account", id: "x3", name: "Club Demo", platform: "facebook", owner: "beatriz" },
  ];
  const accounts = [{ id: "a1", platform: "youtube", name: "Canal Demo Noticias" }, { id: "a2", platform: "facebook", name: "Canal Demo" }];
  const destinations: Omit<RestreamDestination, "usedBy">[] = [
    { id: "yt", name: "YouTube noticias", platform: "youtube", url: "", hasKey: false, account: "a1" },
    { id: "fb", name: "Facebook del canal", platform: "facebook", url: "", hasKey: false, account: "a2", crosspost: [{ id: "200", name: "Deportes Demo", post: true }] },
    { id: "tw", name: "Twitch", platform: "twitch", url: "rtmp://live.twitch.tv/app", hasKey: true, keyHint: "x7Qa", shared: ["ana"] },
    { id: "own", name: "Servidor del cliente", platform: "custom", url: "srt://srt.example:9000?streamid=***", hasKey: false },
    { id: "lent", name: "Página de la parroquia", platform: "facebook", url: "", hasKey: false, account: "a9", owner: "carlos" },
  ];
  const broadcasts: Stored[] = [
    {
      id: "b1", name: "Noticias", source: { kind: "service", id: "canal63" }, quality: { mode: "auto" }, privacy: "public",
      targets: [{ id: "yt" }, { id: "fb" }, { id: "tw", quality: { mode: "encode", height: 720 } }],
      backup: { source: { kind: "service", id: "canal12" }, clip: "card", text: "Volvemos en un momento" },
      title: "Noticias de la noche en vivo", description: "Las noticias del día, con entrevistas y el tiempo.", schedule: [], since: start - 5400_000,
    },
    {
      id: "b2", name: "Misa dominical", source: { kind: "service", id: "canal12" }, quality: { mode: "encode", height: 1080 }, targets: [{ id: "lent" }, { id: "fb" }, { id: "own", off: true }],
      backup: { source: none, clip: "card" }, title: "", schedule: [{ days: [0], from: "09:00", to: "10:15" }],
    },
  ];
  const studios = [{ id: "s1", name: "Computadora del estudio", broadcast: "b1", since: new Date(start - 86400_000 * 3).toISOString(), seen: new Date(start).toISOString() }];
  let license: BondingLicense = { mode: "active", hint: "4K7Q", plan: { streams: 3 }, until: Math.round(start / 1000) + 7 * 86400, checked: Math.round(start / 1000) - 3600, canCheck: true, used: 1 };
  const wave = (n: number, by: number) => Math.round(by * (0.85 + 0.15 * Math.sin(n / 9)));
  const points = (from: number, to: number, count: number, kbps: number, eyes: number, targets: number): RestreamPoint[] =>
    Array.from({ length: count }, (_, i) => ({ t: Math.round((from + ((to - from) * i) / (count - 1)) / 1000), k: wave(i, kbps), v: Math.round(eyes * Math.sin((Math.PI * (i + 1)) / (count + 6))), d: targets }));

  const statusOf = (b: Stored): RestreamStatus => {
    if (!b.since) return { state: "off", outputs: [], targets: {}, ...(b.schedule?.length ? { next: new Date(now() + 2 * 86400_000).toISOString() } : {}) };
    const s = (now() - b.since) / 1000;
    const targets: Record<string, RestreamTargetState> = {};
    const outputs = new Map<string, RestreamStatus["outputs"][number]>();
    for (const x of b.targets.filter((y) => !y.off)) {
      const d = destinations.find((y) => y.id === x.id);
      const q = x.quality ?? b.quality;
      const height = q.height ?? 1080;
      const kbps = height > 720 ? 6200 : 3100;
      targets[x.id] = { state: "live", since: new Date(b.since).toISOString(), kbps: wave(s / 3, kbps), bytes: Math.round((s * kbps * 1000) / 8), retries: x.id === "tw" ? 1 : 0,
        ...(d?.account ? { look: { watch: "https://video.example/live", viewers: d.platform === "youtube" ? 318 : 142, health: "good", ...(d.crosspost?.length ? { crossed: d.crosspost.map((p) => p.name) } : {}) } } : {}) };
      const key = JSON.stringify(q);
      const o = outputs.get(key) ?? { plan: { copy: q.mode !== "encode", video: { codec: "h264", width: Math.round((height * 16) / 9), height, fps: 30 }, audioCopy: true, kbps }, live: true, kbps, keyframe: 2, targets: [] };
      o.targets.push(x.id);
      outputs.set(key, o);
    }
    return { state: "live", by: "manual", since: new Date(b.since).toISOString(), from: "main", outputs: [...outputs.values()], targets,
      media: { video: { codec: "h264", width: 1920, height: 1080, fps: 30 }, audio: [{ codec: "aac", rate: 48000, channels: "stereo", lang: "spa" }] } };
  };
  const view = ({ since, ...b }: Stored) => ({ ...b, status: statusOf({ ...b, since }) });
  const history = (): RestreamSession[] => {
    const day = 86400_000;
    const session = (id: string, from: number, hours: number, peak: number, on?: boolean): RestreamSession => {
      const to = on ? now() : from + hours * 3600_000;
      const s = (to - from) / 1000;
      return {
        id, broadcast: "b1", name: "Noticias", by: "manual", from: new Date(from).toISOString(), to: new Date(to).toISOString(), backup: on ? 0 : 42, lost: 0, switches: on ? 0 : 1, peak, on,
        points: points(from, to, 60, 15000, peak, 3),
        targets: ["yt", "fb", "tw"].map((d, i) => {
          const x = destinations.find((y) => y.id === d);
          return { dest: d, name: x?.name ?? "", platform: x?.platform ?? "custom", peak: [Math.round(peak * 0.7), Math.round(peak * 0.3), 0][i]!, seconds: s, bytes: Math.round((s * [6200, 6200, 3100][i]! * 1000) / 8), retries: i === 2 ? 2 : 0 };
        }),
      };
    };
    const live = broadcasts.find((b) => b.id === "b1")?.since;
    return [...(live ? [session("now", live, 0, 460, true)] : []), ...Array.from({ length: 14 }, (_, i) => session(`s${i}`, start - (i + 1) * day - (i % 3) * 3600_000, 1 + ((i * 7) % 5) / 2, 180 + ((i * 53) % 260)))];
  };

  return (method: string, path: string, body: unknown): HttpResponse => {
    const [, , , , a, id, act, dest] = path.split("/");
    if (!a) {
      return ok({
        broadcasts: broadcasts.map(view), accounts: { list: accounts, ready: apps.youtube.hasSecret ? ["youtube"] : [], crosspost: apps.facebook.crosspost }, foreign, gpu: false, now: new Date(now()).toISOString(),
        utcOffset: -new Date(now()).getTimezoneOffset() * 60, destinations: destinations.map((d) => ({ ...d, usedBy: broadcasts.filter((b) => b.targets.some((x) => x.id === d.id)).map((b) => b.id) })),
      });
    }
    if (a === "sources") {
      return ok({ paths: true, clips: [], services: [{ id: "canal63", name: "Canal 63", running: true, signal: true }, { id: "canal12", name: "Canal 12", running: true, signal: true }, { id: "cine", name: "Cine", running: false, signal: false }] });
    }
    if (a === "check") return ok({ media: { video: { codec: "h264", width: 1920, height: 1080, fps: 30 }, audio: [{ codec: "aac", lang: "spa" }] }, plan: { copy: true, video: { codec: "h264", width: 1920, height: 1080, fps: 30 }, audioCopy: true } });
    if (a === "history") return ok({ sessions: history() });
    if (method === "DELETE" && foreign.some((f) => f.id === id)) {
      foreign = foreign.filter((f) => f.id !== id);
      return ok({});
    }
    if (act === "stop" && foreign.some((f) => f.id === id)) {
      foreign = foreign.map((f) => (f.id === id ? { ...f, on: false } : f));
      return ok({});
    }
    if (a === "apps") {
      if (method === "PUT") {
        const next = body as Partial<Record<"youtube" | "facebook", { id: string; secret?: string; crosspost?: boolean }>>;
        apps = { ...apps, ...Object.fromEntries(Object.entries(next).map(([k, v]) => [k, { id: v.id, hasSecret: Boolean(v.secret) || (apps[k as "youtube"].hasSecret && apps[k as "youtube"].id === v.id), crosspost: v.crosspost ?? apps[k as "youtube"].crosspost }])) };
      }
      return ok(apps);
    }
    if (a === "connect") return method === "POST" ? ok({ id: "c1", code: "DEMO-CODE", url: "https://www.google.com/device", until: new Date(now() + 900_000).toISOString(), every: 5 }) : ok({ state: "pending" });
    if (a === "accounts") {
      if (act === "pages") return ok({ pages: [{ id: "200", name: "Deportes Demo", post: true }, { id: "201", name: "Radio Demo", post: true }] });
      if (method === "DELETE") return destinations.some((d) => d.account === id) ? fail(409, "it is in use") : (accounts.splice(accounts.findIndex((x) => x.id === id), 1), ok({}));
      return fail(502, "account: demo");
    }
    if (a === "destinations") {
      const i = destinations.findIndex((d) => d.id === id);
      if (act === "people") {
        const people = (body as { people: string[] }).people;
        if (people.some((p) => !["ana", "beatriz", "carlos"].includes(p))) return fail(400, "nobody");
        destinations[i] = { ...destinations[i]!, shared: people };
        return ok({ ...destinations[i], usedBy: [] });
      }
      if (method === "DELETE") {
        destinations.splice(i, 1);
        for (const b of broadcasts) b.targets = b.targets.filter((x) => x.id !== id);
        return ok({});
      }
      const { key, ...d } = body as DestinationInput;
      const old = destinations[i];
      const next = { ...d, shared: old?.shared, id: old?.id ?? `d${nextId++}`, platform: platformOf(d.platform).id, hasKey: key === undefined ? Boolean(old?.hasKey) : Boolean(key), keyHint: key ? key.slice(-4) : old?.keyHint };
      if (old) destinations[i] = next;
      else destinations.push(next);
      return ok({ ...next, usedBy: [] }, old ? 200 : 201);
    }
    if (a === "license") {
      if (method === "DELETE") license = { mode: "none", canCheck: true, used: 0 };
      if (method === "PUT") license = { mode: "active", hint: (body as { key: string }).key.slice(-4), plan: { streams: 3 }, until: Math.round(now() / 1000) + 7 * 86400, canCheck: true, used: 0 };
      return ok(license);
    }
    if (a === "studios") {
      if (method === "DELETE") studios.splice(studios.findIndex((s) => s.id === id), 1);
      return ok({ studios: studios.map((s) => ({ ...s, seen: new Date(now()).toISOString() })) });
    }
    if (a !== "broadcasts") return fail(404, "not found");
    if (act === "studios") return ok({ code: "DEMN2345", until: new Date(now() + 600_000).toISOString() }, 201);
    if (method === "POST" && !id) {
      const b: Stored = { ...(body as RestreamBroadcast), id: `n${nextId++}` };
      broadcasts.push(b);
      return ok(view(b), 201);
    }
    const i = broadcasts.findIndex((b) => b.id === id);
    const b = broadcasts[i];
    if (!b) return fail(404, "not found");
    if (act === "picture") return ok({ contentType: "image/jpeg", data: null });
    if (act === "stats") return ok({ points: b.since ? points(b.since, now(), 200, 15500, 460, b.targets.length) : [] });
    if (act === "start") b.since = now();
    if (act === "stop") b.since = undefined;
    if (act === "targets") b.targets = b.targets.map((x) => (x.id === dest ? { ...x, off: (body as { off: boolean }).off } : x));
    if (!act && method === "PUT") broadcasts[i] = { ...(body as RestreamBroadcast), id: b.id, since: b.since };
    if (!act && method === "DELETE") {
      broadcasts.splice(i, 1);
      return ok({});
    }
    return ok(view(broadcasts[i]!));
  };
}
