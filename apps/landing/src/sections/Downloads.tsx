// The apps to download: Nodo Play, Nodo Radio, Nodo Enlace and Nodo Estudio, one card per kind of device, with how to install them and the
// versions published in the panel («Descargas»).
import { Check, ChevronDown, Copy, Download as DownloadIcon, MessageSquare } from "lucide-react";
import { useState, type ReactNode } from "react";
import playMark from "../../../../src/assets/brand/nodo-mark.svg";
import radioMark from "../../../../src/assets/brand/nodo-radio-mark.svg";
import enlaceMark from "../../../../brand/nodo-enlace/nodo-enlace.svg";
import estudioMark from "../../../../brand/nodo-estudio/nodo-estudio.svg";
import { guessDevice, type Download, type LandingContent } from "../site";
import { btnGhost, btnPrimary, GlowCard, IconBadge, Reveal, SectionHead } from "../ui";

const PRODUCTS = [
  { key: "play", name: "Nodo Play", text: "Para ver la televisión", mark: playMark },
  { key: "radio", name: "Nodo Radio", text: "Para salir al aire", mark: radioMark },
  { key: "enlace", name: "Nodo Enlace", text: "Para transmitir por varias conexiones a la vez", mark: enlaceMark },
  { key: "estudio", name: "Nodo Estudio", text: "Para producir en vivo con cámaras, gráficos y repeticiones", mark: estudioMark },
] as const;

const size = (n: number) => `${(n / 1_000_000).toLocaleString("es-GT", { minimumFractionDigits: 1, maximumFractionDigits: 1 })} MB`;
const day = (unix: number) => new Date(unix * 1000).toLocaleDateString("es-GT", { day: "numeric", month: "short", year: "numeric" });
const href = (name: string) => `/sitio/descargas/${encodeURIComponent(name)}`;

export function Downloads({ data, items, onAsk }: { data: LandingContent["downloads"]; items: Download[]; onAsk: (d: Download, product: string) => void }) {
  const device = guessDevice(navigator.userAgent);
  return (
    <section id="descargas" className="mx-auto max-w-7xl px-5 py-24 sm:px-8 lg:py-32">
      <SectionHead eyebrow="Descargas" title={data?.title || "Descarga las apps"} subtitle={data?.subtitle} />
      <div className="grid gap-14">
        {PRODUCTS.map((p) => {
          const list = items.filter((d) => d.product === p.key);
          if (!list.length) return null;
          return (
            <div key={p.key}>
              <Reveal className="mb-6 flex items-center gap-4">
                <img src={p.mark} alt="" width={52} height={52} className="size-13 shrink-0" />
                <div className="min-w-0">
                  <h3 className="text-2xl font-bold text-white">{p.name}</h3>
                  <p className="text-slate-400">{p.text}</p>
                </div>
              </Reveal>
              <ul className="grid gap-4 sm:grid-cols-2">
                {list.map((d, i) => (
                  <Reveal as="li" key={d.id} delay={(i % 2) * 80} className="min-w-0">
                    <DownloadCard item={d} mine={Boolean(device) && d.id.endsWith(`-${device}`)} onAsk={() => onAsk(d, p.name)} />
                  </Reveal>
                ))}
              </ul>
            </div>
          );
        })}
      </div>
    </section>
  );
}

