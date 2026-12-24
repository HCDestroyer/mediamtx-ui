// The top of the page: the navigation bar, the hero with its motion graphic, and the sectors marquee.
import { ArrowRight, Menu, X } from "lucide-react";
import { lazy, Suspense, useEffect, useState, type CSSProperties } from "react";
import type { LandingContent } from "../site";
import { btnGhost, btnPrimary } from "../ui";

const MotionPlayer = lazy(() => import("../motion/MotionPlayer"));

export interface NavLink {
  id: string;
  label: string;
}

export function Logo({ brand }: { brand: LandingContent["brand"] }) {
  if (brand.logo) return <img src={`/sitio/media/${encodeURIComponent(brand.logo)}`} alt={brand.name} className="h-8 w-auto max-w-40 object-contain" />;
  return (
    <span className="flex items-center gap-2.5">
      <span className="relative flex size-9 items-center justify-center rounded-xl bg-accent text-lg font-black text-slate-950">
        N<span className="absolute -right-0.5 -top-0.5 size-2.5 rounded-full border-2 border-ink bg-white" />
      </span>
      <span className="text-xl font-extrabold tracking-tight text-white">{brand.name}</span>
    </span>
  );
}

export function Nav({ brand, links, cta }: { brand: LandingContent["brand"]; links: NavLink[]; cta: string }) {
  const [scrolled, setScrolled] = useState(false);
  const [open, setOpen] = useState(false);
  useEffect(() => {
    const on = () => setScrolled(window.scrollY > 12);
    on();
    window.addEventListener("scroll", on, { passive: true });
    return () => window.removeEventListener("scroll", on);
  }, []);
  useEffect(() => {
    document.body.style.overflow = open ? "hidden" : "";
  }, [open]);
  return (
    <header className={`fixed inset-x-0 top-0 z-40 transition-all duration-300 ${scrolled || open ? "border-b border-white/10 bg-ink/75 backdrop-blur-xl" : "border-b border-transparent"}`}>
      <nav className="mx-auto flex h-16 max-w-7xl items-center justify-between gap-4 px-5 sm:px-8" aria-label="Principal">
        <a href="#inicio" className="shrink-0" aria-label={`${brand.name}, inicio`} onClick={() => setOpen(false)}>
          <Logo brand={brand} />
        </a>
        <ul className="hidden items-center gap-1 lg:flex">
          {links.map((l) => (
            <li key={l.id}>
              <a href={`#${l.id}`} className="rounded-full px-3.5 py-2 text-sm font-medium text-slate-300 transition hover:bg-white/5 hover:text-white">
                {l.label}
              </a>
            </li>
          ))}
        </ul>
        <div className="flex items-center gap-2">
          <a href="/panel" className="hidden rounded-full px-4 py-2 text-sm font-medium text-slate-300 transition hover:text-white sm:inline-flex">
            Entrar
          </a>
          <a href="#contacto" className={`${btnPrimary} hidden !px-5 !py-2.5 !text-sm sm:inline-flex`}>
            {cta}
          </a>
          {/* native: the landing is not the panel; plain Tailwind controls keep it light */}
          <button type="button" className="inline-flex size-10 items-center justify-center rounded-full text-white hover:bg-white/10 lg:hidden" aria-label={open ? "Cerrar menú" : "Abrir menú"} aria-expanded={open} onClick={() => setOpen(!open)}>
            {open ? <X className="size-6" /> : <Menu className="size-6" />}
          </button>
        </div>
      </nav>
      {open && (
        <div className="fade-in h-[calc(100dvh-4rem)] overflow-y-auto border-t border-white/10 px-5 pb-10 pt-4 lg:hidden">
          <ul className="flex flex-col">
            {links.map((l, i) => (
              <li key={l.id} className="rise" style={{ "--d": `${i * 40}ms` } as CSSProperties}>
                <a href={`#${l.id}`} onClick={() => setOpen(false)} className="block border-b border-white/5 py-4 text-2xl font-semibold text-white">
                  {l.label}
                </a>
              </li>
            ))}
          </ul>
          <div className="mt-8 flex flex-col gap-3">
            <a href="#contacto" onClick={() => setOpen(false)} className={btnPrimary}>
              {cta}
            </a>
            <a href="/panel" className={btnGhost}>
              Entrar al panel
            </a>
          </div>
        </div>
      )}
    </header>
  );
}

