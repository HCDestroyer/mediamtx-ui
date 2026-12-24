// What the landing reads from and sends to the Nodo service (/api/sitio/*, contract in .claude/plan/landing.md).
import type { Card, Download, LandingContent, OrderView, PayMethod, Plan, PublicSite } from "../../../src/core/landing/types";

export type { Card, Download, LandingContent, OrderView, PayMethod, Plan, PublicSite };

/** The service's own answer, or the factory content when it cannot be reached (vite dev, or the API down). */
export async function loadSite(): Promise<PublicSite> {
  try {
    const r = await fetch("/api/sitio/site", { headers: { Accept: "application/json" } });
    if (!r.ok) throw new Error(String(r.status));
    const site = (await r.json()) as PublicSite;
    return { ...site, downloads: site.downloads ?? [] };
  } catch {
    const d = (await import("../../../agent/modules/landing/defaults.json")).default as unknown as {
      content: PublicSite["content"];
      plans: PublicSite["plans"];
      downloads: PublicSite["downloads"];
      payments: { transfer: { enabled: boolean }; link: { enabled: boolean; label: string }; contact: { enabled: boolean; label: string } };
    };
    return {
      content: d.content,
      plans: d.plans.filter((p) => p.active),
      downloads: d.downloads,
      payments: { transfer: { enabled: true }, link: { enabled: false, label: d.payments.link.label }, contact: d.payments.contact },
    };
  }
}

/** The kind of device that is looking, as the downloads' ids end: its own app is offered first. */
export function guessDevice(ua: string): "android" | "windows" | "lg" | "samsung" | "" {
  if (/web0s|webos/i.test(ua)) return "lg";
  if (/tizen/i.test(ua)) return "samsung";
  if (/android/i.test(ua)) return "android";
  if (/windows nt/i.test(ua)) return "windows";
  return "";
}

async function send<T>(method: string, url: string, body: unknown): Promise<T> {
  const r = await fetch(url, { method, headers: { "Content-Type": "application/json", Accept: "application/json" }, body: JSON.stringify(body) });
  if (!r.ok) throw new Error(await failure(r));
  return (await r.json()) as T;
}

async function failure(r: Response): Promise<string> {
  if (r.status === 429) return "Has enviado muchos datos seguidos. Espera un minuto y vuelve a intentarlo.";
  try {
    const j = (await r.json()) as { error?: string };
    if (j.error) return j.error;
  } catch {
    /* not JSON */
  }
  return "No se pudo enviar. Revisa tu conexión y vuelve a intentarlo.";
}

export interface LeadForm {
  name: string;
  company: string;
  email: string;
  phone: string;
  interest: string;
  message: string;
  website: string; // honeypot: people never see it
}

export const sendLead = (f: LeadForm) => send<{ id: string }>("POST", "/api/sitio/leads", f);

export interface OrderForm {
  plan: string;
  yearly: boolean;
  method: PayMethod;
  name: string;
  company: string;
  email: string;
  phone: string;
  message: string;
  website: string;
}

export const sendOrder = (f: OrderForm) => send<OrderView>("POST", "/api/sitio/orders", f);

export async function getOrder(id: string, token: string): Promise<OrderView> {
  const r = await fetch(`/api/sitio/orders/${encodeURIComponent(id)}?t=${encodeURIComponent(token)}`, { headers: { Accept: "application/json" } });
  if (!r.ok) throw new Error(await failure(r));
  return (await r.json()) as OrderView;
}

export const RECEIPT_TYPES = ["image/jpeg", "image/png", "image/webp", "application/pdf"];
export const RECEIPT_MAX = 5 << 20;

export async function sendReceipt(id: string, token: string, file: File): Promise<OrderView> {
  if (!RECEIPT_TYPES.includes(file.type)) throw new Error("Sube una foto (JPG, PNG o WebP) o un PDF.");
  if (file.size > RECEIPT_MAX) throw new Error("El archivo pasa de 5 MB.");
  const r = await fetch(`/api/sitio/orders/${encodeURIComponent(id)}/receipt?t=${encodeURIComponent(token)}`, { method: "PUT", headers: { "Content-Type": file.type }, body: file });
  if (!r.ok) throw new Error(await failure(r));
  return (await r.json()) as OrderView;
}

/** Orders made from this browser, so the visitor finds them again (the token never leaves the browser otherwise). */
const KEY = "nodo-pedidos";

export interface SavedOrder {
  id: string;
  token: string;
  ref: string;
  planName: string;
  at: number;
}

export function savedOrders(): SavedOrder[] {
  try {
    const v = JSON.parse(localStorage.getItem(KEY) ?? "[]") as SavedOrder[];
    return Array.isArray(v) ? v.slice(0, 10) : [];
  } catch {
    return [];
  }
}

export function saveOrder(o: SavedOrder) {
  try {
    localStorage.setItem(KEY, JSON.stringify([o, ...savedOrders().filter((x) => x.id !== o.id)].slice(0, 10)));
  } catch {
    /* private mode */
  }
}

export function forgetOrder(id: string) {
  try {
    localStorage.setItem(KEY, JSON.stringify(savedOrders().filter((x) => x.id !== id)));
  } catch {
    /* private mode */
  }
}

/** Money the way Guatemala writes it: Q 2,490 or Q 1,234.50. */
export function money(currency: string, n: number): string {
  const whole = Number.isInteger(n);
  return `${currency} ${n.toLocaleString("en-US", { minimumFractionDigits: whole ? 0 : 2, maximumFractionDigits: 2 })}`;
}

export const PERIOD_LABEL = { month: "/mes", year: "/año", once: "pago único" } as const;

/** The digits of a phone number for a wa.me link. */
export const waDigits = (s: string) => s.replace(/\D/g, "");
