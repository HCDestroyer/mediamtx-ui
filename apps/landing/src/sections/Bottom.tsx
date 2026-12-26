// The end of the page: questions, the contact form and the footer.
import { ChevronDown, CircleCheck, Clock, Loader, Mail, MapPin, MessageCircle, Phone } from "lucide-react";
import { useState, type FormEvent } from "react";
import { sendLead, waDigits, type LandingContent, type LeadForm } from "../site";
import { btnPrimary, field, Reveal, SectionHead } from "../ui";
import { Logo, type NavLink } from "./Top";

export function Faq({ data }: { data: LandingContent["faq"] }) {
  const [open, setOpen] = useState<number | null>(0);
  if (data.items.length === 0) return null;
  return (
    <section id="preguntas" className="mx-auto max-w-3xl px-5 py-24 sm:px-8 lg:py-32">
      <SectionHead eyebrow="Preguntas" title={data.title} />
      <div className="divide-y divide-white/10 rounded-3xl border border-white/10 bg-white/[0.02]">
        {data.items.map((f, i) => {
          const on = open === i;
          return (
            <Reveal key={i} delay={i * 50}>
              <h3>
                {/* native: the landing is not the panel; plain Tailwind controls keep it light */}
                <button type="button" aria-expanded={on} aria-controls={`faq-${i}`} onClick={() => setOpen(on ? null : i)} className="flex w-full items-center justify-between gap-4 px-6 py-5 text-left text-lg font-semibold text-white transition hover:text-accent">
                  <span className="min-w-0">{f.q}</span>
                  <ChevronDown className={`size-5 shrink-0 text-slate-400 transition-transform duration-300 ${on ? "rotate-180 text-accent" : ""}`} aria-hidden />
                </button>
              </h3>
              <div id={`faq-${i}`} className={`grid transition-[grid-template-rows] duration-300 ${on ? "grid-rows-[1fr]" : "grid-rows-[0fr]"}`}>
                <div className="overflow-hidden">
                  <p className="px-6 pb-6 text-pretty text-slate-400">{f.a}</p>
                </div>
              </div>
            </Reveal>
          );
        })}
      </div>
    </section>
  );
}

const EMPTY: LeadForm = { name: "", company: "", email: "", phone: "", interest: "", message: "", website: "" };

export function Contact({ data, interests, interest, onInterest }: { data: LandingContent["contact"]; interests: string[]; interest: string; onInterest: (v: string) => void }) {
  const [form, setForm] = useState<LeadForm>(EMPTY);
  const [busy, setBusy] = useState(false);
  const [done, setDone] = useState(false);
  const [error, setError] = useState("");
  const set = (k: keyof LeadForm) => (v: string) => setForm((f) => ({ ...f, [k]: v }));
  const submit = async (e: FormEvent) => {
    e.preventDefault();
    if (!form.email.trim() && !form.phone.trim()) return setError("Déjanos un correo o un teléfono para responderte.");
    setBusy(true);
    setError("");
    try {
      await sendLead({ ...form, interest });
      setDone(true);
      setForm(EMPTY);
    } catch (err) {
      setError((err as Error).message);
    } finally {
      setBusy(false);
    }
  };
  const wa = waDigits(data.whatsapp);
  const info = [
    data.whatsapp && { icon: MessageCircle, label: "WhatsApp", value: data.whatsapp, href: `https://wa.me/${wa}` },
    data.phone && { icon: Phone, label: "Teléfono", value: data.phone, href: `tel:${data.phone.replace(/\s/g, "")}` },
    data.email && { icon: Mail, label: "Correo", value: data.email, href: `mailto:${data.email}` },
    data.address && { icon: MapPin, label: "Dónde", value: data.address },
    data.hours && { icon: Clock, label: "Horario", value: data.hours },
  ].filter(Boolean) as { icon: typeof Mail; label: string; value: string; href?: string }[];

  return (
    <section id="contacto" className="relative overflow-hidden py-24 lg:py-32">
      <div className="pointer-events-none absolute -left-40 top-20 -z-10 size-[36rem] rounded-full bg-accent/10 blur-[120px]" aria-hidden />
      <div className="mx-auto grid max-w-7xl gap-12 px-5 sm:px-8 lg:grid-cols-[0.9fr_1.1fr]">
        <div>
          <SectionHead eyebrow="Contacto" title={data.title} subtitle={data.subtitle} center={false} compact />
          <ul className="-mt-4 grid gap-3">
            {info.map((it, i) => (
              <Reveal as="li" key={it.label} delay={i * 60}>
                {(() => {
                  const body = (
                    <>
                      <span className="flex size-11 shrink-0 items-center justify-center rounded-xl bg-white/5 text-accent">
                        <it.icon className="size-5" aria-hidden />
                      </span>
                      <span className="min-w-0">
                        <span className="block text-sm text-slate-500">{it.label}</span>
                        <span className="block break-words font-medium text-white">{it.value}</span>
                      </span>
                    </>
                  );
                  const cls = "flex items-center gap-4 rounded-2xl border border-white/5 bg-white/[0.02] p-4 transition";
                  return it.href ? (
                    <a href={it.href} target={it.href.startsWith("http") ? "_blank" : undefined} rel="noreferrer" className={`${cls} hover:border-accent/40 hover:bg-white/[0.04]`}>
                      {body}
                    </a>
                  ) : (
                    <div className={cls}>{body}</div>
                  );
                })()}
              </Reveal>
            ))}
          </ul>
        </div>
        <Reveal delay={100}>
          {done ? (
            <div className="flex h-full flex-col items-center justify-center rounded-3xl border border-accent/30 bg-accent/[0.06] p-10 text-center">
              <CircleCheck className="size-16 text-accent" aria-hidden />
              <h3 className="mt-5 text-2xl font-bold text-white">¡Gracias! Recibimos tu mensaje</h3>
              <p className="mt-2 max-w-sm text-slate-400">Te respondemos pronto con una propuesta.</p>
              {/* native: the landing is not the panel; plain Tailwind controls keep it light */}
              <button type="button" onClick={() => setDone(false)} className="mt-6 text-sm font-semibold text-accent hover:underline">
                Enviar otro mensaje
              </button>
            </div>
          ) : (
            <form onSubmit={submit} className="relative grid gap-4 rounded-3xl border border-white/10 bg-white/[0.03] p-6 sm:grid-cols-2 sm:p-8">
              <Field label="Nombre" required value={form.name} onChange={set("name")} autoComplete="name" />
              <Field label="Empresa" value={form.company} onChange={set("company")} autoComplete="organization" />
              <Field label="Correo" type="email" value={form.email} onChange={set("email")} autoComplete="email" />
              <Field label="Teléfono o WhatsApp" type="tel" value={form.phone} onChange={set("phone")} autoComplete="tel" />
              <label className="grid gap-1.5 sm:col-span-2">
                <span className="text-sm font-medium text-slate-300">Me interesa</span>
                {/* native: the landing is not the panel; plain Tailwind controls keep it light */}
                <select value={interest} onChange={(e) => onInterest(e.target.value)} className={`${field} appearance-none`}>
                  <option value="">Elige una opción</option>
                  {interests.map((i) => (
                    <option key={i} value={i}>
                      {i}
                    </option>
                  ))}
                </select>
              </label>
              <label className="grid gap-1.5 sm:col-span-2">
                <span className="text-sm font-medium text-slate-300">Cuéntanos de tu proyecto</span>
                {/* native: the landing is not the panel; plain Tailwind controls keep it light */}
                <textarea rows={4} maxLength={2000} value={form.message} onChange={(e) => set("message")(e.target.value)} className={`${field} resize-y`} placeholder="Cuántas pantallas o habitaciones, en qué ciudad, para cuándo…" />
              </label>
              {/* the honeypot: hidden from people, filled by bots */}
              <div aria-hidden className="absolute -left-[9999px] h-0 overflow-hidden">
                {/* native: the landing is not the panel; plain Tailwind controls keep it light */}
                <input tabIndex={-1} autoComplete="off" value={form.website} onChange={(e) => set("website")(e.target.value)} name="website" />
              </div>
              {error && <p className="text-sm text-rose-400 sm:col-span-2" role="alert">{error}</p>}
              {/* native: the landing is not the panel; plain Tailwind controls keep it light */}
              <button type="submit" disabled={busy} className={`${btnPrimary} sm:col-span-2`}>
                {busy && <Loader className="size-5 animate-spin" aria-hidden />} Enviar mensaje
              </button>
            </form>
          )}
        </Reveal>
      </div>
    </section>
  );
}

