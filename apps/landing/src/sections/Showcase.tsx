// What Nodo is: the solutions, the apps on every screen (with the TV motion graphic), the three steps and the
// feature grid.
import { Check } from "lucide-react";
import { lazy, Suspense } from "react";
import type { Card, LandingContent } from "../site";
import { GlowCard, Icon, IconBadge, Reveal, SectionHead } from "../ui";

const MotionPlayer = lazy(() => import("../motion/MotionPlayer"));

type Block = { title: string; subtitle: string; items: Card[] };

export function Solutions({ data }: { data: Block }) {
  return (
    <section id="soluciones" className="mx-auto max-w-7xl px-5 py-24 sm:px-8 lg:py-32">
      <SectionHead eyebrow="Soluciones" title={data.title} subtitle={data.subtitle} />
      <div className="grid gap-5 md:grid-cols-2">
        {data.items.map((c, i) => (
          <Reveal key={i} delay={i * 90}>
            <GlowCard className="flex flex-col gap-5">
              <div className="flex items-start justify-between gap-4">
                <IconBadge name={c.icon} />
                <span className="text-sm font-semibold tabular-nums text-slate-600">0{i + 1}</span>
              </div>
              <div>
                <h3 className="text-2xl font-bold text-white">{c.title}</h3>
                <p className="mt-2 text-pretty text-slate-400">{c.text}</p>
              </div>
              {c.points && c.points.length > 0 && (
                <ul className="mt-auto grid gap-2.5 border-t border-white/5 pt-5">
                  {c.points.map((p, k) => (
                    <li key={k} className="flex gap-3 text-slate-300">
                      <Check className="mt-0.5 size-5 shrink-0 text-accent" aria-hidden />
                      <span className="min-w-0">{p}</span>
                    </li>
                  ))}
                </ul>
              )}
            </GlowCard>
          </Reveal>
        ))}
      </div>
    </section>
  );
}

export function Apps({ data, accent }: { data: Block; accent: string }) {
  return (
    <section id="apps" className="relative overflow-hidden py-24 lg:py-32">
      <div className="pointer-events-none absolute inset-x-0 top-1/3 -z-10 h-[30rem] bg-gradient-to-b from-transparent via-accent/[0.06] to-transparent" aria-hidden />
      <div className="mx-auto max-w-7xl px-5 sm:px-8">
        <SectionHead eyebrow="Nodo Play" title={data.title} subtitle={data.subtitle} />
        <div className="grid items-center gap-10 lg:grid-cols-[1.25fr_1fr]">
          <Reveal>
            <div className="overflow-hidden rounded-[2rem] border border-white/10 bg-white/[0.02]">
              <Suspense fallback={<div className="aspect-[1280/760] animate-pulse bg-white/[0.03]" />}>
                <MotionPlayer scene="tv" accent={accent} label="Animación: Nodo Play en un televisor, cambiando de canal con la guía en pantalla" />
              </Suspense>
            </div>
          </Reveal>
          <ul className="grid gap-4 sm:grid-cols-2 lg:grid-cols-1">
            {data.items.map((c, i) => (
              <Reveal as="li" key={i} delay={i * 80}>
                <div className="group flex gap-4 rounded-2xl border border-white/5 bg-white/[0.02] p-5 transition hover:border-accent/30 hover:bg-white/[0.04]">
                  <span className="flex size-11 shrink-0 items-center justify-center rounded-xl bg-white/5 text-white transition group-hover:bg-accent group-hover:text-slate-950">
                    <Icon name={c.icon} className="size-5" />
                  </span>
                  <div className="min-w-0">
                    <h3 className="font-semibold text-white">{c.title}</h3>
                    <p className="mt-1 text-sm text-pretty text-slate-400">{c.text}</p>
                  </div>
                </div>
              </Reveal>
            ))}
          </ul>
        </div>
      </div>
    </section>
  );
}

export function Steps({ data }: { data: Block }) {
  return (
    <section id="como-funciona" className="mx-auto max-w-7xl px-5 py-24 sm:px-8 lg:py-32">
      <SectionHead eyebrow="Cómo funciona" title={data.title} subtitle={data.subtitle} />
      <ol className="relative grid gap-6 md:grid-cols-3">
        <div className="pointer-events-none absolute left-[16%] right-[16%] top-8 hidden h-px bg-gradient-to-r from-transparent via-accent/50 to-transparent md:block" aria-hidden />
        {data.items.map((c, i) => (
          <Reveal as="li" key={i} delay={i * 140} className="relative text-center">
            <div className="relative mx-auto flex size-16 items-center justify-center rounded-2xl border border-accent/30 bg-ink text-accent shadow-[0_0_40px_-10px_var(--accent)]">
              <Icon name={c.icon} className="size-7" />
              <span className="absolute -right-2 -top-2 flex size-7 items-center justify-center rounded-full bg-accent text-sm font-bold text-slate-950">{i + 1}</span>
            </div>
            <h3 className="mt-6 text-xl font-bold text-white">{c.title}</h3>
            <p className="mx-auto mt-2 max-w-xs text-pretty text-slate-400">{c.text}</p>
          </Reveal>
        ))}
      </ol>
    </section>
  );
}

export function Features({ data }: { data: Block }) {
  return (
    <section id="funciones" className="mx-auto max-w-7xl px-5 py-24 sm:px-8 lg:py-32">
      <SectionHead eyebrow="Funciones" title={data.title} subtitle={data.subtitle} />
      <div className="grid gap-4 sm:grid-cols-2 lg:grid-cols-4">
        {data.items.map((c, i) => (
          <Reveal key={i} delay={(i % 4) * 70}>
            <GlowCard className="!p-6">
              <span className="text-accent">
                <Icon name={c.icon} className="size-7" />
              </span>
              <h3 className="mt-4 font-semibold text-white">{c.title}</h3>
              <p className="mt-1.5 text-sm text-pretty text-slate-400">{c.text}</p>
            </GlowCard>
          </Reveal>
        ))}
      </div>
    </section>
  );
}

type Story = LandingContent["radio"];

/** A product told beside its motion graphic: Nodo Radio and the panel. */
export function Story({ id, eyebrow, data, scene, accent, flip, label }: { id: string; eyebrow: string; data: Story; scene: "radio" | "panel"; accent: string; flip?: boolean; label: string }) {
  return (
    <section id={id} className="mx-auto max-w-7xl px-5 py-24 sm:px-8 lg:py-32">
      <div className={`grid items-center gap-12 lg:grid-cols-[1fr_1.15fr] lg:gap-14 ${flip ? "lg:[&>*:first-child]:order-2" : ""}`}>
        <div>
          <SectionHead eyebrow={eyebrow} title={data.title} subtitle={data.subtitle} center={false} compact />
          <ul className="-mt-4 grid gap-3">
            {data.points.map((p, i) => (
              <Reveal as="li" key={i} delay={i * 70} className="flex gap-3 text-lg text-slate-300">
                <span className="mt-1 flex size-6 shrink-0 items-center justify-center rounded-full bg-accent/15 text-accent">
                  <Check className="size-4" aria-hidden />
                </span>
                <span className="min-w-0">{p}</span>
              </Reveal>
            ))}
          </ul>
        </div>
        <Reveal delay={120}>
          <div className="overflow-hidden rounded-[2rem] border border-white/10 bg-gradient-to-br from-white/[0.06] to-transparent">
            <Suspense fallback={<div className="aspect-[6/4] animate-pulse bg-white/[0.03]" />}>
              <MotionPlayer scene={scene} accent={accent} label={label} />
            </Suspense>
          </div>
        </Reveal>
      </div>
    </section>
  );
}
