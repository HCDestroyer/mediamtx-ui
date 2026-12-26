// The public website of the Nodo service (module "landing", Servicio edition): what the landing page shows, the
// plans it sells, the requests and orders it receives. Shared by the landing (apps/landing) and the panel's
// «Sitio web» pages; the Go side is agent/modules/landing (same JSON). Contract: .claude/plan/landing.md.

/** A card of a list section: icon is a key of the landing's icon set (tv, radio, hotel, fiber, wifi, phone…). */
export interface Card {
  icon: string;
  title: string;
  text: string;
  points?: string[];
}

export interface Faq {
  q: string;
  a: string;
}

export interface FooterLink {
  label: string;
  url: string;
}

/** Sections the operator can hide. */
export const SECTION_KEYS = ["sectors", "solutions", "apps", "steps", "features", "radio", "panel", "downloads", "pricing", "faq", "contact"] as const;
export type SectionKey = (typeof SECTION_KEYS)[number];

export interface LandingContent {
  seo: { title: string; description: string };
  /** logo is the name of an uploaded image (GET /sitio/media/<name>); empty draws the wordmark. accent is #rrggbb. */
  brand: { name: string; tagline: string; logo: string; accent: string };
  hero: { eyebrow: string; title: string; highlight: string; subtitle: string; primaryCta: string; secondaryCta: string };
  sectors: string[];
  solutions: { title: string; subtitle: string; items: Card[] };
  apps: { title: string; subtitle: string; items: Card[] };
  steps: { title: string; subtitle: string; items: Card[] };
  features: { title: string; subtitle: string; items: Card[] };
  radio: { title: string; subtitle: string; points: string[] };
  panel: { title: string; subtitle: string; points: string[] };
  /** The heading of the downloads; the downloads themselves are PublicSite.downloads. */
  downloads: { title: string; subtitle: string };
  /** currency is the symbol shown before prices ("Q"); yearlyDiscount is the % off when paying a year of a monthly plan. */
  pricing: { title: string; subtitle: string; currency: string; yearlyDiscount: number; note: string };
  faq: { title: string; items: Faq[] };
  contact: { title: string; subtitle: string; email: string; phone: string; whatsapp: string; address: string; hours: string };
  footer: { text: string; links: FooterLink[] };
  /** Visible sections; a missing key is visible. */
  sections: Partial<Record<SectionKey, boolean>>;
}

export type PlanPeriod = "month" | "year" | "once";

/** price 0 is «A cotizar»: the plan only takes a request, never an order. */
export interface Plan {
  id: string;
  category: string;
  name: string;
  tagline: string;
  price: number;
  period: PlanPeriod;
  /** One-time setup charged with the first payment; 0 is none. */
  setup: number;
  features: string[];
  highlighted: boolean;
  cta: string;
  /** Payment page of this plan at the operator's payment provider; empty uses the general link of the settings. */
  payLink: string;
  active: boolean;
}

/** A published version of a download: file is its name under /sitio/descargas/. */
export interface Release {
  version: string;
  file: string;
  size: number;
  sha256: string;
  at: number; // unix seconds
}

export type DownloadProduct = "play" | "radio" | "enlace" | "estudio";

/** An app for a kind of device. Without releases the landing offers to ask for it. */
export interface Download {
  id: string; // also its fixed link, /sitio/descargas/<id>: the newest version
  product: DownloadProduct;
  icon: string;
  name: string;
  text: string;
  steps: string[];
  note: string;
  active: boolean;
  /** The newest first. They change with the files, never by saving the list. */
  releases: Release[];
}

export type PayMethod = "transfer" | "link" | "contact";

export interface PaymentSettings {
  /** details is free text: bank, account holder, account number… shown after the order. */
  transfer: { enabled: boolean; details: string };
  link: { enabled: boolean; label: string; url: string };
  contact: { enabled: boolean; label: string };
}

/** GET /api/sitio/site: what the landing needs, without anything private. */
export interface PublicSite {
  content: LandingContent;
  plans: Plan[]; // active ones, in the operator's order; payLink stripped
  downloads: Download[]; // active ones
  payments: {
    transfer: { enabled: boolean };
    link: { enabled: boolean; label: string };
    contact: { enabled: boolean; label: string };
  };
}

export type LeadStatus = "new" | "contacted" | "closed";

export interface Lead {
  id: string;
  created: number; // unix seconds
  name: string;
  company: string;
  email: string;
  phone: string;
  interest: string;
  message: string;
  status: LeadStatus;
  note: string;
}

export type OrderStatus = "pending" | "review" | "paid" | "rejected" | "cancelled";

export interface OrderEvent {
  at: number;
  status: OrderStatus;
  by: string; // "cliente", an account name, or "sistema"
}

export interface Order {
  id: string;
  ref: string; // N-XXXXX, what the customer writes in the transfer
  created: number;
  updated: number;
  plan: string;
  planName: string;
  period: PlanPeriod;
  yearly: boolean;
  total: number;
  currency: string;
  method: PayMethod;
  customer: { name: string; company: string; email: string; phone: string };
  message: string;
  status: OrderStatus;
  receipt?: { type: string; size: number; at: number };
  note: string;
  history: OrderEvent[];
}

/** POST /api/sitio/orders answer and GET /api/sitio/orders/{id}?t= */
export interface OrderView {
  id: string;
  ref: string;
  token?: string; // only in the POST answer
  status: OrderStatus;
  planName: string;
  total: number;
  currency: string;
  period: PlanPeriod;
  yearly: boolean;
  method: PayMethod;
  payLink?: string;
  transferDetails?: string;
  receipt: boolean;
}

export interface LandingSettings {
  /** Off: the root of the service goes straight to the panel. */
  enabled: boolean;
  payments: PaymentSettings;
  /** telegramToken is write-only: GET answers telegramSet instead; PUT with "" keeps it, clearTelegram removes it. */
  notify: { telegramChat: string; telegramSet?: boolean; telegramToken?: string; clearTelegram?: boolean; webhook: string };
}

export interface LandingSummary {
  newLeads: number;
  pendingOrders: number; // pending + review
  reviewOrders: number;
}

export interface MediaFile {
  name: string;
  type: string;
  size: number;
}

/** Total of an order, the same rule as the server: a year of a monthly plan gets the discount; setup is added. */
export function orderTotal(plan: Pick<Plan, "price" | "period" | "setup">, yearly: boolean, yearlyDiscount: number): number {
  const base = plan.period === "month" && yearly ? plan.price * 12 * (1 - Math.min(Math.max(yearlyDiscount, 0), 90) / 100) : plan.price;
  return Math.round((base + (plan.setup || 0)) * 100) / 100;
}
