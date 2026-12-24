// The plans, by category, with a monthly / yearly switch when a year of a monthly plan gets a discount.
import { Check, Sparkles } from "lucide-react";
import { useMemo, useState } from "react";
import { orderTotal } from "../../../../src/core/landing/types";
import { money, PERIOD_LABEL, type LandingContent, type Plan } from "../site";
import { Reveal, SectionHead } from "../ui";

export function Pricing({ data, plans, onBuy, onQuote }: { data: LandingContent["pricing"]; plans: Plan[]; onBuy: (p: Plan, yearly: boolean) => void; onQuote: (p: Plan) => void }) {
  const cats = useMemo(() => [...new Set(plans.map((p) => p.category || "Planes"))], [plans]);
  const [cat, setCat] = useState(cats[0] ?? "");
  const [yearly, setYearly] = useState(false);
  const shown = plans.filter((p) => (p.category || "Planes") === (cats.includes(cat) ? cat : cats[0]));
  const canYear = data.yearlyDiscount > 0 && shown.some((p) => p.period === "month" && p.price > 0);
  if (plans.length === 0) return null;
  return (
    <section id="precios" className="relative py-24 lg:py-32">
      <div className="pointer-events-none absolute inset-0 -z-10 bg-[radial-gradient(ellipse_at_top,color-mix(in_oklab,var(--accent)_10%,transparent),transparent_60%)]" aria-hidden />
      <div className="mx-auto max-w-7xl px-5 sm:px-8">
        <SectionHead eyebrow="Precios" title={data.title} subtitle={data.subtitle} />
        <Reveal className="mb-10 flex flex-col items-center gap-4 sm:flex-row sm:justify-center">
          {cats.length > 1 && (
            <div role="tablist" aria-label="Tipo de plan" className="flex max-w-full flex-wrap justify-center gap-1 rounded-full border border-white/10 bg-white/[0.03] p-1">
              {cats.map((c) => (
                // native: the landing is not the panel; plain Tailwind controls keep it light
                <button key={c} type="button" role="tab" aria-selected={c === cat} onClick={() => setCat(c)} className={`rounded-full px-5 py-2 text-sm font-semibold transition ${c === cat ? "bg-white text-slate-950" : "text-slate-300 hover:text-white"}`}>
                  {c}
                </button>
              ))}
            </div>
          )}
          {canYear && (
            <div className="flex items-center gap-1 rounded-full border border-white/10 bg-white/[0.03] p-1" role="group" aria-label="Forma de pago">
              {[false, true].map((y) => (
                // native: the landing is not the panel; plain Tailwind controls keep it light
                <button key={String(y)} type="button" aria-pressed={yearly === y} onClick={() => setYearly(y)} className={`rounded-full px-4 py-2 text-sm font-semibold transition ${yearly === y ? "bg-accent text-slate-950" : "text-slate-300 hover:text-white"}`}>
                  {y ? `Anual −${data.yearlyDiscount}%` : "Mensual"}
                </button>
              ))}
            </div>
          )}
        </Reveal>
        <div key={cat} className={`mx-auto grid max-w-6xl gap-5 ${shown.length >= 3 ? "lg:grid-cols-3" : shown.length === 2 ? "md:grid-cols-2 max-w-4xl" : "max-w-md"}`}>
          {shown.map((p, i) => (
            <Reveal key={p.id} delay={i * 90}>
              <PlanCard plan={p} currency={data.currency} yearly={yearly && canYear} discount={data.yearlyDiscount} onBuy={() => (p.price > 0 ? onBuy(p, yearly && canYear && p.period === "month") : onQuote(p))} />
            </Reveal>
          ))}
        </div>
        {data.note && <p className="mx-auto mt-10 max-w-2xl text-center text-sm text-slate-500">{data.note}</p>}
      </div>
    </section>
  );
}

function PlanCard({ plan: p, currency, yearly, discount, onBuy }: { plan: Plan; currency: string; yearly: boolean; discount: number; onBuy: () => void }) {
  const quote = p.price <= 0;
  const year = yearly && p.period === "month";
  const perMonth = year ? (orderTotal({ ...p, setup: 0 }, true, discount) / 12) : p.price;
  return (
    <div className={`relative flex h-full flex-col rounded-3xl p-7 transition duration-300 hover:-translate-y-1 ${p.highlighted ? "border-2 border-accent/70 bg-gradient-to-b from-accent/[0.12] to-white/[0.02] shadow-[0_0_80px_-30px_var(--accent)]" : "border border-white/10 bg-white/[0.03] hover:border-white/20"}`}>
      {p.highlighted && (
        <span className="absolute -top-3.5 left-1/2 inline-flex -translate-x-1/2 items-center gap-1.5 whitespace-nowrap rounded-full bg-accent px-3.5 py-1 text-xs font-bold uppercase tracking-wide text-slate-950">
          <Sparkles className="size-3.5" aria-hidden /> Recomendado
        </span>
      )}
      <h3 className="text-xl font-bold text-white">{p.name}</h3>
      {p.tagline && <p className="mt-1 text-sm text-slate-400">{p.tagline}</p>}
      <div className="mt-6 flex flex-wrap items-baseline gap-x-2">
        {quote ? (
          <span className="text-4xl font-extrabold tracking-tight text-white">A cotizar</span>
        ) : (
          <>
            <span className="text-5xl font-extrabold tracking-tight text-white tabular-nums">{money(currency, Math.round(perMonth))}</span>
            <span className="text-slate-400">{PERIOD_LABEL[p.period]}</span>
          </>
        )}
      </div>
      <p className="mt-2 min-h-5 text-sm text-slate-500">
        {!quote && year && `${money(currency, orderTotal({ ...p, setup: 0 }, true, discount))} al año`}
        {!quote && p.setup > 0 && `${year ? " · " : ""}+ ${money(currency, p.setup)} de instalación`}
      </p>
      <ul className="my-7 grid gap-3">
        {p.features.map((f, k) => (
          <li key={k} className="flex gap-3 text-slate-300">
            <Check className="mt-0.5 size-5 shrink-0 text-accent" aria-hidden />
            <span className="min-w-0">{f}</span>
          </li>
        ))}
      </ul>
      {/* native: the landing is not the panel; plain Tailwind controls keep it light */}
      <button type="button" onClick={onBuy} className={`mt-auto w-full rounded-full px-6 py-3.5 font-semibold transition active:scale-[0.98] ${p.highlighted ? "bg-accent text-slate-950 hover:brightness-110" : "bg-white/10 text-white hover:bg-white/15"}`}>
        {p.cta || (quote ? "Cotizar" : "Contratar")}
      </button>
    </div>
  );
}
