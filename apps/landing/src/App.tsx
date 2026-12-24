// The landing page of the Nodo service: everything it shows comes from the service (the panel's «Sitio web» pages).
import { ShoppingBag, X } from "lucide-react";
import { useCallback, useEffect, useMemo, useState } from "react";
import { Checkout, type CheckoutState } from "./checkout/Checkout";
import { Contact, Faq, Footer } from "./sections/Bottom";
import { Downloads } from "./sections/Downloads";
import { Pricing } from "./sections/Pricing";
import { Apps, Features, Solutions, Steps, Story } from "./sections/Showcase";
import { Hero, Nav, Sectors, type NavLink } from "./sections/Top";
import { forgetOrder, getOrder, loadSite, savedOrders, type PublicSite, type SavedOrder } from "./site";

export default function App() {
  const [site, setSite] = useState<PublicSite | null>(null);
  const [checkout, setCheckout] = useState<CheckoutState | null>(null);
  const [interest, setInterest] = useState("");
  const [mine, setMine] = useState<SavedOrder[]>(() => savedOrders());

  useEffect(() => {
    loadSite().then(setSite);
  }, []);

  useEffect(() => {
    if (!site) return;
    const c = site.content;
    document.documentElement.style.setProperty("--accent", /^#[0-9a-f]{6}$/i.test(c.brand.accent) ? c.brand.accent : "#b8ff3d");
    document.title = c.seo.title || c.brand.name;
  }, [site]);

  const close = useCallback(() => {
    setCheckout(null);
    setMine(savedOrders());
  }, []);

  const links = useMemo<NavLink[]>(() => {
    if (!site) return [];
    const on = (k: keyof PublicSite["content"]["sections"]) => site.content.sections[k] !== false;
    return [
      on("solutions") && { id: "soluciones", label: "Soluciones" },
      on("apps") && { id: "apps", label: "Nodo Play" },
      on("radio") && { id: "radio", label: "Radio" },
      on("panel") && { id: "panel", label: "Panel" },
      on("downloads") && site.downloads.length > 0 && { id: "descargas", label: "Descargas" },
      on("pricing") && site.plans.length > 0 && { id: "precios", label: "Precios" },
      on("faq") && { id: "preguntas", label: "Preguntas" },
    ].filter(Boolean) as NavLink[];
  }, [site]);

  if (!site) return <Splash />;
  const c = site.content;
  const on = (k: keyof typeof c.sections) => c.sections[k] !== false;
  const accent = /^#[0-9a-f]{6}$/i.test(c.brand.accent) ? c.brand.accent : "#b8ff3d";
  const interests = [...new Set([...site.plans.map((p) => p.category), interest, "Otro"].filter(Boolean))];

  const openOrder = async (o: SavedOrder) => {
    try {
      setCheckout({ kind: "order", order: await getOrder(o.id, o.token), token: o.token });
    } catch {
      forgetOrder(o.id);
      setMine(savedOrders());
    }
  };

  return (
    <>
      <a href="#contenido" className="sr-only focus:not-sr-only focus:fixed focus:left-4 focus:top-4 focus:z-50 focus:rounded-full focus:bg-accent focus:px-4 focus:py-2 focus:text-slate-950">
        Saltar al contenido
      </a>
      <Nav brand={c.brand} links={links} cta={c.hero.secondaryCta} />
      <main id="contenido">
        <Hero hero={c.hero} accent={accent} />
        {on("sectors") && <Sectors items={c.sectors} />}
        {on("solutions") && <Solutions data={c.solutions} />}
        {on("apps") && <Apps data={c.apps} accent={accent} />}
        {on("steps") && <Steps data={c.steps} />}
        {on("radio") && <Story id="radio" eyebrow="Nodo Radio" data={c.radio} scene="radio" accent={accent} label="Animación: una emisora al aire con su visualizador, lo que suena y los oyentes" />}
        {on("features") && <Features data={c.features} />}
        {on("panel") && <Story id="panel" eyebrow="Panel" data={c.panel} scene="panel" accent={accent} flip label="Animación: el panel de Nodo con contadores, gráfico y actividad" />}
        {on("downloads") && site.downloads.length > 0 && (
          <Downloads
            data={c.downloads}
            items={site.downloads}
            onAsk={(d, product) => {
              setInterest(`${product}: ${d.name}`);
              document.getElementById("contacto")?.scrollIntoView({ behavior: "smooth" });
            }}
          />
        )}
        {on("pricing") && (
          <Pricing
            data={c.pricing}
            plans={site.plans}
            onBuy={(plan, yearly) => setCheckout({ kind: "buy", plan, yearly })}
            onQuote={(plan) => {
              setInterest(plan.category || "Otro");
              document.getElementById("contacto")?.scrollIntoView({ behavior: "smooth" });
            }}
          />
        )}
        {on("faq") && <Faq data={c.faq} />}
        {on("contact") && <Contact data={c.contact} interests={interests} interest={interest} onInterest={setInterest} />}
      </main>
      <Footer content={c} links={links} />
      {mine[0] && !checkout && (
        <div className="fade-in fixed bottom-4 left-4 right-4 z-30 flex justify-center sm:left-auto sm:justify-end">
          <div className="flex min-w-0 items-center gap-1 rounded-full border border-white/15 bg-[#0a0f1a]/90 py-1 pl-1 pr-1 shadow-xl backdrop-blur">
            {/* native: the landing is not the panel; plain Tailwind controls keep it light */}
            <button type="button" onClick={() => openOrder(mine[0]!)} className="flex min-w-0 items-center gap-2 rounded-full px-4 py-2 text-sm font-semibold text-white hover:bg-white/10">
              <ShoppingBag className="size-4 shrink-0 text-accent" aria-hidden />
              <span className="truncate">Tu pedido {mine[0].ref}</span>
            </button>
            {/* native: the landing is not the panel; plain Tailwind controls keep it light */}
            <button type="button" aria-label="Ocultar" onClick={() => { forgetOrder(mine[0]!.id); setMine(savedOrders()); }} className="inline-flex size-8 shrink-0 items-center justify-center rounded-full text-slate-400 hover:bg-white/10 hover:text-white">
              <X className="size-4" />
            </button>
          </div>
        </div>
      )}
      {checkout && <Checkout site={site} state={checkout} onClose={close} />}
    </>
  );
}

function Splash() {
  return (
    <div className="flex min-h-dvh items-center justify-center">
      <span className="size-10 animate-spin rounded-full border-2 border-white/10 border-t-accent" aria-label="Cargando" />
    </div>
  );
}
