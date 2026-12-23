import { useCallback, useEffect, useState } from "react";
import { AlertDialog, Button, Input, Label, TextField, toast, type useOverlayState } from "@heroui/react";
import { AgentError } from "../../core/agent/api";
import type { ServiceApi, ServiceEntry, ServiceLicense } from "../../core/agent/service";
import { copyText } from "../../core/clipboard";
import { t } from "../../i18n/es";

export const T = t.svc;

export const DAY = 86400;

export function errorText(e: unknown): string {
  if (e instanceof AgentError && e.detail) return e.detail;
  return T.failed;
}

export function day(unix: number | undefined): string {
  return unix ? new Date(unix * 1000).toLocaleDateString("es", { day: "numeric", month: "short", year: "numeric" }) : T.never;
}

export function when(unix: number): string {
  const s = Math.max(0, Date.now() / 1000 - unix);
  if (s < 3600) return `hace ${Math.max(1, Math.round(s / 60))} min`;
  if (s < DAY) return `hace ${Math.round(s / 3600)} h`;
  return `hace ${Math.round(s / DAY)} días`;
}

export function licenseState(l: ServiceLicense): "active" | "suspended" | "expired" {
  if (l.suspended) return "suspended";
  if (l.until && l.until * 1000 <= Date.now()) return "expired";
  return "active";
}
export const LICENSE_COLOR = { active: "success", suspended: "warning", expired: "danger" } as const;

/** Loads one list and keeps it, with a way to load it again after a change. */
export function useLoad<V>(load: (() => Promise<V>) | null): { data: V | null; error: unknown; reload: () => void } {
  const [data, setData] = useState<V | null>(null);
  const [error, setError] = useState<unknown>(null);
  const [n, setN] = useState(0);
  useEffect(() => {
    if (!load) return;
    let live = true;
    load().then((v) => { if (live) { setData(v); setError(null); } }, (e) => { if (live) setError(e); });
    return () => { live = false; };
  }, [load, n]);
  return { data, error, reload: useCallback(() => setN((x) => x + 1), []) };
}

export function copy(text: string, done: string) {
  void copyText(text).then((ok) => (ok ? toast.success(done) : toast.danger(T.failed)));
}

export function Confirm({ state, title, body, action, danger, onConfirm }: {
  state: ReturnType<typeof useOverlayState>; title: string; body: string; action: string; danger?: boolean; onConfirm: () => void;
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
              <Button variant={danger ? "danger" : "primary"} onPress={() => { state.close(); onConfirm(); }}>{action}</Button>
            </AlertDialog.Footer>
          </AlertDialog.Dialog>
        </AlertDialog.Container>
      </AlertDialog.Backdrop>
    </AlertDialog>
  );
}

export function Field({ label, value, onChange, help, type, placeholder, testId, autoFocus, mode }: {
  label: string; value: string; onChange: (v: string) => void; help?: string; type?: string; placeholder?: string; testId?: string;
  autoFocus?: boolean; mode?: "text" | "numeric" | "url";
}) {
  return (
    <TextField value={value} onChange={onChange} autoFocus={autoFocus}>
      <Label>{label}</Label>
      <Input fullWidth type={type} inputMode={mode} placeholder={placeholder} autoCapitalize="none" autoCorrect="off" spellCheck={false} data-testid={testId} />
      {help ? <p className="text-xs text-[var(--muted)]">{help}</p> : null}
    </TextField>
  );
}

/** The logo of a catalog server, or its initial when it has none. */
export function EntryLogo({ api, base, entry, bust, size = "size-9" }: { api: ServiceApi; base: string; entry?: Pick<ServiceEntry, "id" | "name" | "logo" | "blocked">; bust?: number; size?: string }) {
  if (entry?.logo && !entry.blocked) {
    return <img src={`${base}${api.logoPath(entry.id)}${bust ? `?v=${bust}` : ""}`} alt="" className={`${size} shrink-0 rounded-xl bg-white/10 object-contain`} />;
  }
  return <span aria-hidden className={`${size} grid shrink-0 place-items-center rounded-xl bg-[var(--surface-secondary)] text-sm font-bold`}>{(entry?.name ?? "?").slice(0, 1).toUpperCase()}</span>;
}
