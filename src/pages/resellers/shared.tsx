import { useEffect, useState, type ReactNode } from "react";
import { AlertDialog, Button, Input, Label, TextField, toast, type useOverlayState } from "@heroui/react";
import { Copy, MessageCircle, MessageSquareText } from "lucide-react";
import { AgentError } from "../../core/agent/api";
import { moveLine, type ResellerMove } from "../../core/agent/resellers";
import { LoadingView } from "../../components/StateViews";
import { ResponsiveOverlay } from "../../components/ResponsiveOverlay";
import { fmt, t } from "../../i18n/es";
import { copyText } from "../../core/clipboard";

export const R = t.resellers;

export type OverlayState = ReturnType<typeof useOverlayState>;

/** The agent's reason in the reseller's words when there is one, else the generic failure. */
export function errorText(e: unknown): string {
  if (e instanceof AgentError && e.detail) {
    const known = Object.entries(R.errors).find(([k]) => e.detail?.includes(k));
    return known ? known[1] : e.detail;
  }
  return R.failed;
}

export function day(unix?: number): string {
  return unix ? new Date(unix * 1000).toLocaleDateString("es", { day: "numeric", month: "short", year: "numeric" }) : "";
}

/** "1 crédito", "5 créditos". */
export function credits(n: number): string {
  return n === 1 ? R.creditOne : fmt(R.creditMany, { n });
}

/** When a line ends, in the words a reseller uses: hours for a trial, today or tomorrow, else the date. */
export function expiryText(expiresAt: number | undefined, now: number): string {
  if (!expiresAt) return R.never;
  if (expiresAt < now) return fmt(R.expired, { date: day(expiresAt) });
  const left = expiresAt - now;
  if (left < 12 * 3600) return fmt(R.expiresHours, { n: Math.max(1, Math.round(left / 3600)) });
  const end = new Date(expiresAt * 1000);
  const today = new Date(now * 1000);
  const tomorrow = new Date(today.getFullYear(), today.getMonth(), today.getDate() + 1);
  if (end.toDateString() === today.toDateString()) return R.expiresToday;
  if (end.toDateString() === tomorrow.toDateString()) return R.expiresTomorrow;
  return fmt(R.expires, { date: day(expiresAt) });
}

export function Field({ label, value, onChange, help, type, mode, autoFocus, testId, end }: {
  label: string; value: string; onChange: (v: string) => void; help?: string; type?: string; mode?: "text" | "numeric"; autoFocus?: boolean; testId?: string;
  /** Next to the input, e.g. a Generate button. */
  end?: ReactNode;
}) {
  const input = <Input fullWidth type={type} inputMode={mode} autoCapitalize="none" autoCorrect="off" spellCheck={false} data-testid={testId} />;
  return (
    <TextField value={value} onChange={onChange} autoFocus={autoFocus}>
      <Label>{label}</Label>
      {end ? <div className="flex items-center gap-2"><div className="min-w-0 flex-1">{input}</div>{end}</div> : input}
      {help ? <p className="text-xs text-[var(--muted)]">{help}</p> : null}
    </TextField>
  );
}

export function Confirm({ state, title, body, action, onConfirm }: {
  state: OverlayState; title: string; body: string; action: string; onConfirm: () => void;
}) {
  return (
    <AlertDialog isOpen={state.isOpen} onOpenChange={state.setOpen}>
      <AlertDialog.Backdrop>
        <AlertDialog.Container>
          <AlertDialog.Dialog>
            <AlertDialog.Header><AlertDialog.Heading>{title}</AlertDialog.Heading></AlertDialog.Header>
            <AlertDialog.Body><p>{body}</p></AlertDialog.Body>
            <AlertDialog.Footer>
              <Button variant="tertiary" onPress={state.close}>{t.edit.cancel}</Button>
              <Button variant="danger" onPress={() => { state.close(); onConfirm(); }}>{action}</Button>
            </AlertDialog.Footer>
          </AlertDialog.Dialog>
        </AlertDialog.Container>
      </AlertDialog.Backdrop>
    </AlertDialog>
  );
}

/** Who made a movement: the operator's own name, "Operador" for the API token, "Nodo" for its own clean-up. The
 * reseller's own movements (self) need no name. */
function actorText(actor: string | undefined, self?: string): string {
  if (!actor || actor === self) return "";
  if (actor === "nodo") return R.actorNodo;
  if (self !== undefined || actor === "api-token") return R.actorOperator;
  return actor;
}

