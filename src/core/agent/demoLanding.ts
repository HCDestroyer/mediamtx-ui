import type { HttpResponse } from "../http";
import type { Download, LandingContent, LandingSettings, Lead, Order, OrderStatus, PaymentSettings, Plan } from "../landing/types";
import type { MediaItem } from "./landing";

const ok = (data: unknown, code = 200): HttpResponse => ({ status: code, ok: true, data });
const fail = (code: number, error: string): HttpResponse => ({ status: code, ok: false, data: { error } });
const clone = <V>(v: V): V => JSON.parse(JSON.stringify(v)) as V;

interface Factory {
  content: LandingContent;
  plans: Plan[];
  downloads: Download[];
  payments: PaymentSettings;
}

/** The factory content, in its own chunk: only the demo needs it in the panel. */
const factory = (): Promise<Factory> => import("../../../agent/modules/landing/defaults.json").then((m) => (m.default ?? m) as unknown as Factory);

const svg = (body: string, w = 240, h = 120) =>
  `data:image/svg+xml;base64,${btoa(`<svg xmlns="http://www.w3.org/2000/svg" width="${w}" height="${h}" viewBox="0 0 ${w} ${h}">${body}</svg>`)}`;

const LOGO = svg(
  `<rect width="240" height="120" rx="24" fill="#0b1120"/><circle cx="60" cy="60" r="26" fill="#b8ff3d"/><circle cx="60" cy="60" r="10" fill="#0b1120"/>` +
  `<text x="100" y="74" font-family="Arial, sans-serif" font-size="40" font-weight="700" fill="#fff">Nodo</text>`,
);

/** A photo of a deposit slip, drawn: what a customer would upload. */
const RECEIPT_SVG = btoa(
  `<svg xmlns="http://www.w3.org/2000/svg" width="360" height="480" viewBox="0 0 360 480"><rect width="360" height="480" fill="#f8fafc"/>` +
  `<rect x="24" y="24" width="312" height="432" rx="12" fill="#fff" stroke="#cbd5e1"/><text x="48" y="72" font-family="Arial" font-size="22" font-weight="700" fill="#0f172a">Comprobante de dep&#243;sito</text>` +
  `<text x="48" y="120" font-family="Arial" font-size="15" fill="#475569">Referencia: N-7K2QF</text><text x="48" y="150" font-family="Arial" font-size="15" fill="#475569">Monto: Q 2,490.00</text>` +
  `<text x="48" y="180" font-family="Arial" font-size="15" fill="#475569">Fecha: hoy</text><rect x="48" y="380" width="264" height="40" rx="8" fill="#dcfce7"/>` +
  `<text x="72" y="406" font-family="Arial" font-size="16" fill="#166534">Operaci&#243;n exitosa</text></svg>`,
);

/** The smallest PDF a viewer opens: one page that says it is a receipt. */
const RECEIPT_PDF = btoa(
  "%PDF-1.4\n1 0 obj<</Type/Catalog/Pages 2 0 R>>endobj\n2 0 obj<</Type/Pages/Kids[3 0 R]/Count 1>>endobj\n" +
  "3 0 obj<</Type/Page/Parent 2 0 R/MediaBox[0 0 300 200]/Contents 4 0 R/Resources<</Font<</F1 5 0 R>>>>>>endobj\n" +
  "4 0 obj<</Length 52>>stream\nBT /F1 18 Tf 40 100 Td (Comprobante N-9PL4D) Tj ET\nendstream endobj\n" +
  "5 0 obj<</Type/Font/Subtype/Type1/BaseFont/Helvetica>>endobj\ntrailer<</Root 1 0 R>>\n%%EOF\n",
);

