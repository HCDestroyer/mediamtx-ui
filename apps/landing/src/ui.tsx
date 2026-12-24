// Small pieces shared by the landing's sections: icons, the reveal-on-scroll wrapper, section headings and cards.
import {
  AudioLines, Baby, Cable, CalendarClock, ChartColumn, Globe, Heart, Hotel, LayoutDashboard, MessageSquare, Monitor,
  MonitorSmartphone, Plug, Radio, Server, ShieldCheck, Smartphone, Star, Tv, Users, Wifi, Zap, type LucideIcon,
} from "lucide-react";
import { useEffect, useRef, useState, type CSSProperties, type MouseEvent, type ReactNode } from "react";

const ICONS: Record<string, LucideIcon> = {
  tv: Tv, phone: Smartphone, monitor: Monitor, smart: MonitorSmartphone, radio: Radio, hotel: Hotel, fiber: Cable,
  wifi: Wifi, server: Server, plug: Plug, panel: LayoutDashboard, guide: CalendarClock, kids: Baby,
  message: MessageSquare, users: Users, shield: ShieldCheck, chart: ChartColumn, bolt: Zap, audio: AudioLines,
  globe: Globe, star: Star, heart: Heart,
};

export function Icon({ name, className }: { name: string; className?: string }) {
  const C = ICONS[name] ?? Star;
  return <C className={className} aria-hidden strokeWidth={1.8} />;
}

/** True once the element has been on screen (it stays true: things reveal once). */
export function useSeen<T extends Element>(margin = "0px 0px -12% 0px") {
  const ref = useRef<T>(null);
  const [seen, setSeen] = useState(false);
  useEffect(() => {
    const el = ref.current;
    if (!el || seen) return;
    if (typeof IntersectionObserver === "undefined") return setSeen(true);
    const io = new IntersectionObserver(([e]) => e?.isIntersecting && setSeen(true), { rootMargin: margin });
    io.observe(el);
    return () => io.disconnect();
  }, [seen, margin]);
  return [ref, seen] as const;
}

/** Fades and lifts its content in when it scrolls into view; delay staggers siblings (ms). */
export function Reveal({ children, delay = 0, className = "", as: As = "div" }: { children: ReactNode; delay?: number; className?: string; as?: "div" | "li" | "article" }) {
  const [ref, seen] = useSeen<HTMLDivElement>();
  return (
    <As ref={ref as never} className={`reveal ${seen ? "is-seen" : ""} ${className}`} style={{ "--d": `${delay}ms` } as CSSProperties}>
      {children}
    </As>
  );
}

export function SectionHead({ eyebrow, title, subtitle, center = true, compact = false }: { eyebrow?: string; title: string; subtitle?: string; center?: boolean; compact?: boolean }) {
  return (
    <Reveal className={`mx-auto mb-12 max-w-3xl ${center ? "text-center" : ""}`}>
      {eyebrow && <p className="mb-3 text-sm font-semibold uppercase tracking-[0.2em] text-accent">{eyebrow}</p>}
      <h2 className={`text-balance text-3xl font-bold tracking-tight text-white sm:text-4xl ${compact ? "xl:text-[2.75rem] xl:leading-tight" : "lg:text-5xl"}`}>{title}</h2>
      {subtitle && <p className="mt-4 text-pretty text-lg text-slate-400">{subtitle}</p>}
    </Reveal>
  );
}

/** A card whose border and glow follow the pointer. */
export function GlowCard({ children, className = "" }: { children: ReactNode; className?: string }) {
  const onMove = (e: MouseEvent<HTMLDivElement>) => {
    const r = e.currentTarget.getBoundingClientRect();
    e.currentTarget.style.setProperty("--mx", `${e.clientX - r.left}px`);
    e.currentTarget.style.setProperty("--my", `${e.clientY - r.top}px`);
  };
  return (
    <div onMouseMove={onMove} className={`glow-card group relative h-full rounded-3xl border border-white/10 bg-white/[0.03] p-6 transition-colors duration-300 hover:border-white/20 sm:p-7 ${className}`}>
      {children}
    </div>
  );
}

export function IconBadge({ name }: { name: string }) {
  return (
    <span className="inline-flex size-12 items-center justify-center rounded-2xl bg-accent/12 text-accent ring-1 ring-accent/25 transition-transform duration-300 group-hover:-rotate-6 group-hover:scale-110">
      <Icon name={name} className="size-6" />
    </span>
  );
}

/** Counts up to n the first time it is seen. */
export function CountUp({ n, suffix = "" }: { n: number; suffix?: string }) {
  const [ref, seen] = useSeen<HTMLSpanElement>();
  const [v, setV] = useState(0);
  useEffect(() => {
    if (!seen) return;
    if (matchMedia("(prefers-reduced-motion: reduce)").matches) return setV(n);
    let raf = 0;
    const t0 = performance.now();
    const step = (t: number) => {
      const k = Math.min(1, (t - t0) / 1400);
      setV(Math.round(n * (1 - Math.pow(1 - k, 3))));
      if (k < 1) raf = requestAnimationFrame(step);
    };
    raf = requestAnimationFrame(step);
    return () => cancelAnimationFrame(raf);
  }, [seen, n]);
  return (
    <span ref={ref} className="tabular-nums">
      {v.toLocaleString("es-GT")}
      {suffix}
    </span>
  );
}

export const btnPrimary =
  "inline-flex items-center justify-center gap-2 rounded-full bg-accent px-6 py-3 text-base font-semibold text-slate-950 shadow-[0_0_40px_-8px_var(--accent)] transition hover:brightness-110 hover:shadow-[0_0_60px_-6px_var(--accent)] active:scale-[0.98] focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-accent disabled:opacity-60";
export const btnGhost =
  "inline-flex items-center justify-center gap-2 rounded-full border border-white/15 bg-white/5 px-6 py-3 text-base font-semibold text-white backdrop-blur transition hover:border-white/30 hover:bg-white/10 active:scale-[0.98] focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-accent";
export const field =
  "w-full min-w-0 rounded-xl border border-white/12 bg-white/[0.04] px-4 py-3 text-base text-white placeholder:text-slate-500 outline-none transition focus:border-accent/70 focus:bg-white/[0.06] focus:ring-4 focus:ring-accent/15";
