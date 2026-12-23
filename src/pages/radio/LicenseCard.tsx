import { useCallback, useState } from "react";
import { Button, Card, Chip, Input, Label, TextField, toast, useOverlayState } from "@heroui/react";
import { KeyRound, RefreshCw, Trash2, TriangleAlert } from "lucide-react";
import type { RadioApi, RadioLicense, RadioPlan } from "../../core/agent/radio";
import { fmt } from "../../i18n/es";
import { hrefFor } from "../../router";
import { Confirm, R, errorText, useLoad } from "./common";

const L = R.license;

function day(unix: number | undefined): string {
  return unix ? new Date(unix * 1000).toLocaleDateString("es", { day: "numeric", month: "long", year: "numeric" }) : "—";
}

function ago(unix: number): string {
  const s = Math.max(0, Date.now() / 1000 - unix);
  if (s < 60) return "hace un momento";
  if (s < 3600) return `hace ${Math.round(s / 60)} min`;
  if (s < 86400) return `hace ${Math.round(s / 3600)} h`;
  return `hace ${Math.round(s / 86400)} días`;
}

/** "1 emisora, 10 oyentes a la vez y 1 calidad", as the demo's text says it. */
export function planWords(p: RadioPlan): { stations: string; listeners: string; outputs: string } {
  return {
    stations: p.stations === 1 ? L.oneStation : fmt(L.nStations, { n: p.stations }),
    listeners: fmt(L.nListeners, { n: p.listeners }),
    outputs: p.outputs === 1 ? L.oneOutput : fmt(L.nOutputs, { n: p.outputs }),
  };
}

type State = { label: string; color: "default" | "success" | "warning" };

function stateOf(l: RadioLicense): State {
  if (l.mode === "demo") return { label: L.demo, color: "default" };
  if (l.mode === "active") return { label: L.active, color: "success" };
  return { label: l.plan ? L.lapsed : L.unconfirmed, color: "warning" };
}

/** The radio license: its state, what it allows against what is used, and the key. */
export function LicenseCard({ api }: { api: RadioApi }) {
  const { data, error, reload } = useLoad(useCallback(() => api.license(), [api]), 15000);
  const [key, setKey] = useState("");
  const [busy, setBusy] = useState(false);
  const del = useOverlayState();
  const run = async (f: () => Promise<RadioLicense>, ok?: string) => {
    setBusy(true);
    try {
      await f();
      if (ok) toast.success(ok);
      setKey("");
      reload();
    } catch (e) {
      toast.danger(R.failed, { description: errorText(e) });
    } finally {
      setBusy(false);
    }
  };
  if (!data) return error ? null : <Card><Card.Content className="text-sm text-[var(--muted)]">{R.loading}</Card.Content></Card>;
  const st = stateOf(data);
  const text = data.mode === "demo" ? fmt(L.demoText, planWords(data.demo))
    : data.mode === "active" ? fmt(L.activeText, { date: day(data.until) })
    : data.plan ? L.lapsedText : L.unconfirmedText;
  return (
    <Card data-testid="radio-license">
      <Card.Header className="flex flex-row flex-wrap items-center gap-3">
        <KeyRound size={18} aria-hidden className="shrink-0 text-[var(--muted)]" />
        <Card.Title className="min-w-0 flex-1">{L.title}</Card.Title>
        <Chip size="sm" variant="soft" color={st.color} data-testid="radio-license-mode">{st.label}</Chip>
      </Card.Header>
      <Card.Content className="flex flex-col gap-4">
        <p className="text-sm">{text}</p>
        {!data.canCheck ? <Notice>{L.noService}</Notice> : null}
        {data.code && data.message ? <Notice>{fmt(L.refused, { message: data.message })}</Notice> : null}
        {data.error ? <Notice>{fmt(L.noAnswer, { error: data.error })}</Notice> : null}
        <div className="grid gap-3 sm:grid-cols-3">
          <Use label={L.stations} n={data.used.stations} max={data.limits.stations} />
          <Use label={L.listeners} n={data.used.listeners} max={data.limits.listeners} />
          <Use label={L.outputs} n={data.used.outputs} max={data.limits.outputs} />
        </div>
        {data.hint ? (
          <p className="text-sm text-[var(--muted)]">
            {fmt(L.keyHint, { hint: data.hint })}{data.checked ? ` · ${fmt(L.checked, { t: ago(data.checked) })}` : ""}
          </p>
        ) : null}
        {data.canCheck ? (
          <div className="flex flex-wrap items-end gap-2">
            <TextField value={key} onChange={(v) => setKey(v.replace(/\s/g, ""))} className="min-w-0 flex-1 basis-60">
              <Label>{data.hint ? L.replace : L.key}</Label>
              <Input fullWidth type="password" placeholder={L.keyPlaceholder} autoCapitalize="none" autoCorrect="off" spellCheck={false}
                className="font-mono" data-testid="radio-license-key" />
            </TextField>
            <Button variant="primary" isPending={busy} isDisabled={key.length < 8} onPress={() => void run(() => api.setLicense(key), L.saved)}
              data-testid="radio-license-save">{L.save}</Button>
          </div>
        ) : null}
        {data.hint ? (
          <div className="flex flex-wrap gap-2">
            <Button variant="secondary" isPending={busy} onPress={() => void run(() => api.checkLicense())}>
              <RefreshCw size={16} aria-hidden /> {L.check}
            </Button>
            <Button variant="ghost" onPress={del.open}><Trash2 size={16} aria-hidden /> {L.remove}</Button>
          </div>
        ) : null}
      </Card.Content>
      <Confirm state={del} title={L.removeTitle} body={L.removeText} action={L.remove} onConfirm={() => void run(() => api.removeLicense(), L.removed)} />
    </Card>
  );
}