/** «Sitio web» in the demo: the factory content and plans, a few requests and orders, the same answers as the agent. */
export function createDemoLanding(now: () => number) {
  const sec = () => Math.floor(now() / 1000);
  const ago = (h: number) => sec() - Math.round(h * 3600);
  let content: LandingContent | null = null;
  let plans: Plan[] = [];
  let downloads: Download[] = [];
  const release = (version: string, file: string, size: number, h: number) => ({ version, file, size, sha256: "0".repeat(64), at: ago(h) });
  let settings: LandingSettings | null = null;
  let media: MediaItem[] = [{ name: "logo-nodo.svg", type: "image/svg+xml", size: 1240, preview: LOGO }];
  let leads: Lead[] = [
    { id: "l5", created: ago(0.4), name: "María José Castillo", company: "Hotel Casa Antigua", email: "reservas@hotelcasaantigua.example", phone: "+502 5521 8890",
      interest: "Hoteles", message: "Tenemos 42 habitaciones con televisores LG. Queremos la bienvenida con nuestro logo y los canales nacionales.", status: "new", note: "" },
    { id: "l4", created: ago(3), name: "Carlos Méndez", company: "FibraNet Quetzaltenango", email: "carlos@fibranet.example", phone: "4410 2233",
      interest: "Proveedores de fibra (FTTH)", message: "Unos 1 800 abonados en FTTH. ¿Se puede usar multicast con nuestra OLT?", status: "new", note: "" },
    { id: "l3", created: ago(27), name: "Ana Lucía Pérez", company: "Radio Stereo Luz", email: "ana@stereoluz.example", phone: "+502 3090 1122",
      interest: "Radios", message: "Queremos transmitir por internet y vender tandas con informe.", status: "contacted", note: "Le enviamos la propuesta del plan Radio Pro." },
    { id: "l2", created: ago(52), name: "Administración General", company: "Residenciales Vista al Mar",
      email: "administracion.general.de.operaciones@residencialesvistaalmar.example", phone: "", interest: "Residenciales y condominios",
      message: "Cotización para 120 apartamentos con dos pantallas cada uno.", status: "new", note: "" },
    { id: "l1", created: ago(200), name: "Jorge Ramírez", company: "Condominio Las Brisas", email: "jorge.ramirez@lasbrisas.example", phone: "5566 7788",
      interest: "Residenciales y condominios", message: "Solo quería saber precios.", status: "closed", note: "No continuó." },
  ];
  const customer = (name: string, company: string, email: string, phone: string) => ({ name, company, email, phone });
  let orders: Order[] = [
    { id: "o4", ref: "N-7K2QF", created: ago(5), updated: ago(1), plan: "tv-crecimiento", planName: "Crecimiento", period: "month", yearly: false, total: 2490, currency: "Q",
      method: "transfer", customer: customer("Luis Fernando Ochoa", "Inversiones Cable Sur", "pagos@cablesur.example", "+502 7765 4433"),
      message: "Empezamos con 300 pantallas.", status: "review", receipt: { type: "image/svg+xml", size: 1890, at: ago(1) }, note: "",
      history: [{ at: ago(5), status: "pending", by: "cliente" }, { at: ago(1), status: "review", by: "cliente" }] },
    { id: "o3", ref: "N-3MX8A", created: ago(20), updated: ago(20), plan: "radio-pro", planName: "Radio Pro", period: "month", yearly: true, total: 6018, currency: "Q",
      method: "link", customer: customer("Ana Lucía Pérez", "Radio Stereo Luz", "ana@stereoluz.example", "+502 3090 1122"), message: "", status: "pending", note: "",
      history: [{ at: ago(20), status: "pending", by: "cliente" }] },
    { id: "o2", ref: "N-9PL4D", created: ago(80), updated: ago(60), plan: "hotel", planName: "Hotel", period: "month", yearly: false, total: 2700, currency: "Q",
      method: "transfer", customer: customer("Gabriela Son", "Hotel Lago Azul", "gerencia@hotellagoazul.example", "4120 9988"), message: "Incluye la instalación.",
      status: "paid", receipt: { type: "application/pdf", size: 820, at: ago(70) }, note: "Servicio activado.",
      history: [{ at: ago(80), status: "pending", by: "cliente" }, { at: ago(70), status: "review", by: "cliente" }, { at: ago(60), status: "paid", by: "admin" }] },
    { id: "o1", ref: "N-2HD7W", created: ago(300), updated: ago(280), plan: "radio-basica", planName: "Radio", period: "month", yearly: false, total: 250, currency: "Q",
      method: "contact", customer: customer("Pedro Xol", "", "pedro.xol@correo.example", "5011 2299"), message: "", status: "cancelled", note: "Pidió cancelar.",
      history: [{ at: ago(300), status: "pending", by: "cliente" }, { at: ago(280), status: "cancelled", by: "admin" }] },
  ];

  const load = async () => {
    if (content) return;
    const f = await factory();
    content = clone(f.content);
    plans = clone(f.plans);
    const files: Record<string, Download["releases"]> = {
      "play-android": [release("0.14.1", "nodo-play-0.14.1.apk", 22_400_000, 20), release("0.13.2", "nodo-play-0.13.2.apk", 21_900_000, 400)],
      "play-windows": [release("0.1.2", "nodo-play-0.1.2-setup.exe", 4_900_000, 30)],
    };
    downloads = clone(f.downloads).map((d) => ({ ...d, releases: files[d.id] ?? [] }));
    settings = {
      enabled: true,
      payments: { ...clone(f.payments), transfer: { enabled: true, details: "Banco: Banco de ejemplo\nCuenta monetaria: 000-000000-0\nA nombre de: Nodo, S.A.\nEscriba la referencia del pedido en la boleta." } },
      notify: { telegramChat: "", telegramSet: false, webhook: "" },
    };
  };
  const summary = () => ({
    newLeads: leads.filter((l) => l.status === "new").length,
    pendingOrders: orders.filter((o) => o.status === "pending" || o.status === "review").length,
    reviewOrders: orders.filter((o) => o.status === "review").length,
  });
  const view = (s: LandingSettings): LandingSettings => ({ ...s, notify: { telegramChat: s.notify.telegramChat, telegramSet: s.notify.telegramSet, webhook: s.notify.webhook } });

  return async (method: string, path: string, url: string, body: unknown): Promise<HttpResponse> => {
    await load();
    const sub = path.slice("/api/v1/landing".length);
    if (sub === "/content" && method === "GET") return ok(content);
    if (sub === "/content" && method === "PUT") return ok((content = clone(body as LandingContent)));
    if (sub === "/plans" && method === "GET") return ok(plans);
    if (sub === "/plans" && method === "PUT") {
      const next = body as Plan[];
      if (!Array.isArray(next)) return fail(400, "plans must be a list");
      if (new Set(next.map((p) => p.id)).size !== next.length) return fail(400, "two plans have the same id");
      if (next.some((p) => !p.name.trim())) return fail(400, "every plan needs a name");
      return ok((plans = clone(next)));
    }
    if (sub === "/downloads" && method === "GET") return ok(downloads);
    if (sub === "/downloads" && method === "PUT") {
      const next = body as Download[];
      if (!Array.isArray(next)) return fail(400, "downloads must be a list");
      if (next.some((d) => !d.name.trim())) return fail(400, "every download needs a name");
      return ok((downloads = clone(next).map((d) => ({ ...d, releases: downloads.find((x) => x.id === d.id)?.releases ?? [] }))));
    }
    const rel = /^\/downloads\/([^/]+)\/files(?:\/([^/]+))?$/.exec(sub);
    if (rel) {
      const d = downloads.find((x) => x.id === decodeURIComponent(rel[1] ?? ""));
      if (!d) return fail(404, "no such download");
      const q = new URL(url).searchParams;
      const version = method === "DELETE" ? decodeURIComponent(rel[2] ?? "") : (q.get("version") ?? "");
      const others = d.releases.filter((x) => x.version !== version);
      if (method === "DELETE") d.releases = others;
      else d.releases = [release(version, q.get("name") ?? "app", (body as { size?: number })?.size ?? 0, 0), ...others];
      return ok(clone(d), method === "DELETE" ? 200 : 201);
    }
    if (sub === "/settings" && method === "GET" && settings) return ok(view(settings));
    if (sub === "/settings" && method === "PUT" && settings) {
      const s = body as LandingSettings;
      const set = s.notify.clearTelegram ? false : s.notify.telegramToken ? true : Boolean(settings.notify.telegramSet);
      settings = { enabled: s.enabled, payments: clone(s.payments), notify: { telegramChat: s.notify.telegramChat, telegramSet: set, webhook: s.notify.webhook } };
      return ok(view(settings));
    }
    if (sub === "/settings/test" && method === "POST") {
      if (!settings?.notify.telegramSet && !settings?.notify.webhook) return fail(400, "no notice is set up: add a Telegram bot or a webhook first");
      return ok({ sent: true });
    }
    if (sub === "/summary") return ok(summary());
    if (sub === "/reset" && method === "POST") {
      const f = await factory();
      const part = (body as { part?: string })?.part;
      if (part === "content") return ok((content = clone(f.content)));
      if (part === "plans") return ok((plans = clone(f.plans)));
      return fail(400, "part must be content or plans");
    }
    if (sub === "/leads" && method === "GET") return ok(leads);
    const lead = /^\/leads\/([^/]+)$/.exec(sub);
    if (lead) {
      const id = decodeURIComponent(lead[1] ?? "");
      const found = leads.find((l) => l.id === id);
      if (!found) return fail(404, "no such request");
      if (method === "DELETE") {
        leads = leads.filter((l) => l.id !== id);
        return ok(null, 204);
      }
      if (method === "PUT") {
        const c = body as Pick<Lead, "status" | "note">;
        Object.assign(found, { status: c.status, note: c.note });
        return ok(found);
      }
    }
    if (sub === "/orders" && method === "GET") return ok(orders);
    const order = /^\/orders\/([^/]+)(\/receipt)?$/.exec(sub);
    if (order) {
      const id = decodeURIComponent(order[1] ?? "");
      const found = orders.find((o) => o.id === id);
      if (!found) return fail(404, "no such order");
      if (order[2]) {
        if (!found.receipt) return fail(404, "the order has no receipt");
        return ok({ contentType: found.receipt.type, data: found.receipt.type === "application/pdf" ? RECEIPT_PDF : RECEIPT_SVG });
      }
      if (method === "DELETE") {
        orders = orders.filter((o) => o.id !== id);
        return ok(null, 204);
      }
      if (method === "PUT") {
        const c = body as { status: OrderStatus; note: string };
        if (c.status !== found.status) found.history = [...found.history, { at: sec(), status: c.status, by: "admin" }];
        Object.assign(found, { status: c.status, note: c.note, updated: sec() });
        return ok(found);
      }
    }
    if (sub === "/media" && method === "GET") return ok(media);
    if (sub === "/media" && method === "POST") {
      const b = body as { type?: string; data?: string };
      if (!b?.type?.startsWith("image/") || !b.data) return fail(400, "only images (PNG, JPEG, WebP, SVG)");
      const size = Math.floor((b.data.length * 3) / 4);
      if (size > 2 * 1024 * 1024) return fail(413, "the image is over 2 MB");
      const wanted = (new URL(url).searchParams.get("name") || "imagen").toLowerCase().replace(/[^a-z0-9._-]+/g, "-");
      let name = wanted;
      for (let n = 2; media.some((m) => m.name === name); n++) name = wanted.replace(/(\.[a-z0-9]+)?$/, `-${n}$1`);
      const item: MediaItem = { name, type: b.type, size, preview: `data:${b.type};base64,${b.data}` };
      media = [...media, item];
      return ok(item, 201);
    }
    const file = /^\/media\/([^/]+)$/.exec(sub);
    if (file && method === "DELETE") {
      const name = decodeURIComponent(file[1] ?? "");
      if (!media.some((m) => m.name === name)) return fail(404, "no such image");
      media = media.filter((m) => m.name !== name);
      return ok(null, 204);
    }
    return fail(404, "not found");
  };
}
