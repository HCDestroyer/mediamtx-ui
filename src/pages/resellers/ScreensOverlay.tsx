import { useCallback, useEffect, useState } from "react";
import { Button, toast, useOverlayState } from "@heroui/react";
import { MonitorPlay, Trash2 } from "lucide-react";
import type { ResellerLine, ResellerScreens } from "../../core/agent/resellers";
import { LoadingView } from "../../components/StateViews";
import { ResponsiveOverlay } from "../../components/ResponsiveOverlay";
import { fmt, t } from "../../i18n/es";
import { Confirm, errorText, Field, R, type OverlayState } from "./shared";
import type { MyApi } from "./lineForms";

const KINDS = t.iptv.dev.kinds;

/** "hace 5 min", "hace 3 h", "hace 2 días": when the screen was last on. */
function seen(unix: number, now: number): string {
  const s = Math.max(0, now - unix);
  if (s < 3600) return `hace ${Math.max(1, Math.round(s / 60))} min`;
  if (s < 86400) return `hace ${Math.round(s / 3600)} h`;
  const d = Math.round(s / 86400);
  return d === 1 ? "hace 1 día" : `hace ${d} días`;
}

/**
 * The screens of a line: the reseller types the code a waiting TV shows and the TV starts with the line, without the
 * client typing a user or a password; a screen the client no longer uses is removed to free its place.
 */
export function ScreensOverlay({ api, line, state }: { api: MyApi; line: ResellerLine; state: OverlayState }) {
  const [data, setData] = useState<ResellerScreens | null>(null);
  const [code, setCode] = useState("");
  const [label, setLabel] = useState("");
  const [busy, setBusy] = useState(false);
  const [target, setTarget] = useState<ResellerScreens["screens"][number] | null>(null);
  const remove = useOverlayState();
  const load = useCallback(() => { api.screens(line.id).then(setData, (e) => toast.danger(R.failed, { description: errorText(e) })); }, [api, line.id]);
  useEffect(load, [load]);
  const full = Boolean(data && data.max > 0 && data.screens.filter((s) => s.state !== "pendiente").length >= data.max);
  const activate = async () => {
    setBusy(true);
    try {
      await api.activateScreen(line.id, code.trim(), label.trim());
      toast.success(R.screenActivated);
      setCode("");
      setLabel("");
      load();
    } catch (e) {
      toast.danger(R.failed, { description: errorText(e) });
    } finally {
      setBusy(false);
    }
  };
  const now = Date.now() / 1000;
  const name = (s: ResellerScreens["screens"][number]) => s.label || KINDS[s.kind] || s.kind;
  return (
    <ResponsiveOverlay state={state} title={`${R.screensTitle} · ${line.username}`} footer={null} cancel={R.close}>
      <div className="flex flex-col gap-4" data-testid="reseller-screens">
        <p className="text-sm text-[var(--muted)]">{R.screensHelp}</p>
        {!data ? <LoadingView rows={2} /> : (
          <>
            <p className="text-sm font-semibold" data-testid="reseller-screens-count">
              {data.max ? fmt(R.screensOf, { n: data.screens.length, max: data.max }) : null}
            </p>
            {data.screens.length === 0 ? <p className="text-sm text-[var(--muted)]">{R.screensNone}</p> : (
              <ul className="flex flex-col divide-y divide-[var(--border)] rounded-xl border border-[var(--border)]">
                {data.screens.map((s) => (
                  <li key={s.id} className="flex flex-wrap items-center gap-x-3 gap-y-1 p-3">
                    <MonitorPlay size={18} aria-hidden className="shrink-0 text-[var(--muted)]" />
                    <div className="min-w-0 flex-1 basis-40">
                      <p className="break-words font-semibold">{name(s)}</p>
                      <p className="break-words text-xs text-[var(--muted)]">
                        {[s.label ? KINDS[s.kind] ?? s.kind : "", s.model ?? "", s.lastSeen ? fmt(R.screenSeen, { when: seen(s.lastSeen, now) }) : R.screenNever].filter(Boolean).join(" · ")}
                      </p>
                    </div>
                    <Button size="sm" variant="ghost" onPress={() => { setTarget(s); remove.open(); }} data-testid="reseller-screen-remove">
                      <Trash2 size={14} aria-hidden /> {R.screenRemove}
                    </Button>
                  </li>
                ))}
              </ul>
            )}
            {full ? <p className="text-sm text-[var(--warning)]">{R.errors["already has all its screens"]}</p> : (
              <div className="flex flex-col gap-3 rounded-xl border border-[var(--border)] p-3">
                <Field label={R.screenCode} value={code} onChange={(v) => setCode(v.toUpperCase())} help={R.screenCodeHelp} testId="reseller-screen-code" autoFocus />
                <Field label={R.screenLabel} value={label} onChange={setLabel} help={R.screenLabelPh} testId="reseller-screen-label" />
                <Button variant="primary" className="self-start" isPending={busy} isDisabled={code.trim().length < 4} onPress={() => void activate()} data-testid="reseller-screen-activate">
                  {R.screenActivate}
                </Button>
              </div>
            )}
          </>
        )}
      </div>
      <Confirm state={remove} title={fmt(R.screenRemoveTitle, { name: target ? name(target) : "" })} body={R.screenRemoveText} action={R.screenRemove}
        onConfirm={() => { if (target) api.removeScreen(line.id, target.id).then(() => { toast.success(R.screenRemoved); load(); }, (e) => toast.danger(R.failed, { description: errorText(e) })); }} />
    </ResponsiveOverlay>
  );
}