function DownloadCard({ item, mine, onAsk }: { item: Download; mine: boolean; onAsk: () => void }) {
  const [last, ...older] = item.releases;
  return (
    <GlowCard className="flex flex-col">
      <div className="flex min-w-0 items-start gap-4">
        <IconBadge name={item.icon} />
        <div className="min-w-0 flex-1">
          <div className="flex flex-wrap items-center gap-2">
            <h4 className="text-xl font-bold text-white">{item.name}</h4>
            {mine && last && <span className="rounded-full bg-accent/15 px-2.5 py-0.5 text-xs font-semibold text-accent">Tu equipo</span>}
          </div>
          {item.text && <p className="mt-1 text-pretty text-slate-400">{item.text}</p>}
        </div>
      </div>
      {last ? (
        <>
          <div className="mt-6 flex flex-wrap items-center gap-3">
            <a href={href(last.file)} download className={`${mine ? btnPrimary : btnGhost} !px-5 !py-2.5`} aria-label={`Descargar ${item.name}, versión ${last.version}`}>
              <DownloadIcon className="size-5" aria-hidden />
              Descargar
            </a>
            <span className="text-sm text-slate-400">
              Versión {last.version} · {size(last.size)}
            </span>
          </div>
          {item.note && <p className="mt-4 text-sm text-pretty text-slate-400">{item.note}</p>}
          <div className="mt-5 grid gap-1 border-t border-white/10 pt-3">
            {item.steps.length > 0 && (
              <More title="Cómo se instala">
                <ol className="grid gap-2.5">
                  {item.steps.map((s, i) => (
                    <li key={i} className="flex gap-3">
                      <span className="flex size-6 shrink-0 items-center justify-center rounded-full bg-white/8 text-xs font-bold text-white">{i + 1}</span>
                      <span className="min-w-0 pt-0.5">{s}</span>
                    </li>
                  ))}
                </ol>
              </More>
            )}
            <More title="Detalles y enlace directo">
              <p>Publicada el {day(last.at)}.</p>
              <p className="mt-3">Este enlace siempre baja la última versión. Sirve para escribirlo en una TV o compartirlo:</p>
              <CopyLine text={`${location.host}${href(item.id)}`} copy={`${location.origin}${href(item.id)}`} />
              <p className="mt-3">Huella SHA-256 del archivo:</p>
              <p className="mt-1 break-all font-mono text-xs text-slate-300">{last.sha256}</p>
            </More>
            {older.length > 0 && (
              <More title={`Versiones anteriores (${older.length})`}>
                <ul className="grid gap-2">
                  {older.map((r) => (
                    <li key={r.version} className="flex flex-wrap items-center justify-between gap-x-4 gap-y-1">
                      <span>
                        {r.version} · {day(r.at)} · {size(r.size)}
                      </span>
                      <a href={href(r.file)} download className="font-semibold text-accent hover:underline" aria-label={`Descargar ${item.name}, versión ${r.version}`}>
                        Descargar
                      </a>
                    </li>
                  ))}
                </ul>
              </More>
            )}
          </div>
        </>
      ) : (
        <>
          <p className="mt-4 text-pretty text-slate-400">{item.note || "Escríbenos y te ayudamos a instalarla."}</p>
          <div className="mt-6">
            {/* native: the landing is not the panel; plain Tailwind controls keep it light */}
            <button type="button" onClick={onAsk} className={`${btnGhost} !px-5 !py-2.5`}>
              <MessageSquare className="size-5" aria-hidden />
              Pedir la instalación
            </button>
          </div>
        </>
      )}
    </GlowCard>
  );
}

function More({ title, children }: { title: string; children: ReactNode }) {
  return (
    <details className="group/more min-w-0">
      <summary className="flex cursor-pointer list-none items-center justify-between gap-3 rounded-lg py-2 text-sm font-semibold text-slate-200 hover:text-white focus-visible:outline-2 focus-visible:outline-accent [&::-webkit-details-marker]:hidden">
        {title}
        <ChevronDown className="size-4 shrink-0 text-slate-500 transition group-open/more:rotate-180" aria-hidden />
      </summary>
      <div className="pb-3 pt-1 text-sm text-pretty text-slate-400">{children}</div>
    </details>
  );
}

function CopyLine({ text, copy }: { text: string; copy: string }) {
  const [done, setDone] = useState(false);
  const run = async () => {
    try {
      await navigator.clipboard.writeText(copy);
      setDone(true);
      setTimeout(() => setDone(false), 2000);
    } catch {
      /* no clipboard here: the address is in sight to copy by hand */
    }
  };
  return (
    <div className="mt-2 flex min-w-0 items-center gap-2 rounded-xl border border-white/10 bg-white/[0.04] py-1.5 pl-3 pr-1.5">
      <span className="min-w-0 flex-1 break-all font-mono text-xs text-white">{text}</span>
      {/* native: the landing is not the panel; plain Tailwind controls keep it light */}
      <button type="button" onClick={() => void run()} aria-label={done ? "Enlace copiado" : "Copiar el enlace"} className="inline-flex size-9 shrink-0 items-center justify-center rounded-lg text-slate-300 hover:bg-white/10 hover:text-white">
        {done ? <Check className="size-4 text-accent" /> : <Copy className="size-4" />}
      </button>
    </div>
  );
}
