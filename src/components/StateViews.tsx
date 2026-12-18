import { useEffect, useState, type ReactNode } from "react";
import { Button } from "@heroui/react";
import { CloudOff, Inbox, Lock, RefreshCw } from "lucide-react";
import type { LucideIcon } from "lucide-react";
import { AgentError } from "../core/agent/api";
import { fmt, t } from "../i18n/es";

const S = t.states;

/** How long a load may take before the page says it is slower than usual. */
export const SLOW_AFTER_MS = 8000;

/**
 * LoadingView stands in for content that is on its way: grey shapes in the layout the content will have (so the page
 * does not jump when it arrives), and a line that says so when it takes longer than usual.
 */
export function LoadingView({ label, rows = 3, variant = "list" }: { label?: string; rows?: number; variant?: "list" | "cards" | "page" }) {
  const [slow, setSlow] = useState(false);
  useEffect(() => {
    const timer = window.setTimeout(() => setSlow(true), SLOW_AFTER_MS);
    return () => window.clearTimeout(timer);
  }, []);
  const shapes = Array.from({ length: rows }, (_, i) => i);
  return (
    <div role="status" aria-busy="true" aria-label={label ?? S.loading} className="flex flex-col gap-3 py-2" data-testid="state-loading">
      {variant === "page" ? <div className="skeleton h-24 rounded-2xl" /> : null}
      <div className={variant === "cards" ? "grid gap-3 sm:grid-cols-2 lg:grid-cols-3" : "flex flex-col gap-2"}>
        {shapes.map((i) => (
          <div key={i} className={`flex items-center gap-3 rounded-2xl border border-[var(--border)] p-4 ${variant === "cards" ? "flex-col items-start" : ""}`}>
            <div className="skeleton size-9 shrink-0 rounded-xl" />
            <div className="flex w-full flex-col gap-2">
              <div className="skeleton h-3.5 rounded-full" style={{ width: `${55 - (i % 3) * 12}%` }} />
              <div className="skeleton h-3 rounded-full" style={{ width: `${80 - (i % 2) * 20}%` }} />
            </div>
          </div>
        ))}
      </div>
      <p className="text-center text-sm text-[var(--muted)]" aria-live="polite">{slow ? S.slow : label ?? S.loading}</p>
    </div>
  );
}

/** What went wrong, in the words a person at the front desk understands, from an error of the agent's API. */
export function problemOf(e: unknown): { kind: ProblemKind; detail?: string } {
  if (e instanceof AgentError) {
    if (e.status === 401) return { kind: "session" };
    if (e.status === 403) return { kind: "forbidden" };
    if (e.status === 0 || e.status === 502 || e.status === 503 || e.status === 504) return { kind: "offline", detail: e.detail ?? undefined };
    return { kind: "error", detail: e.detail ?? undefined };
  }
  if (e instanceof TypeError) return { kind: "offline" }; // fetch could not reach the agent
  return { kind: "error", detail: e instanceof Error ? e.message : undefined };
}

/** session: the saved sign-in stopped working; forbidden: this user's role may not see it. */
export type ProblemKind = "offline" | "forbidden" | "session" | "error";

const KIND_ICON: Record<ProblemKind, LucideIcon> = { offline: CloudOff, forbidden: Lock, session: Lock, error: CloudOff };

/**
 * ErrorView says what could not be shown, why in plain words, and what to do: a retry button, and, when autoRetry is
 * set, a countdown that tries again alone (the agent may just be restarting). The technical reason stays small, for
 * whoever calls support.
 */
export function ErrorView({ title, problem, kind = "error", detail, onRetry, autoRetry, action }: {
  title: string;
  /** From problemOf; takes the place of kind and detail. */
  problem?: ReturnType<typeof problemOf>;
  kind?: ProblemKind;
  detail?: string;
  onRetry?: () => void | Promise<unknown>;
  /** Seconds before trying again alone. */
  autoRetry?: number;
  action?: ReactNode;
}) {
  const k = problem?.kind ?? kind;
  const locked = k === "forbidden" || k === "session"; // retrying alone cannot fix these
  const why = problem?.detail ?? detail;
  const [busy, setBusy] = useState(false);
  const [left, setLeft] = useState(autoRetry ?? 0);
  const retry = async () => {
    if (!onRetry || busy) return;
    setBusy(true);
    try {
      await onRetry();
    } finally {
      setBusy(false);
      setLeft(autoRetry ?? 0);
    }
  };
  useEffect(() => {
    if (!autoRetry || !onRetry || locked) return;
    const timer = window.setInterval(() => setLeft((n) => n - 1), 1000);
    return () => window.clearInterval(timer);
  }, [autoRetry, onRetry, k]);
  useEffect(() => {
    if (autoRetry && left <= 0 && !locked) void retry();
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [left]);
  const Icon = KIND_ICON[k];
  return (
    <div role="alert" className="flex flex-col items-center gap-3 rounded-2xl border border-[var(--border)] px-6 py-10 text-center" data-testid="state-error">
      <span className={`grid size-14 place-items-center rounded-full ${locked ? "bg-[var(--warning-soft,rgba(245,165,36,0.14))] text-[var(--warning)]" : "bg-[var(--danger-soft,rgba(255,90,90,0.12))] text-[var(--danger)]"}`}>
        <Icon size={26} aria-hidden />
      </span>
      <div className="flex max-w-md flex-col gap-1">
        <h2 className="text-base font-semibold">{title}</h2>
        <p className="text-sm text-[var(--muted)]">{S.why[k]}</p>
        {why && !locked ? <p className="font-mono text-xs text-[var(--muted)]">{why}</p> : null}
      </div>
      {onRetry && !locked ? (
        <div className="flex flex-wrap items-center justify-center gap-2">
          <Button variant="primary" isPending={busy} onPress={() => void retry()} data-testid="state-retry">
            <RefreshCw size={14} aria-hidden /> {S.retry}
          </Button>
          {action}
        </div>
      ) : action}
      {autoRetry && onRetry && !locked && !busy ? <p className="text-xs text-[var(--muted)]" aria-live="polite">{fmt(S.auto, { n: Math.max(left, 0) })}</p> : null}
    </div>
  );
}

/** EmptyView: nothing to show yet, said kindly, with the next step when there is one. */
export function EmptyView({ icon: Icon = Inbox, title, text, action }: { icon?: LucideIcon; title: string; text?: string; action?: ReactNode }) {
  return (
    <div className="flex flex-col items-center gap-3 rounded-2xl border border-dashed border-[var(--border)] bg-[var(--surface)] px-6 py-10 text-center" data-testid="state-empty">
      <span className="grid size-12 place-items-center rounded-full bg-[var(--surface-secondary)] text-[var(--muted)]"><Icon size={22} aria-hidden /></span>
      <div className="flex max-w-md flex-col gap-1">
        <h2 className="text-base font-semibold">{title}</h2>
        {text ? <p className="text-sm text-[var(--muted)]">{text}</p> : null}
      </div>
      {action}
    </div>
  );
}
