// An order after it was made: its reference, its state and the next step (transfer with receipt, payment link,
// or wait for the call).
import { CircleCheck, Copy, ExternalLink, Loader, RefreshCw, Upload } from "lucide-react";
import { useRef, useState } from "react";
import { getOrder, money, RECEIPT_TYPES, sendReceipt, type OrderView } from "../site";
import { btnGhost, btnPrimary } from "../ui";

const STATUS: Record<OrderView["status"], { label: string; cls: string; text: string }> = {
  pending: { label: "Pendiente de pago", cls: "bg-amber-400/15 text-amber-300", text: "Recibimos tu pedido." },
  review: { label: "Revisando el pago", cls: "bg-sky-400/15 text-sky-300", text: "Recibimos tu comprobante y lo estamos revisando." },
  paid: { label: "Pagado", cls: "bg-accent/15 text-accent", text: "¡Pago confirmado! Te contactamos para activar tu servicio." },
  rejected: { label: "Pago no confirmado", cls: "bg-rose-400/15 text-rose-300", text: "No pudimos confirmar el pago. Escríbenos y lo resolvemos." },
  cancelled: { label: "Cancelado", cls: "bg-white/10 text-slate-300", text: "Este pedido fue cancelado." },
};

export function OrderStatus({ order: o, token, onChange }: { order: OrderView; token: string; onChange: (o: OrderView) => void }) {
  const file = useRef<HTMLInputElement>(null);
  const [busy, setBusy] = useState<"" | "upload" | "refresh">("");
  const [error, setError] = useState("");
  const [copied, setCopied] = useState(false);
  const st = STATUS[o.status];
  const open = o.status === "pending" || o.status === "review";

  const upload = async (f: File | undefined) => {
    if (!f) return;
    setBusy("upload");
    setError("");
    try {
      onChange(await sendReceipt(o.id, token, f));
    } catch (err) {
      setError((err as Error).message);
    } finally {
      setBusy("");
      if (file.current) file.current.value = "";
    }
  };
  const refresh = async () => {
    setBusy("refresh");
    setError("");
    try {
      onChange(await getOrder(o.id, token));
    } catch (err) {
      setError((err as Error).message);
    } finally {
      setBusy("");
    }
  };
  const copy = async () => {
    try {
      await navigator.clipboard.writeText(o.ref);
      setCopied(true);
      setTimeout(() => setCopied(false), 1600);
    } catch {
      /* no clipboard */
    }
  };

  return (
    <div className="grid gap-6">
      <div className="pr-10 text-center sm:text-left">
        <CircleCheck className="mx-auto size-12 text-accent sm:mx-0" aria-hidden />
        <h2 id="checkout-title" className="mt-3 text-2xl font-bold text-white">
          Pedido {o.planName}
        </h2>
        <p className="mt-1 text-slate-400">{st.text}</p>
      </div>
      <div className="grid gap-3 rounded-2xl border border-white/10 bg-white/[0.03] p-5 sm:grid-cols-2">
        <div>
          <p className="text-sm text-slate-500">Referencia</p>
          <div className="mt-1 flex items-center gap-2">
            <span className="font-mono text-2xl font-bold tracking-wider text-white">{o.ref}</span>
            {/* native: the landing is not the panel; plain Tailwind controls keep it light */}
            <button type="button" onClick={copy} className="inline-flex size-9 items-center justify-center rounded-full text-slate-400 hover:bg-white/10 hover:text-white" aria-label="Copiar referencia">
              {copied ? <CircleCheck className="size-4 text-accent" /> : <Copy className="size-4" />}
            </button>
          </div>
        </div>
        <div className="sm:text-right">
          <p className="text-sm text-slate-500">Total</p>
          <p className="mt-1 text-2xl font-bold text-white tabular-nums">{money(o.currency, o.total)}</p>
        </div>
        <div className="flex items-center gap-2 sm:col-span-2">
          <span className={`rounded-full px-3 py-1 text-sm font-semibold ${st.cls}`}>{st.label}</span>
          {/* native: the landing is not the panel; plain Tailwind controls keep it light */}
          <button type="button" onClick={refresh} disabled={busy !== ""} className="ml-auto inline-flex items-center gap-1.5 rounded-full px-3 py-1.5 text-sm text-slate-400 hover:bg-white/10 hover:text-white" aria-label="Actualizar el estado">
            <RefreshCw className={`size-4 ${busy === "refresh" ? "animate-spin" : ""}`} /> Actualizar
          </button>
        </div>
      </div>

      {open && o.method === "transfer" && (
        <div className="grid gap-4">
          <div className="rounded-2xl border border-accent/25 bg-accent/[0.05] p-5">
            <p className="font-semibold text-white">Datos para transferir o depositar</p>
            <p className="mt-2 whitespace-pre-wrap break-words text-slate-300">{o.transferDetails || "Te enviamos los datos de la cuenta por correo."}</p>
            <p className="mt-3 text-sm text-slate-400">
              Escribe la referencia <b className="text-white">{o.ref}</b> en la descripción del pago.
            </p>
          </div>
          {/* native: the receipt picker, opened from the button below */}
          <input ref={file} type="file" accept={RECEIPT_TYPES.join(",")} hidden onChange={(e) => upload(e.target.files?.[0])} />
          {/* native: the landing is not the panel; plain Tailwind controls keep it light */}
          <button type="button" disabled={busy !== ""} onClick={() => file.current?.click()} className={o.receipt ? btnGhost : btnPrimary}>
            {busy === "upload" ? <Loader className="size-5 animate-spin" /> : <Upload className="size-5" />}
            {o.receipt ? "Cambiar el comprobante" : "Subir comprobante"}
          </button>
          {o.receipt && <p className="text-center text-sm text-accent">Comprobante recibido.</p>}
        </div>
      )}

      {open && o.method === "link" && o.payLink && (
        <div className="grid gap-3">
          <a href={o.payLink} target="_blank" rel="noreferrer" className={btnPrimary}>
            Pagar ahora <ExternalLink className="size-5" />
          </a>
          <p className="text-center text-sm text-slate-400">Al confirmar el pago te avisamos por correo o WhatsApp.</p>
        </div>
      )}

      {open && o.method === "contact" && <p className="rounded-2xl border border-white/10 bg-white/[0.03] p-5 text-slate-300">Te contactamos pronto para acordar el pago.</p>}

      {error && <p className="text-sm text-rose-400" role="alert">{error}</p>}
      <p className="text-center text-xs text-slate-500">Guardamos este pedido en este navegador para que puedas volver a verlo.</p>
    </div>
  );
}