function Notice({ children }: { children: string }) {
  return (
    <p className="flex items-start gap-2 text-sm text-[var(--warning)]">
      <TriangleAlert size={16} aria-hidden className="mt-0.5 shrink-0" /> <span className="min-w-0 break-words">{children}</span>
    </p>
  );
}

function Use({ label, n, max }: { label: string; n: number; max: number }) {
  const full = max > 0 && n >= max;
  return (
    <div className="flex flex-col gap-1 rounded-xl border border-[var(--border)] px-3 py-2">
      <span className="text-xs font-medium text-[var(--muted)]">{label}</span>
      <span className={`text-lg font-semibold ${full ? "text-[var(--warning)]" : ""}`}>{max > 0 ? fmt(L.of, { n, max }) : fmt(L.noLimit, { n })}</span>
      {max > 0 ? (
        <span aria-hidden className="h-1.5 overflow-hidden rounded-full bg-[var(--surface-secondary)]">
          <span className={`block h-full rounded-full ${full ? "bg-[var(--warning)]" : "bg-[var(--accent)]"}`} style={{ width: `${Math.min(100, (n / max) * 100)}%` }} />
        </span>
      ) : null}
    </div>
  );
}

/** The line over the stations when the radio runs as a demo or its license lapsed. */
export function LicenseBanner({ license }: { license: RadioLicense | null }) {
  if (!license || license.mode === "active") return null;
  const text = license.mode === "demo" ? fmt(L.demoBanner, planWords(license.demo)) : L.lapsedBanner;
  return (
    <a href={hrefFor({ name: "radio", tab: "settings" })} data-testid="radio-license-banner"
      className={`flex flex-wrap items-center gap-x-3 gap-y-1 rounded-2xl border px-3 py-2 text-sm ${license.mode === "demo"
        ? "border-[var(--border)] bg-[var(--surface-secondary)]" : "border-[var(--warning)] text-[var(--warning)]"}`}>
      <KeyRound size={16} aria-hidden className="shrink-0" />
      <span className="min-w-0 flex-1 basis-60 break-words">{text}</span>
      <span className="font-semibold underline">{L.goSettings}</span>
    </a>
  );
}