export function Hero({ hero, accent }: { hero: LandingContent["hero"]; accent: string }) {
  return (
    <section id="inicio" className="relative isolate overflow-hidden pb-16 pt-28 sm:pt-32 lg:pb-24 lg:pt-36">
      <div className="pointer-events-none absolute inset-0 -z-10" aria-hidden>
        <div className="grid-bg absolute inset-0" />
        <div className="aurora left-[-10%] top-[-10%] size-[38rem] bg-accent/40" />
        <div className="aurora right-[-15%] top-[10%] size-[34rem] bg-cyan-500/30" style={{ animationDelay: "-6s" }} />
        <div className="aurora bottom-[-20%] left-[30%] size-[30rem] bg-violet-600/25" style={{ animationDelay: "-12s" }} />
      </div>
      <div className="mx-auto grid max-w-7xl items-center gap-12 px-5 sm:px-8 lg:grid-cols-[1.02fr_1fr] lg:gap-8">
        <div className="text-center lg:text-left">
          <p className="rise mb-6 inline-flex items-center gap-2 rounded-full border border-white/10 bg-white/5 py-1.5 pl-2 pr-4 text-sm font-medium text-slate-300 backdrop-blur">
            <span className="relative flex size-2.5">
              <span className="ping-soft absolute inline-flex size-full rounded-full bg-accent" />
              <span className="relative inline-flex size-2.5 rounded-full bg-accent" />
            </span>
            {hero.eyebrow}
          </p>
          <h1 className="rise text-balance text-4xl font-extrabold leading-[1.05] tracking-tight text-white sm:text-6xl xl:text-7xl" style={{ "--d": "80ms" } as CSSProperties}>
            {hero.title} <span className="text-shine">{hero.highlight}</span>
          </h1>
          <p className="rise mx-auto mt-6 max-w-xl text-pretty text-lg leading-relaxed text-slate-400 sm:text-xl lg:mx-0" style={{ "--d": "160ms" } as CSSProperties}>
            {hero.subtitle}
          </p>
          <div className="rise mt-9 flex flex-col justify-center gap-3 sm:flex-row lg:justify-start" style={{ "--d": "240ms" } as CSSProperties}>
            <a href="#precios" className={btnPrimary}>
              {hero.primaryCta} <ArrowRight className="size-5" />
            </a>
            <a href="#contacto" className={btnGhost}>
              {hero.secondaryCta}
            </a>
          </div>
        </div>
        <div className="rise relative" style={{ "--d": "200ms" } as CSSProperties}>
          <div className="absolute -inset-6 -z-10 rounded-[2.5rem] bg-accent/10 blur-3xl" aria-hidden />
          <div className="overflow-hidden rounded-[2rem] border border-white/10 bg-gradient-to-b from-white/[0.07] to-white/[0.02] shadow-2xl shadow-black/50 backdrop-blur">
            <Suspense fallback={<div className="aspect-[1200/760] animate-pulse bg-white/[0.03]" />}>
              <MotionPlayer scene="hero" accent={accent} label="Animación: las señales llegan a Nodo y salen hacia televisores, teléfonos, computadoras y radios" />
            </Suspense>
          </div>
        </div>
      </div>
    </section>
  );
}

export function Sectors({ items }: { items: string[] }) {
  if (items.length === 0) return null;
  const row = [...items, ...items];
  return (
    <section aria-label="Para quién es" className="border-y border-white/5 bg-white/[0.015] py-6">
      <div className="marquee overflow-hidden">
        <ul className="marquee-track gap-3 pr-3">
          {row.map((s, i) => (
            <li key={i} aria-hidden={i >= items.length} className="flex shrink-0 items-center gap-3 whitespace-nowrap rounded-full border border-white/10 bg-white/[0.03] px-5 py-2.5 text-base font-medium text-slate-300">
              <span className="size-1.5 rounded-full bg-accent" />
              {s}
            </li>
          ))}
        </ul>
      </div>
    </section>
  );
}
