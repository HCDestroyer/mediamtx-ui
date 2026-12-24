import { useCallback, useState } from "react";
import { Button, Card, ToggleButton, toast } from "@heroui/react";
import { Send, Trash2 } from "lucide-react";
import type { RadioAlerts, RadioAlertsView, RadioApi } from "../../core/agent/radio";
import { Choice } from "../../components/Choice";
import { SwitchField } from "../../components/SwitchField";
import { fmt } from "../../i18n/es";
import { Field, R, errorText, useLoad } from "./common";

const A = R.alerts;
const AFTER = ["60", "120", "300", "600"] as const;

function when(unix: number): string {
  return new Date(unix * 1000).toLocaleString("es", { dateStyle: "short", timeStyle: "short" });
}

/** Alerts outside the panel. Only administrators may read them: for the rest the card is not there. */
export function RadioAlertsCard({ api }: { api: RadioApi }) {
  const { data, reload } = useLoad(useCallback(() => api.alerts(), [api]));
  if (!data) return null;
  const { lastSent: _lastSent, lastError: _lastError, errorAt: _errorAt, ...saved } = data;
  return <AlertsForm key={JSON.stringify(saved)} api={api} data={data} saved={saved} onSaved={reload} />;
}

function AlertsForm({ api, data, saved, onSaved }: { api: RadioApi; data: RadioAlertsView; saved: RadioAlerts; onSaved: () => void }) {
  const [a, setA] = useState<RadioAlerts>(saved);
  const [busy, setBusy] = useState("");
  const set = (patch: Partial<RadioAlerts>) => setA((x) => ({ ...x, ...patch }));
  const unsaved = JSON.stringify(a) !== JSON.stringify(saved);
  const somewhere = Boolean((saved.telegramToken && saved.telegramChat) || saved.webhook);
  const hasToken = a.telegramToken === "set";
  const run = async (what: string, work: () => Promise<unknown>, done: string) => {
    setBusy(what);
    try {
      await work();
      toast.success(done);
    } catch (e) {
      toast.danger(R.failed, { description: errorText(e) });
    } finally {
      setBusy("");
      if (what === "test") onSaved();
    }
  };
  return (
    <Card className="max-w-2xl" data-testid="radio-alerts">
      <Card.Header>
        <Card.Title>{A.title}</Card.Title>
        <Card.Description>{A.help}</Card.Description>
      </Card.Header>
      <Card.Content className="flex flex-col gap-5">
        <div className="grid gap-4 sm:grid-cols-2">
          <div className="flex flex-col gap-1">
            <Field label={A.token} type="password" value={hasToken ? "" : a.telegramToken ?? ""} onChange={(v) => set({ telegramToken: v.trim() })}
              placeholder={hasToken ? A.tokenSaved : "123456:ABC…"} testId="radio-alerts-token" />
            {hasToken ? <Button size="sm" variant="ghost" className="self-start" onPress={() => set({ telegramToken: "" })}><Trash2 size={14} aria-hidden /> {A.tokenRemove}</Button> : null}
          </div>
          <Field label={A.chat} value={a.telegramChat ?? ""} onChange={(v) => set({ telegramChat: v.trim() })} placeholder="-1001234567890" testId="radio-alerts-chat" />
          <p className="text-xs text-[var(--muted)] sm:col-span-2">{A.tokenHelp}</p>
          <div className="sm:col-span-2">
            <Field label={A.webhook} help={A.webhookHelp} value={a.webhook ?? ""} onChange={(v) => set({ webhook: v.trim() })} mode="url" placeholder="https://" testId="radio-alerts-webhook" />
          </div>
        </div>
        <div className="flex flex-col gap-3">
          <SwitchField label={A.down} help={A.downHelp} isSelected={a.down} onChange={(down) => set({ down })} />
          <SwitchField label={A.silence} help={A.silenceHelp} isSelected={a.silence} onChange={(silence) => set({ silence })} />
        </div>
        <div className="flex flex-col gap-2">
          <span className="text-sm font-medium">{A.after}</span>
          <p className="text-xs text-[var(--muted)]">{A.afterHelp}</p>
          <Choice value={String(a.afterSec)} onChange={(v) => set({ afterSec: Number(v) })} aria-label={A.after} className="flex flex-wrap gap-2">
            {[
              ...AFTER.map((n) => <ToggleButton key={n} id={n} data-testid={`radio-alerts-after-${n}`}>{fmt(A.minutes, { n: Number(n) / 60 })}</ToggleButton>),
              ...((AFTER as readonly string[]).includes(String(a.afterSec)) ? [] : [<ToggleButton key="other" id={String(a.afterSec)}>{a.afterSec} s</ToggleButton>]),
            ]}
          </Choice>
        </div>
        {data.lastError ? <p role="alert" className="break-words text-xs text-[var(--danger)]">{fmt(A.failed, { error: data.lastError, when: when(data.errorAt ?? 0) })}</p>
          : data.lastSent ? <p className="text-xs text-[var(--muted)]">{fmt(A.lastSent, { when: when(data.lastSent) })}</p> : null}
        <div className="flex flex-wrap items-center justify-end gap-2">
          {unsaved && somewhere ? <span className="text-xs text-[var(--muted)]">{A.saveFirst}</span> : null}
          <Button variant="secondary" isPending={busy === "test"} isDisabled={unsaved || !somewhere} data-testid="radio-alerts-test"
            onPress={() => void run("test", () => api.testAlerts(), A.testSent)}><Send size={16} aria-hidden /> {A.test}</Button>
          <Button variant="primary" isPending={busy === "save"} isDisabled={!unsaved} data-testid="radio-alerts-save"
            onPress={() => void run("save", async () => { await api.saveAlerts(a); onSaved(); }, R.saved)}>{R.settings.save}</Button>
        </div>
      </Card.Content>
    </Card>
  );
}