const when = (at: number) => new Date(at * 1000).toLocaleString("es", { day: "numeric", month: "short", year: "numeric", hour: "2-digit", minute: "2-digit" });

function Moves({ moves, self }: { moves: ResellerMove[] | null; self?: string }) {
  if (!moves) return <LoadingView rows={3} />;
  if (moves.length === 0) return <p className="text-sm text-[var(--muted)]">{R.noMoves}</p>;
  return (
    <ul className="flex flex-col divide-y divide-[var(--border)]" data-testid="reseller-moves">
      {moves.map((m) => {
        const who = actorText(m.actor, self);
        return (
          <li key={m.id} className="flex flex-wrap items-baseline justify-between gap-x-4 gap-y-1 py-2 text-sm">
            <span className="min-w-0 break-words">
              <span className="font-medium">{R.reasons[m.reason] ?? m.reason}</span>
              {m.line ? <span className="text-[var(--muted)]"> · {moveLine(m.line)}</span> : null}
              <span className="block text-xs text-[var(--muted)]">{when(m.at)}{who ? ` · ${who}` : ""}</span>
            </span>
            {m.delta === 0 ? (
              // A hand-over, a trial or its removal moves no credits: no amount to show.
              <span className="shrink-0 text-xs text-[var(--muted)]">{R.noCredits}</span>
            ) : (
              <span className="shrink-0 tabular-nums">
                <span className={m.delta < 0 ? "text-[var(--danger)]" : "text-[var(--success)]"}>{m.delta > 0 ? `+${m.delta}` : m.delta}</span>
                <span className="text-[var(--muted)]"> → {m.balance}</span>
              </span>
            )}
          </li>
        );
      })}
    </ul>
  );
}

/** A reseller's credit history. self is the reseller's user when it looks at its own. */
export function MovesOverlay({ load, state, title, self }: { load: () => Promise<ResellerMove[]>; state: OverlayState; title: string; self?: string }) {
  const [moves, setMoves] = useState<ResellerMove[] | null>(null);
  useEffect(() => { load().then(setMoves, () => setMoves([])); }, [load]);
  return (
    <ResponsiveOverlay state={state} title={title} footer={null} cancel={R.close}>
      <Moves moves={moves} self={self} />
    </ResponsiveOverlay>
  );
}

/** Copies with the fallback the panel needs over plain http in a LAN, and says whether it worked. */
export async function copy(text: string, done: string) {
  if (await copyText(text)) toast.success(done);
  else toast.danger(R.failed);
}

/** The message for the client, with Copy and WhatsApp (which opens with the message written, to pick the contact). */
export function ClientMessage({ text, help }: { text: string; help?: string }) {
  return (
    <div className="flex flex-col gap-2" data-testid="client-message">
      <span className="flex items-center gap-1 text-xs text-[var(--muted)]"><MessageSquareText size={14} aria-hidden /> {R.messageLabel}</span>
      <pre className="whitespace-pre-wrap break-words rounded-lg bg-[var(--surface-secondary)] p-3 font-sans text-sm">{text}</pre>
      {help ? <p className="text-xs text-[var(--muted)]">{help}</p> : null}
      <div className="flex flex-wrap gap-2">
        <Button size="sm" variant="primary" data-testid="client-message-copy" onPress={() => void copy(text, R.messageCopied)}>
          <Copy size={14} aria-hidden /> {R.messageCopy}
        </Button>
        <Button size="sm" variant="secondary" data-testid="client-message-whatsapp"
          onPress={() => { window.open(`https://wa.me/?text=${encodeURIComponent(text)}`, "_blank", "noopener"); }}>
          <MessageCircle size={14} aria-hidden /> {R.messageWhatsApp}
        </Button>
      </div>
    </div>
  );
}

export function CopyRow({ label, value }: { label: string; value: string }) {
  return (
    <div className="flex flex-col gap-1">
      <span className="text-xs text-[var(--muted)]">{label}</span>
      <div className="flex items-start gap-2">
        <code className="min-w-0 flex-1 break-all rounded-lg bg-[var(--surface-secondary)] px-2 py-1 text-xs">{value}</code>
        <Button size="sm" variant="tertiary" isIconOnly aria-label={`${R.copy} ${label}`}
          onPress={() => void copy(value, R.copied)}><Copy size={14} aria-hidden /></Button>
      </div>
    </div>
  );
}
