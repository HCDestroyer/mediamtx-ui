import { useCallback, useEffect, useState } from "react";
import { Button, useOverlayState } from "@heroui/react";
import { Clapperboard, Unplug } from "lucide-react";
import { ResponsiveOverlay } from "../../components/ResponsiveOverlay";
import type { RestreamApi, RestreamStudio, StudioInvite } from "../../core/agent/restream";
import { fmt, t } from "../../i18n/es";
import { Confirm, CopyRow, useLoad } from "../radio/common";
import { X, sayError } from "./common";

const S = t.restreamStudio;

function seenText(iso: string | undefined): string {
  if (!iso) return S.never;
  const s = (Date.now() - Date.parse(iso)) / 1000;
  return s < 30 ? S.now : fmt(S.seen, { date: new Date(iso).toLocaleString("es", { day: "numeric", month: "long", hour: "2-digit", minute: "2-digit" }) });
}

/** The studios that handle a broadcast from another computer: connect one, and take it away. */
export function StudioPart({ api, id, server }: { api: RestreamApi; id: string; server: string }) {
  const { data, reload } = useLoad(useCallback(() => api.studios(), [api]), 5000);
  const [invite, setInvite] = useState<StudioInvite | null>(null);
  const [left, setLeft] = useState(0);
  const [known, setKnown] = useState<string[]>([]);
  const [target, setTarget] = useState<RestreamStudio | null>(null);
  const [busy, setBusy] = useState(false);
  const show = useOverlayState();
  const del = useOverlayState();
  const mine = (data ?? []).filter((s) => s.whole || s.broadcast === id);
  const entered = show.isOpen ? mine.find((s) => !s.whole && !known.includes(s.id)) : undefined;
  useEffect(() => {
    if (!invite) return;
    const tick = () => setLeft(Math.max(0, Math.round((Date.parse(invite.until) - Date.now()) / 1000)));
    tick();
    const timer = setInterval(tick, 1000);
    return () => clearInterval(timer);
  }, [invite]);
  const connect = async () => {
    setBusy(true);
    try {
      setKnown(mine.map((s) => s.id));
      setInvite(await api.inviteStudio(id));
      show.open();
    } catch (e) {
      sayError(e);
    } finally {
      setBusy(false);
    }
  };
  const remove = async () => {
    if (!target) return;
    try {
      await api.removeStudio(target.id);
      reload();
    } catch (e) {
      sayError(e);
    }
  };
  const code = invite ? `${invite.code.slice(0, 4)}-${invite.code.slice(4)}` : "";
  return (
    <section className="flex flex-col gap-3" data-testid="restream-studio">
        <h3 className="text-sm font-semibold">{S.title}</h3>
        <p className="text-sm text-[var(--muted)]">{S.help}</p>
        {mine.length ? (
          <ul className="flex flex-col gap-3">
            {mine.map((s) => (
              <li key={s.id} className="flex items-center gap-3" data-testid="restream-studio-item">
                <Clapperboard size={18} aria-hidden className="shrink-0 text-[var(--muted)]" />
                <div className="min-w-0 flex-1">
                  <p className="break-words text-sm font-medium">{s.name}</p>
                  {s.whole ? <p className="text-xs text-[var(--muted)]">{S.whole}</p> : null}
                  <p className="text-xs text-[var(--muted)]">{seenText(s.seen)}</p>
                </div>
                <Button isIconOnly size="sm" variant="ghost" aria-label={fmt(S.removeLabel, { name: s.name })} onPress={() => { setTarget(s); del.open(); }}><Unplug size={16} aria-hidden /></Button>
              </li>
            ))}
          </ul>
        ) : null}
        <Button variant="secondary" className="self-start" isPending={busy} onPress={() => void connect()} data-testid="restream-studio-connect">{S.connect}</Button>
      {show.isOpen && invite ? (
        <ResponsiveOverlay state={show} title={S.connect} size="md" cancel={false}
          footer={<Button variant={entered ? "primary" : "secondary"} onPress={() => show.close()}>{S.close}</Button>}>
          {entered ? (
            <p role="status" className="py-4 text-base font-medium">{fmt(S.entered, { name: entered.name })}</p>
          ) : left === 0 ? (
            <div className="flex flex-col items-start gap-4">
              <p className="text-sm">{S.expired}</p>
              <Button variant="primary" isPending={busy} onPress={() => void connect()}>{S.again}</Button>
            </div>
          ) : (
            <div className="flex flex-col gap-4">
              <p className="text-sm">{S.how}</p>
              <CopyRow label={S.link} value={`${server}/estudio/${invite.code}`} testId="restream-studio-link" />
              <p className="text-sm text-[var(--muted)]">{fmt(S.byHand, { server, code })}</p>
              <p className="text-sm tabular-nums text-[var(--muted)]">{fmt(S.left, { time: `${Math.floor(left / 60)}:${String(left % 60).padStart(2, "0")}` })}</p>
            </div>
          )}
        </ResponsiveOverlay>
      ) : null}
      <Confirm state={del} title={fmt(S.removeTitle, { name: target?.name ?? "" })} body={target?.whole ? S.removeWhole : S.removeBody} action={X.remove} onConfirm={() => void remove()} />
    </section>
  );
}
