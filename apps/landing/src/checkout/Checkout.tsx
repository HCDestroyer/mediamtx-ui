// Buying a plan: the customer's details and how to pay, then the order's reference with what to do next.
import { Loader, X } from "lucide-react";
import { useEffect, useRef, useState, type FormEvent } from "react";
import { orderTotal } from "../../../../src/core/landing/types";
import { Field } from "../sections/Bottom";
import { money, PERIOD_LABEL, saveOrder, sendOrder, type OrderView, type PayMethod, type Plan, type PublicSite } from "../site";
import { btnPrimary, field } from "../ui";
import { OrderStatus } from "./OrderStatus";

export type CheckoutState = { kind: "buy"; plan: Plan; yearly: boolean } | { kind: "order"; order: OrderView; token: string };

export function Checkout({ site, state, onClose }: { site: PublicSite; state: CheckoutState; onClose: () => void }) {
  const box = useRef<HTMLDivElement>(null);
  const [order, setOrder] = useState<{ order: OrderView; token: string } | null>(state.kind === "order" ? { order: state.order, token: state.token } : null);
  useEffect(() => {
    const prev = document.body.style.overflow;
    document.body.style.overflow = "hidden";
    const onKey = (e: KeyboardEvent) => e.key === "Escape" && onClose();
    window.addEventListener("keydown", onKey);
    box.current?.querySelector<HTMLElement>("input, button")?.focus();
    return () => {
      document.body.style.overflow = prev;
      window.removeEventListener("keydown", onKey);
    };
  }, [onClose]);
  return (
    <div className="fade-in fixed inset-0 z-50 flex items-end justify-center bg-black/70 backdrop-blur-sm sm:items-center sm:p-6" onMouseDown={(e) => e.target === e.currentTarget && onClose()}>
      <div ref={box} role="dialog" aria-modal="true" aria-labelledby="checkout-title" className="sheet-in relative max-h-[94dvh] w-full max-w-xl overflow-y-auto rounded-t-3xl border border-white/10 bg-[#0a0f1a] p-6 shadow-2xl sm:rounded-3xl sm:p-8">
        {/* native: the landing is not the panel; plain Tailwind controls keep it light */}
        <button type="button" onClick={onClose} aria-label="Cerrar" className="absolute right-4 top-4 inline-flex size-10 items-center justify-center rounded-full text-slate-400 hover:bg-white/10 hover:text-white">
          <X className="size-5" />
        </button>
        {order ? (
          <OrderStatus order={order.order} token={order.token} onChange={(o) => setOrder({ order: o, token: order.token })} />
        ) : state.kind === "buy" ? (
          <BuyForm site={site} plan={state.plan} yearly={state.yearly} onDone={(o) => setOrder({ order: o, token: o.token ?? "" })} />
        ) : null}
      </div>
    </div>
  );
}

