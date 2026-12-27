import { useEffect, useState } from "react";
import { Button, Card, toast, useOverlayState } from "@heroui/react";
import { CalendarClock, Eye, Pencil, Play, Plus, Podcast, SlidersVertical, Square, Trash2, Upload } from "lucide-react";
import { RowMenu } from "../../components/RowMenu";
import { EmptyView } from "../../components/StateViews";
import type { AgentClient } from "../../core/agent/api";
import { duration, isOn, rateText, sizeText, upKbps, viewersOf, type RestreamApi, type RestreamBroadcastView, type RestreamOverview } from "../../core/agent/restream";
import { fmt } from "../../i18n/es";
import { hrefFor } from "../../router";
import { Confirm } from "../radio/common";
import { BroadcastForm } from "./BroadcastForm";
import { PlatformTile, StateChip, X, sayError, whenText } from "./common";

const L = X.live;

/** What goes out now, asked again every few seconds while the broadcast is on. */
export function Picture({ api, id, on, className = "" }: { api: RestreamApi; id: string; on: boolean; className?: string }) {
  const [src, setSrc] = useState("");
  useEffect(() => {
    if (!on) {
      setSrc("");
      return;
    }
    let live = true;
    let timer = 0;
    const run = async () => {
      if (!document.hidden) {
        const next = await api.picture(id).catch(() => "");
        if (live && next) setSrc(next);
      }
      if (live) timer = window.setTimeout(() => void run(), 5000);
    };
    void run();
    return () => {
      live = false;
      window.clearTimeout(timer);
    };
  }, [api, id, on]);
  return (
    <div className={`grid aspect-video w-full place-items-center overflow-hidden rounded-xl bg-[#0b0d10] ${className}`}>
      {src ? <img src={src} alt={X.room.picture} className="size-full object-contain" /> : <Podcast size={28} aria-hidden className="text-white/35" />}
    </div>
  );
}

export function StartStop({ api, broadcast: b, onDone, size }: { api: RestreamApi; broadcast: RestreamBroadcastView; onDone: () => void; size?: "sm" }) {
  const [busy, setBusy] = useState(false);
  const ask = useOverlayState();
  const run = async (act: () => Promise<unknown>, said: string) => {
    setBusy(true);
    try {
      await act();
      toast.success(said);
      onDone();
    } catch (e) {
      sayError(e);
    } finally {
      setBusy(false);
    }
  };
  const ready = b.targets.some((x) => !x.off);
  return isOn(b.status) ? (
    <>
      <Button size={size} variant="danger" isPending={busy} onPress={ask.open} data-testid="restream-stop"><Square size={14} aria-hidden /> {L.stop}</Button>
      <Confirm state={ask} title={fmt(L.stopTitle, { name: b.name })} body={L.stopBody} action={L.stop} onConfirm={() => void run(() => api.stop(b.id), L.stopped)} />
    </>
  ) : (
    <Button size={size} variant="primary" isPending={busy} isDisabled={!ready} onPress={() => void run(() => api.start(b.id), L.started)} data-testid="restream-start">
      <Play size={14} aria-hidden /> {L.start}
    </Button>
  );
}