export function Field({ label, value, onChange, type = "text", required, autoComplete }: { label: string; value: string; onChange: (v: string) => void; type?: string; required?: boolean; autoComplete?: string }) {
  return (
    <label className="grid min-w-0 gap-1.5">
      <span className="text-sm font-medium text-slate-300">
        {label}
        {required && <span className="text-accent"> *</span>}
      </span>
      {/* native: the landing is not the panel; plain Tailwind controls keep it light */}
      <input type={type} required={required} value={value} maxLength={160} autoComplete={autoComplete} onChange={(e) => onChange(e.target.value)} className={field} />
    </label>
  );
}

/** Pages of the server, not of this application. */
const LEGAL = [["/privacidad", "Privacidad"], ["/terminos", "Términos"], ["/eliminar-datos", "Eliminar mis datos"]] as const;

export function Footer({ content, links }: { content: LandingContent; links: NavLink[] }) {
  return (
    <footer className="border-t border-white/10 bg-black/30">
      <div className="mx-auto grid max-w-7xl gap-10 px-5 py-14 sm:px-8 md:grid-cols-[1.4fr_1fr_1fr]">
        <div>
          <Logo brand={content.brand} />
          <p className="mt-4 max-w-sm text-slate-400">{content.footer.text}</p>
        </div>
        <nav aria-label="Secciones">
          <p className="mb-3 text-sm font-semibold text-white">Secciones</p>
          <ul className="grid gap-2">
            {links.map((l) => (
              <li key={l.id}>
                <a href={`#${l.id}`} className="text-slate-400 transition hover:text-white">
                  {l.label}
                </a>
              </li>
            ))}
          </ul>
        </nav>
        <div>
          <p className="mb-3 text-sm font-semibold text-white">Más</p>
          <ul className="grid gap-2">
            {content.footer.links.map((l, i) => (
              <li key={i}>
                <a href={l.url} className="break-words text-slate-400 transition hover:text-white">
                  {l.label}
                </a>
              </li>
            ))}
            {LEGAL.map(([href, label]) => (
              <li key={href}>
                <a href={href} className="text-slate-400 transition hover:text-white">
                  {label}
                </a>
              </li>
            ))}
            <li>
              <a href="/panel" className="text-slate-400 transition hover:text-white">
                Entrar al panel
              </a>
            </li>
          </ul>
        </div>
      </div>
      <div className="border-t border-white/5 py-6 text-center text-sm text-slate-600">
        © {new Date().getFullYear()} {content.brand.name}
      </div>
    </footer>
  );
}