function BuyForm({ site, plan, yearly, onDone }: { site: PublicSite; plan: Plan; yearly: boolean; onDone: (o: OrderView) => void }) {
  const methods = (
    [
      site.payments.transfer.enabled && { id: "transfer", label: "Transferencia o depósito", hint: "Te damos la cuenta y subes el comprobante." },
      site.payments.link.enabled && { id: "link", label: site.payments.link.label || "Pagar en línea", hint: "Pagas con tarjeta en la página de cobro." },
      site.payments.contact.enabled && { id: "contact", label: site.payments.contact.label || "Que me contacten", hint: "Te llamamos para acordar el pago." },
    ].filter(Boolean) as { id: PayMethod; label: string; hint: string }[]
  );
  const [method, setMethod] = useState<PayMethod>(methods[0]?.id ?? "contact");
  const [f, setF] = useState({ name: "", company: "", email: "", phone: "", message: "", website: "" });
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const total = orderTotal(plan, yearly, site.content.pricing.yearlyDiscount);
  const cur = site.content.pricing.currency;
  const set = (k: keyof typeof f) => (v: string) => setF((x) => ({ ...x, [k]: v }));

  const submit = async (e: FormEvent) => {
    e.preventDefault();
    setBusy(true);
    setError("");
    try {
      const o = await sendOrder({ plan: plan.id, yearly, method, ...f });
      if (o.token) saveOrder({ id: o.id, token: o.token, ref: o.ref, planName: o.planName, at: Date.now() });
      onDone(o);
    } catch (err) {
      setError((err as Error).message);
    } finally {
      setBusy(false);
    }
  };

  return (
    <form onSubmit={submit} className="grid gap-5">
      <div className="pr-10">
        <p className="text-sm font-semibold uppercase tracking-[0.18em] text-accent">{plan.category || "Plan"}</p>
        <h2 id="checkout-title" className="mt-1 text-2xl font-bold text-white">
          Contratar {plan.name}
        </h2>
      </div>
      <div className="rounded-2xl border border-white/10 bg-white/[0.03] p-5">
        <div className="flex flex-wrap items-baseline justify-between gap-2">
          <span className="text-slate-400">{yearly ? "Un año, con descuento" : plan.period === "once" ? "Pago único" : plan.period === "year" ? "Un año" : "Primer mes"}</span>
          <span className="text-3xl font-extrabold text-white tabular-nums">{money(cur, total)}</span>
        </div>
        <p className="mt-1 text-sm text-slate-500">
          {money(cur, plan.price)}
          {PERIOD_LABEL[plan.period]}
          {plan.setup > 0 && ` · incluye ${money(cur, plan.setup)} de instalación`}
        </p>
      </div>
      <div className="grid gap-4 sm:grid-cols-2">
        <Field label="Nombre" required value={f.name} onChange={set("name")} autoComplete="name" />
        <Field label="Empresa" value={f.company} onChange={set("company")} autoComplete="organization" />
        <Field label="Correo" type="email" required value={f.email} onChange={set("email")} autoComplete="email" />
        <Field label="Teléfono o WhatsApp" type="tel" required value={f.phone} onChange={set("phone")} autoComplete="tel" />
      </div>
      <fieldset className="grid gap-2">
        <legend className="mb-2 text-sm font-medium text-slate-300">Cómo quieres pagar</legend>
        {methods.map((m) => (
          <label key={m.id} className={`flex cursor-pointer gap-3 rounded-2xl border p-4 transition ${method === m.id ? "border-accent/70 bg-accent/[0.07]" : "border-white/10 hover:border-white/20"}`}>
            {/* native: the landing is not the panel; plain Tailwind controls keep it light */}
            <input type="radio" name="method" value={m.id} checked={method === m.id} onChange={() => setMethod(m.id)} className="mt-1 size-4 accent-[var(--accent)]" />
            <span className="min-w-0">
              <span className="block font-semibold text-white">{m.label}</span>
              <span className="block text-sm text-slate-400">{m.hint}</span>
            </span>
          </label>
        ))}
      </fieldset>
      <label className="grid gap-1.5">
        <span className="text-sm font-medium text-slate-300">Comentarios (opcional)</span>
        {/* native: the landing is not the panel; plain Tailwind controls keep it light */}
        <textarea rows={2} maxLength={2000} value={f.message} onChange={(e) => set("message")(e.target.value)} className={`${field} resize-y`} />
      </label>
      <div aria-hidden className="absolute -left-[9999px] h-0 overflow-hidden">
        {/* native: honeypot for bots, hidden from people */}
        <input tabIndex={-1} autoComplete="off" name="website" value={f.website} onChange={(e) => set("website")(e.target.value)} />
      </div>
      {error && <p className="text-sm text-rose-400" role="alert">{error}</p>}
      {/* native: the landing is not the panel; plain Tailwind controls keep it light */}
      <button type="submit" disabled={busy || methods.length === 0} className={btnPrimary}>
        {busy && <Loader className="size-5 animate-spin" aria-hidden />} Confirmar pedido
      </button>
      <p className="text-center text-xs text-slate-500">Activamos tu servicio cuando confirmamos el pago.</p>
    </form>
  );
}