function BroadcastCard({ api, b, overview, reload, onEdit, onRemove }: {
  api: RestreamApi; b: RestreamBroadcastView; overview: RestreamOverview; reload: () => void; onEdit: () => void; onRemove: () => void;
}) {
  const s = b.status;
  const on = isOn(s);
  const href = hrefFor({ name: "restream", tab: "live", id: b.id });
  const dests = b.targets.flatMap((x) => overview.destinations.filter((d) => d.id === x.id).map((d) => ({ d, off: x.off })));
  const up = Object.values(s.targets).filter((x) => x.state === "live").length;
  const wanted = dests.filter((x) => !x.off).length;
  const eyes = viewersOf(s);
  const best = s.outputs.reduce((n, o) => Math.max(n, o.plan.video.height ?? 0), 0);
  return (
    <Card className="h-full" data-testid="restream-card">
      <Card.Content className="flex h-full flex-col gap-4">
        <a href={href} aria-label={`${L.open}: ${b.name}`} className="block rounded-xl outline-offset-2"><Picture api={api} id={b.id} on={on} /></a>
        <div className="flex items-start gap-2">
          <div className="min-w-0 flex-1">
            <h2 className="break-words text-base font-semibold"><a href={href} className="hover:underline">{b.name}</a></h2>
            <p className="break-words text-sm text-[var(--muted)]">
              {b.owner ? `${fmt(X.lending.of, { user: b.owner })} · ` : ""}{on ? fmt(L.destinations, { on: up, n: wanted }) : wanted ? fmt(L.destinationsOff, { n: wanted }) : L.noDestinations}
            </p>
          </div>
          <StateChip status={s} />
        </div>
        {dests.length ? (
          <ul className="flex flex-wrap gap-1.5">
            {dests.map(({ d, off }) => <li key={d.id} title={d.name} className={off ? "opacity-35" : ""}><PlatformTile platform={d.platform} size={26} /><span className="sr-only">{d.name}</span></li>)}
          </ul>
        ) : null}
        {on ? (
          <p className="flex flex-wrap gap-x-4 gap-y-1 text-sm tabular-nums text-[var(--muted)]">
            {s.since ? <span>{duration((Date.now() - Date.parse(s.since)) / 1000)}</span> : null}
            {best ? <span>{sizeText({ codec: "", height: best })}</span> : null}
            <span className="inline-flex items-center gap-1"><Upload size={14} aria-hidden /> {rateText(upKbps(s))}</span>
            {eyes.known ? <span className="inline-flex items-center gap-1"><Eye size={14} aria-hidden /> {fmt(L.viewers, { n: eyes.total })}</span> : null}
          </p>
        ) : null}
        {s.until || s.next || s.skipped ? (
          <p className="flex items-center gap-1.5 text-sm text-[var(--muted)]"><CalendarClock size={14} aria-hidden className="shrink-0" />
            {on && s.until ? fmt(L.until, { time: whenText(s.until) }) : s.skipped ? L.skipped : s.next ? fmt(L.nextSlot, { time: whenText(s.next) }) : ""}
          </p>
        ) : null}
        <div className="mt-auto flex items-center gap-2">
          <StartStop api={api} broadcast={b} onDone={reload} />
          <Button variant="secondary" onPress={() => { window.location.hash = href; }}><SlidersVertical size={14} aria-hidden /> {X.trailRoom}</Button>
          <span className="ml-auto" />
          <RowMenu label={`${X.more}: ${b.name}`} actions={[
            { id: "edit", label: X.edit, icon: Pencil, onAction: onEdit },
            { id: "remove", label: X.remove, icon: Trash2, danger: true, onAction: onRemove },
          ]} />
        </div>
      </Card.Content>
    </Card>
  );
}

export function LiveView({ api, client, overview, reload }: { api: RestreamApi; client: AgentClient; overview: RestreamOverview; reload: () => void }) {
  const form = useOverlayState();
  const del = useOverlayState();
  const [target, setTarget] = useState<RestreamBroadcastView | null>(null);
  const add = () => { setTarget(null); form.open(); };
  const remove = async () => {
    if (!target) return;
    try {
      await api.removeBroadcast(target.id);
      toast.success(L.removed);
      reload();
    } catch (e) {
      sayError(e);
    }
  };
  const button = <Button variant="primary" onPress={add} data-testid="restream-add"><Plus size={16} aria-hidden /> {L.add}</Button>;
  return (
    <section className="flex flex-col gap-4">
      {overview.broadcasts.length === 0 ? <EmptyView icon={Podcast} title={L.empty} text={L.emptyHint} action={button} /> : (
        <>
          <div className="flex justify-end">{button}</div>
          <ul className="grid grid-cols-1 gap-4 md:grid-cols-2 xl:grid-cols-3">
            {overview.broadcasts.map((b) => (
              <li key={b.id}>
                <BroadcastCard api={api} b={b} overview={overview} reload={reload} onEdit={() => { setTarget(b); form.open(); }} onRemove={() => { setTarget(b); del.open(); }} />
              </li>
            ))}
          </ul>
        </>
      )}
      <p className="text-xs text-[var(--muted)]">{X.rights}</p>
      {form.isOpen ? <BroadcastForm api={api} client={client} state={form} broadcast={target} overview={overview} onDestinations={reload}
        onSaved={(id) => { reload(); if (!target) window.location.hash = hrefFor({ name: "restream", tab: "live", id }); }} /> : null}
      <Confirm state={del} title={fmt(L.removeTitle, { name: target?.name ?? "" })} body={L.removeBody} action={X.remove} onConfirm={() => void remove()} />
    </section>
  );
}
