import type { AgentClient } from "./api";
import { DEMO_AGENT_URL } from "./demo";
import type {
  Download, LandingContent, LandingSettings, LandingSummary, Lead, LeadStatus, MediaFile, Order, OrderStatus, Plan,
} from "../landing/types";

/** An uploaded image; preview is a data URL the demo agent sends, since it has no address to serve images from. */
export type MediaItem = MediaFile & { preview?: string };

/** A receipt read with the session: a blob the page shows (image) or opens (PDF). */
export interface Receipt {
  blob: Blob;
  type: string;
}

const base = "/api/v1/landing";
/** Half an hour: an installer of hundreds of MB over a home uplink. */
const UPLOAD_TIMEOUT = 30 * 60_000;
const enc = encodeURIComponent;

async function list<V>(p: Promise<V[] | null>): Promise<V[]> {
  return (await p) ?? [];
}

function fromBase64(data: string, type: string): Blob {
  const bin = atob(data);
  const bytes = new Uint8Array(bin.length);
  for (let i = 0; i < bin.length; i++) bytes[i] = bin.charCodeAt(i);
  return new Blob([bytes], { type });
}

function toBase64(file: Blob): Promise<string> {
  return new Promise((resolve, reject) => {
    const r = new FileReader();
    r.onload = () => resolve(String(r.result).replace(/^data:[^,]*,/, ""));
    r.onerror = () => reject(r.error);
    r.readAsDataURL(file);
  });
}

/** The «Sitio web» pages' client: /api/v1/landing (admin only). Contract: .claude/plan/landing.md. */
export function landingApi(client: AgentClient) {
  const r = client.request.bind(client);
  // The demo agent answers through the JSON transport only: raw uploads and downloads travel as base64 there.
  const demo = client.baseUrl === DEMO_AGENT_URL;
  const root = client.baseUrl.replace(/\/+$/, "");
  return {
    content: () => r<LandingContent>("GET", `${base}/content`),
    saveContent: (c: LandingContent) => r<LandingContent>("PUT", `${base}/content`, c),
    plans: () => list(r<Plan[] | null>("GET", `${base}/plans`)),
    savePlans: (p: Plan[]) => list(r<Plan[] | null>("PUT", `${base}/plans`, p)),
    downloads: () => list(r<Download[] | null>("GET", `${base}/downloads`)),
    /** Saves the texts and the order; the versions of each one stay as they are on the server. */
    saveDownloads: (d: Download[]) => list(r<Download[] | null>("PUT", `${base}/downloads`, d)),
    /** Publishes an installer as the newest version of a download. */
    uploadRelease: async (id: string, version: string, file: File): Promise<Download> => {
      const path = `${base}/downloads/${enc(id)}/files?version=${enc(version)}&name=${enc(file.name)}`;
      if (demo) return r<Download>("POST", path, { size: file.size });
      return (await client.binary("POST", path, file, UPLOAD_TIMEOUT)).json() as Promise<Download>;
    },
    removeRelease: (id: string, version: string) => r<Download>("DELETE", `${base}/downloads/${enc(id)}/files/${enc(version)}`),
    /** Where the site gives an installer: by its file name, or the newest one of a download by its id. */
    downloadUrl: (name: string) => `${root}/sitio/descargas/${enc(name)}`,
    settings: () => r<LandingSettings>("GET", `${base}/settings`),
    saveSettings: (s: LandingSettings) => r<LandingSettings>("PUT", `${base}/settings`, s),
    /** Sends a test notice with the saved settings. */
    testNotify: () => r<unknown>("POST", `${base}/settings/test`, {}, 20000),
    leads: () => list(r<Lead[] | null>("GET", `${base}/leads`)),
    saveLead: (id: string, change: { status: LeadStatus; note: string }) => r<Lead>("PUT", `${base}/leads/${enc(id)}`, change),
    removeLead: (id: string) => r<void>("DELETE", `${base}/leads/${enc(id)}`),
    orders: () => list(r<Order[] | null>("GET", `${base}/orders`)),
    saveOrder: (id: string, change: { status: OrderStatus; note: string }) => r<Order>("PUT", `${base}/orders/${enc(id)}`, change),
    removeOrder: (id: string) => r<void>("DELETE", `${base}/orders/${enc(id)}`),
    receipt: async (id: string): Promise<Receipt> => {
      const path = `${base}/orders/${enc(id)}/receipt`;
      if (demo) {
        const x = await r<{ contentType: string; data: string }>("GET", path);
        return { blob: fromBase64(x.data, x.contentType), type: x.contentType };
      }
      const res = await client.binary("GET", path);
      const blob = await res.blob();
      return { blob, type: res.headers.get("Content-Type")?.split(";")[0]?.trim() || blob.type };
    },
    media: () => list(r<MediaItem[] | null>("GET", `${base}/media`)),
    uploadMedia: async (file: File): Promise<MediaItem> => {
      const path = `${base}/media?name=${enc(file.name)}`;
      if (demo) return r<MediaItem>("POST", path, { type: file.type, data: await toBase64(file) });
      return (await client.binary("POST", path, file)).json() as Promise<MediaItem>;
    },
    removeMedia: (name: string) => r<void>("DELETE", `${base}/media/${enc(name)}`),
    /** Where the landing serves an uploaded image (public, no sign-in). */
    mediaUrl: (file: Pick<MediaItem, "name" | "preview">) => file.preview ?? `${root}/sitio/media/${enc(file.name)}`,
    /** The public site of this service. */
    siteUrl: `${root}/`,
    summary: () => r<LandingSummary>("GET", `${base}/summary`),
    reset: (part: "content" | "plans") => r<unknown>("POST", `${base}/reset`, { part }),
  };
}

