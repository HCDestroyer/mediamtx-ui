import { useCallback, useEffect, useState, type ReactNode } from "react";
import { AlertDialog, Button, Disclosure, Input, Label, TextField, toast, useOverlayState } from "@heroui/react";
import { Copy } from "lucide-react";
import { AgentError } from "../../core/agent/api";
import { copyText } from "../../core/clipboard";
import { t } from "../../i18n/es";

export const R = t.radio;

export function errorText(e: unknown): string {
  if (e instanceof AgentError && e.detail) return e.detail;
  return R.failed;
}

/** Loads data and keeps it; every > 0 reloads it on that period (ms) while the page is open and visible. */
export function useLoad<V>(load: (() => Promise<V>) | null, every = 0): { data: V | null; error: unknown; reload: () => void } {
  const [data, setData] = useState<V | null>(null);
  const [error, setError] = useState<unknown>(null);
  const [n, setN] = useState(0);
  useEffect(() => {
    if (!load) return;
    let live = true;
    const run = () => {
      if (typeof document !== "undefined" && document.hidden && every) return;
      load().then((v) => { if (live) { setData(v); setError(null); } }, (e) => { if (live) setError(e); });
    };
    run();
    const timer = every ? setInterval(run, every) : undefined;
    return () => {
      live = false;
      if (timer) clearInterval(timer);
    };
  }, [load, n, every]);
  return { data, error, reload: useCallback(() => setN((x) => x + 1), []) };
}

/** A file's contents in base64, as the uploads take them. */
export function readBase64(file: File): Promise<string> {
  return new Promise((resolve, reject) => {
    const r = new FileReader();
    r.onload = () => resolve(String(r.result).replace(/^data:[^,]*,/, ""));
    r.onerror = () => reject(r.error);
    r.readAsDataURL(file);
  });
}

export function copy(text: string) {
  void copyText(text).then((ok) => (ok ? toast.success(R.copied) : toast.danger(R.failed)));
}

export function Field({ label, value, onChange, help, placeholder, testId, autoFocus, mode, isDisabled, type }: {
  label: string; value: string; onChange: (v: string) => void; help?: string; placeholder?: string; testId?: string;
  autoFocus?: boolean; mode?: "text" | "numeric" | "url"; isDisabled?: boolean; type?: string;
}) {
  return (
    <TextField value={value} onChange={onChange} autoFocus={autoFocus} isDisabled={isDisabled}>
      <Label>{label}</Label>
      <Input fullWidth type={type} inputMode={mode} placeholder={placeholder} autoCapitalize="none" autoCorrect="off" spellCheck={false} data-testid={testId} />
      {help ? <p className="text-xs text-[var(--muted)]">{help}</p> : null}
    </TextField>
  );
}

/** A value to copy into another program: its label, the value (wrapping, never scrolling) and a copy button. */
export function CopyRow({ label, value, mono = true, testId }: { label: string; value: string; mono?: boolean; testId?: string }) {
  return (
    <div className="flex flex-col gap-1">
      <span className="text-xs font-medium text-[var(--muted)]">{label}</span>
      <div className="flex items-center gap-2 rounded-xl border border-[var(--border)] bg-[var(--surface-secondary)] px-3 py-2">
        <span className={`min-w-0 flex-1 break-all text-sm ${mono ? "font-mono" : ""}`} data-testid={testId}>{value || "—"}</span>
        {value ? (
          <Button size="sm" variant="ghost" isIconOnly aria-label={`${R.copy} ${label}`} onPress={() => copy(value)}>
            <Copy size={14} aria-hidden />
          </Button>
        ) : null}
      </div>
    </div>
  );
}

/** What not everyone needs, folded under a title. */
export function More({ title, testId, children }: { title: string; testId: string; children: ReactNode }) {
  return (
    <Disclosure>
      <Disclosure.Heading>
        <Disclosure.Trigger className="flex items-center gap-2 text-left text-sm font-medium" data-testid={testId}>{title} <Disclosure.Indicator /></Disclosure.Trigger>
      </Disclosure.Heading>
      <Disclosure.Content><Disclosure.Body className="flex flex-col gap-3 pt-3">{children}</Disclosure.Body></Disclosure.Content>
    </Disclosure>
  );
}

export function Confirm({ state, title, body, action, onConfirm }: {
  state: ReturnType<typeof useOverlayState>; title: string; body: string; action: string; onConfirm: () => void;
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

/** A format as people read it: "MP3", "AAC", "Ogg". */
export function formatName(f: string | undefined): string {
  return f === "ogg" ? "Ogg" : (f ?? "").toUpperCase();
}