export type LandingApi = ReturnType<typeof landingApi>;

/** An amount as the landing writes it: the symbol, thousands with commas, cents only when there are any. */
export function money(amount: number, symbol: string): string {
  const cents = Math.round(amount * 100) % 100 !== 0;
  const n = Math.abs(amount).toLocaleString("en-US", { minimumFractionDigits: cents ? 2 : 0, maximumFractionDigits: 2 });
  return `${amount < 0 ? "-" : ""}${symbol ? `${symbol} ` : ""}${n}`;
}

/** A WhatsApp chat with a number as people write it ("+502 5555-1234"); empty when it has too few digits. */
export function whatsappLink(phone: string, text = ""): string {
  const digits = phone.replace(/\D/g, "");
  if (digits.length < 8) return "";
  return `https://wa.me/${digits}${text ? `?text=${encodeURIComponent(text)}` : ""}`;
}

/** A phone link that keeps the leading + and the digits. */
export function telLink(phone: string): string {
  const clean = phone.trim().replace(/[^\d+]/g, "");
  return clean.replace(/\D/g, "").length >= 6 ? `tel:${clean}` : "";
}

/** Moves the item at i by delta (-1 up, +1 down); the same list when it cannot move. */
export function move<V>(items: readonly V[], i: number, delta: number): V[] {
  const j = i + delta;
  if (i < 0 || i >= items.length || j < 0 || j >= items.length) return [...items];
  const next = [...items];
  [next[i], next[j]] = [next[j] as V, next[i] as V];
  return next;
}

/** An id not used by any plan yet, from a base such as "radio-pro" (radio-pro-2, radio-pro-3…). */
export function freeId(base: string, plans: readonly Pick<Plan, "id">[]): string {
  const root = base.toLowerCase().normalize("NFD").replace(/[\u0300-\u036f]/g, "").replace(/[^a-z0-9]+/g, "-").replace(/^-+|-+$/g, "") || "plan";
  const used = new Set(plans.map((p) => p.id));
  if (!used.has(root)) return root;
  for (let n = 2; ; n++) if (!used.has(`${root}-${n}`)) return `${root}-${n}`;
}

/** A new plan: monthly, active, not highlighted. */
export function blankPlan(plans: readonly Plan[], category = ""): Plan {
  return {
    id: freeId("plan", plans), category, name: "", tagline: "", price: 0, period: "month", setup: 0,
    features: [], highlighted: false, cta: "Contratar", payLink: "", active: true,
  };
}

/** A copy of a plan with its own id, right after it. */
export function duplicatePlan(plans: readonly Plan[], i: number, suffix: string): Plan[] {
  const p = plans[i];
  if (!p) return [...plans];
  const copy: Plan = { ...p, id: freeId(p.id, plans), name: `${p.name} ${suffix}`.trim(), features: [...p.features], highlighted: false };
  return [...plans.slice(0, i + 1), copy, ...plans.slice(i + 1)];
}

/** The files the site gives as downloads, and how big they may be (the server checks both). */
export const INSTALLER_KINDS = ["apk", "exe", "msi", "ipk", "wgt", "zip", "dmg", "deb"] as const;
export const MAX_INSTALLER = 400 * 1024 * 1024;

/** The version written in an installer's name (nodo-play-0.14.1.apk, com.nodo.tv_0.4.1_all.ipk); empty without one. */
export function versionInName(name: string): string {
  return /\d+(?:\.\d+)+/.exec(name.replace(/^.*[\\/]/, ""))?.[0] ?? "";
}

/** A new download, visible, without files yet. */
export function blankDownload(items: readonly Download[]): Download {
  return { id: freeId("app", items), product: "play", icon: "phone", name: "", text: "", steps: [], note: "", active: true, releases: [] };
}

/** The list with the versions of one download as the server left them. */
export function withReleases(items: readonly Download[], from: Download): Download[] {
  return items.map((d) => (d.id === from.id ? { ...d, releases: from.releases } : d));
}

/** Whether two drafts are the same (for the «sin guardar» state). */
export function same(a: unknown, b: unknown): boolean {
  return JSON.stringify(a) === JSON.stringify(b);
}

/** #rrggbb, the only accent the landing accepts. */
export function isHexColor(s: string): boolean {
  return /^#[0-9a-f]{6}$/i.test(s.trim());
}

/** Requests as a spreadsheet: one row each, the columns in Spanish. */
export function leadsCsv(leads: readonly Lead[], statusText: (s: LeadStatus) => string): string {
  const esc = (s: string) => (/[",\n;]/.test(s) ? `"${s.replace(/"/g, '""')}"` : s);
  const rows = ["fecha,nombre,empresa,correo,telefono,interes,mensaje,estado,nota"];
  for (const l of leads) {
    const date = new Date(l.created * 1000).toISOString().replace("T", " ").slice(0, 16);
    rows.push([date, l.name, l.company, l.email, l.phone, l.interest, l.message, statusText(l.status), l.note].map(esc).join(","));
  }
  return rows.join("\n") + "\n";
}

/** Saves text as a file the browser downloads. */
export function downloadText(text: string, name: string, type = "text/csv;charset=utf-8"): void {
  const a = document.createElement("a");
  a.href = URL.createObjectURL(new Blob(["\ufeff", text], { type }));
  a.download = name;
  a.click();
  setTimeout(() => URL.revokeObjectURL(a.href), 1000);
}

/** Bytes as people read them, for images (KB, MB). */
export function fileSize(n: number): string {
  if (n < 1000) return `${n} B`;
  if (n < 1_000_000) return `${Math.round(n / 1000)} KB`;
  return `${(n / 1_000_000).toLocaleString("es", { maximumFractionDigits: 1 })} MB`;
}

export const LEAD_STATUSES: LeadStatus[] = ["new", "contacted", "closed"];
export const ORDER_STATUSES: OrderStatus[] = ["pending", "review", "paid", "rejected", "cancelled"];
/** The orders that still need the operator: no payment confirmed or refused yet. */
export const OPEN_ORDER: ReadonlySet<OrderStatus> = new Set(["pending", "review"]);
