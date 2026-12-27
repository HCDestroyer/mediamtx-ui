import { useCallback, useMemo, useState, type ReactNode } from "react";
import { Button, Card, Chip, Switch, toast, useOverlayState } from "@heroui/react";
import { ArrowLeft, BadgeCheck, CircleAlert, Clock, ExternalLink, Eye, Info, ListChecks, MonitorPlay, Pencil, Plus, Settings2, TriangleAlert, Upload } from "lucide-react";
import { KpiCard } from "../../components/KpiCard";
import { EmptyView } from "../../components/StateViews";
import type { AgentClient } from "../../core/agent/api";
import {
  bytesText, duration, hintsOf, isOn, qualityOf, rateText, sizeText, upKbps, viewersOf, type Hint, type RestreamApi, type RestreamBroadcast, type RestreamBroadcastView,
  type RestreamDestination, type RestreamOverview, type RestreamQuality, type RestreamTarget,
} from "../../core/agent/restream";
import { fmt } from "../../i18n/es";
import { hrefFor } from "../../router";
import { useLoad } from "../radio/common";
import { BroadcastForm, WordsFields } from "./BroadcastForm";
import { DestinationForm } from "./DestinationForm";
import { Picture, StartStop } from "./LiveView";
import { StudioPart } from "./StudioPart";
import { TimeLine } from "./charts";
import { Pick, PlatformTile, StateChip, TargetChip, X, sayError, whenText } from "./common";

const C = X.room;
type FormPart = "source" | "targets" | "words" | "quality" | "backup" | "schedule";

const HINT_ICON = { bad: CircleAlert, warn: TriangleAlert, tip: Info } as const;
const HINT_COLOR = { bad: "text-[var(--danger)]", warn: "text-[var(--warning)]", tip: "text-[var(--muted)]" } as const;

function HintRow({ hint }: { hint: Hint }) {
  const Icon = HINT_ICON[hint.level];
  const what = hint.code === "source" ? { error: X.errors[String(hint.what.error)] ?? String(hint.what.error) } : hint.what;
  return (
    <li className="flex items-start gap-2 text-sm">
      <Icon size={16} aria-hidden className={`mt-0.5 shrink-0 ${HINT_COLOR[hint.level]}`} />
      <span className="min-w-0 break-words">{fmt(X.hints[hint.code], what)}</span>
    </li>
  );
}

/** The usual qualities at hand, without opening the form. */
const QUICK: [string, RestreamQuality][] = [2160, 1080, 720, 480].map((h) => [`h${h}`, { mode: "encode", height: h }]);

function quickKey(q: RestreamQuality | undefined): string {
  if (!q) return "same";
  if (q.mode === "copy") return "copy";
  return QUICK.find(([, x]) => x.mode === q.mode && x.height === q.height && !q.kbps && !q.fps && !q.vertical && !q.gpu)?.[0] ?? "own";
}

function DestinationRow({ b, target, dest, busy, onToggle, onQuality, onEdit }: {
  b: RestreamBroadcastView; target: RestreamTarget; dest: RestreamDestination; busy: boolean; onToggle: (on: boolean) => void; onQuality: (q: RestreamQuality | undefined) => void; onEdit: () => void;
}) {
  const s = b.status.targets[dest.id];
  const out = b.status.outputs.find((o) => o.targets.includes(dest.id));
  const state = target.off ? "off" : s?.state;
  const key = quickKey(target.quality);
  const wait = s?.nextTry ? Math.max(0, Math.round((Date.parse(s.nextTry) - Date.now()) / 1000)) : 0;
  const crossed = dest.crosspost?.length ? s?.look?.crossed ?? [] : null;
  return (
    <li className="flex flex-col gap-2 border-t border-[var(--border)] py-4 first:border-0 first:pt-0 last:pb-0" data-testid="restream-target">
      <div className="flex flex-wrap items-center gap-3">
        <PlatformTile platform={dest.platform} />
        <div className="min-w-0 flex-1">
          <p className="break-words font-medium">{dest.name}{dest.owner ? <span className="font-normal text-[var(--muted)]"> · {fmt(X.lending.of, { user: dest.owner })}</span> : null}</p>
          <p className="flex flex-wrap gap-x-3 text-sm tabular-nums text-[var(--muted)]">
            {s?.state === "live" ? <span>{rateText(s.kbps ?? 0)}</span> : null}
            {s?.state === "live" && out ? <span>{sizeText(out.plan.video)}{out.plan.copy ? ` · ${C.copied}` : ""}</span> : null}
            {s?.bytes ? <span>{bytesText(s.bytes)}</span> : null}
            {s?.retries ? <span>{fmt(C.retries, { n: s.retries })}</span> : null}
            {s?.look && !s.look.error ? <span className="inline-flex items-center gap-1 font-medium text-[var(--foreground)]"><Eye size={14} aria-hidden /> {fmt(X.live.viewers, { n: s.look.viewers ?? 0 })}</span> : null}
          </p>
        </div>
        {state ? <TargetChip state={state} /> : null}
        {dest.owner ? null : <Button isIconOnly size="sm" variant="ghost" aria-label={`${X.edit} ${dest.name}`} onPress={onEdit} data-testid="restream-target-edit"><Pencil size={15} aria-hidden /></Button>}
        <Switch isSelected={!target.off} isDisabled={busy} onChange={onToggle} aria-label={dest.name}><Switch.Content><Switch.Control><Switch.Thumb /></Switch.Control></Switch.Content></Switch>
      </div>
      {!target.off ? (
        <div className="flex flex-wrap items-center gap-3 sm:pl-11">
          <Pick hideLabel className="w-full sm:w-56" label={fmt(C.quality, { name: dest.name })} value={key} isDisabled={busy}
            onChange={(k) => { if (k === key || k === "own") return; onQuality(k === "same" ? undefined : k === "copy" ? { mode: "copy" } : QUICK.find(([id]) => id === k)?.[1]); }}
            options={[["same", C.sameQuality], ["copy", X.quality.modes.copy], ...QUICK.map(([id, q]) => [id, q.height === 2160 ? "2160p (UHD)" : `${q.height}p`] as const), ...(key === "own" ? [["own", `${C.otherQuality} · ${sizeText({ codec: "", height: qualityOf(b, target).height })}`] as const] : [])]} />
          {s?.look?.watch ? <a href={s.look.watch} target="_blank" rel="noreferrer" className="inline-flex min-h-9 items-center gap-1.5 text-sm font-medium hover:underline"><ExternalLink size={14} aria-hidden /> {C.watch}</a> : null}
        </div>
      ) : null}
      {s?.error && s.state === "retrying" ? (
        <div className="text-sm sm:pl-11">
          <p className="break-words text-[var(--danger)]">{X.errors[s.error] ?? s.error}{wait ? ` ${fmt(C.nextTry, { s: wait })}` : ""}</p>
          {s.detail ? <p className="break-words text-xs text-[var(--muted)]">{fmt(C.technical, { detail: s.detail })}</p> : null}
        </div>
      ) : null}
      {s?.look?.error ? <p className="break-words text-xs text-[var(--muted)] sm:pl-11">{fmt(C.technical, { detail: s.look.error })}</p> : null}
      {crossed && s?.state === "live" ? <p className="text-xs text-[var(--muted)] sm:pl-11">{crossed.length ? fmt(C.crossed, { pages: crossed.join(", ") }) : C.crossMissing}</p> : null}
    </li>
  );
}

function WordsCard({ api, b, onSaved }: { api: RestreamApi; b: RestreamBroadcastView; onSaved: () => void }) {
  const [edit, setEdit] = useState<{ title?: string; description?: string }>({});
  const [saving, setSaving] = useState(false);
  const title = edit.title ?? b.title ?? "";
  const description = edit.description ?? b.description ?? "";
  const changed = title !== (b.title ?? "") || description !== (b.description ?? "");
  const save = async () => {
    setSaving(true);
    try {
      await api.saveBroadcast({ ...b, title: title.trim(), description });
      toast.success(X.saved, isOn(b.status) ? { description: C.wordsSaved } : undefined);
      setEdit({});
      onSaved();
    } catch (e) {
      sayError(e);
    } finally {
      setSaving(false);
    }
  };
  return (
    <Card>
      <Card.Header><Card.Title>{C.words}</Card.Title></Card.Header>
      <Card.Content className="flex flex-col gap-4">
        <WordsFields title={title} description={description} placeholder={b.name} onChange={(p) => setEdit((x) => ({ ...x, ...p }))} />
        <p className="text-xs text-[var(--muted)]">{C.wordsHelp}</p>
        <Button variant="primary" className="self-start" isDisabled={!changed} isPending={saving} onPress={() => void save()} data-testid="restream-words-save">{X.save}</Button>
      </Card.Content>
    </Card>
  );
}

function Charts({ api, id }: { api: RestreamApi; id: string }) {
  const { data } = useLoad(useCallback(() => api.stats(id), [api, id]), 10000);
  const time = (x: number) => new Date(x * 1000).toLocaleTimeString("es", { hour: "2-digit", minute: "2-digit", hour12: false });
  const points = data ?? [];
  const seen = points.some((p) => p.v);
  return (
    <Card>
      <Card.Header><Card.Title>{C.charts}</Card.Title></Card.Header>
      <Card.Content className={`grid gap-6 ${seen ? "lg:grid-cols-2" : ""}`}>
        {points.length < 6 ? <p className="text-sm text-[var(--muted)]">{C.collecting}</p> : (
          <>
            <figure className="min-w-0">
              <figcaption className="mb-2 text-sm font-medium">{C.rate}</figcaption>
              <TimeLine name={C.rate} gap={45} label={time} value={(v) => rateText(v * 1000)} items={points.map((p) => ({ x: p.t, v: p.k / 1000, title: time(p.t) }))} />
            </figure>
            {seen ? (
              <figure className="min-w-0">
                <figcaption className="mb-2 text-sm font-medium">{C.viewersChart}</figcaption>
                <TimeLine whole name={C.viewersChart} gap={45} label={time} value={(v) => fmt(X.live.viewers, { n: v })} items={points.map((p) => ({ x: p.t, v: p.v ?? 0, title: time(p.t) }))} />
              </figure>
            ) : null}
          </>
        )}
      </Card.Content>
    </Card>
  );
}

/** One of the things that are set once and seldom touched. */
function Part({ title, onEdit, children }: { title: string; onEdit: () => void; children: ReactNode }) {
  return (
    <section className="flex flex-col gap-2 border-b border-[var(--border)] pb-4">
      <div className="flex items-center justify-between gap-2"><h3 className="text-sm font-semibold">{title}</h3>
        <Button size="sm" variant="ghost" aria-label={`${X.edit}: ${title}`} onPress={onEdit}><Pencil size={14} aria-hidden /> {X.edit}</Button></div>
      {children}
    </section>
  );
}

function BackupPart({ b, names, onEdit }: { b: RestreamBroadcastView; names: Record<string, string>; onEdit: (p: FormPart) => void }) {
  const list = [
    { id: "main", text: C_from.main, what: names[b.source.id] ?? b.source.id },
    ...(b.backup.source.id ? [{ id: "spare", text: C_from.spare, what: names[b.backup.source.id] ?? b.backup.source.id }] : []),
    ...(b.backup.clip ? [{ id: "clip", text: C_from.clip, what: b.backup.clip === "card" ? b.backup.text || X.form.clipTextPlaceholder : X.form.clipCurrent }] : []),
  ];
  const now = b.status.from || "";
  return (
    <Part title={C.backup} onEdit={() => onEdit("backup")}>
        {list.length === 1 ? <p className="text-sm text-[var(--muted)]">{C.backupNone}</p> : (
          <ol className="flex flex-col gap-2">
            {list.map((x, i) => (
              <li key={x.id} className={`flex items-center gap-3 rounded-xl px-3 py-2 ${isOn(b.status) && now === x.id ? "bg-[var(--accent-soft)] text-[var(--accent-soft-foreground)]" : ""}`} aria-current={now === x.id ? "true" : undefined}>
                <span className="text-sm font-semibold tabular-nums">{i + 1}</span>
                <span className="min-w-0"><span className="block text-sm font-medium">{x.text}</span><span className="block break-words text-xs opacity-80">{x.what}</span></span>
              </li>
            ))}
          </ol>
        )}
    </Part>
  );
}
const C_from = X.from;

/** Everything about one broadcast: what goes out, how each platform gets it, its words, its backup and its numbers. */
export function ControlRoom({ api, client, overview, id, reload }: { api: RestreamApi; client: AgentClient; overview: RestreamOverview; id: string; reload: () => void }) {
  const form = useOverlayState();
  const [part, setPart] = useState<FormPart | undefined>();
  const [target, setTarget] = useState<RestreamDestination | null | undefined>();
  const [busy, setBusy] = useState("");
  const sources = useLoad(useCallback(() => api.sources(), [api]));
  const names = useMemo(() => Object.fromEntries((sources.data?.services ?? []).map((s) => [s.id, s.name])), [sources.data]);
  const b = overview.broadcasts.find((x) => x.id === id);
  const back = hrefFor({ name: "restream", tab: "live" });
  if (!b) {
    return <EmptyView title={C.gone} action={<Button variant="secondary" onPress={() => { window.location.hash = back; }}><ArrowLeft size={16} aria-hidden /> {C.all}</Button>} />;
  }
  const s = b.status;
  const on = isOn(s);
  const hints = hintsOf(b, overview.destinations);
  const eyes = viewersOf(s);
  const edit = (p?: FormPart) => { setPart(p); form.open(); };
  const change = async (dest: string, act: () => Promise<unknown>, said?: string) => {
    setBusy(dest);
    try {
      await act();
      if (said) toast.success(said);
      reload();
    } catch (e) {
      sayError(e);
    } finally {
      setBusy("");
    }
  };
  const withQuality = (dest: string, quality: RestreamQuality | undefined): RestreamBroadcast => ({ ...b, targets: b.targets.map((x) => (x.id === dest ? { ...x, quality } : x)) });
  return (
    <div className="flex flex-col gap-6" data-testid="restream-room">
      <header className="flex flex-col gap-3">
        <a href={back} className="inline-flex items-center gap-1.5 self-start text-sm font-medium text-[var(--muted)] hover:text-[var(--foreground)]"><ArrowLeft size={15} aria-hidden /> {C.all}</a>
        <div className="flex flex-wrap items-center gap-3">
          <h1 className="page-title min-w-0 break-words">{b.name}</h1>
          <StateChip status={s} />
          {b.owner ? <Chip size="sm" variant="soft">{fmt(X.lending.of, { user: b.owner })}</Chip> : null}
          <div className="ml-auto flex gap-2">
            <Button variant="secondary" onPress={() => edit()} data-testid="restream-edit"><Settings2 size={14} aria-hidden /> {C.settings}</Button>
            <StartStop api={api} broadcast={b} onDone={reload} />
          </div>
        </div>
      </header>

      {on ? (
        <div className="grid grid-cols-2 gap-3 xl:grid-cols-4">
          <KpiCard icon={<Clock size={16} aria-hidden />} label={C.time} value={s.since ? duration((Date.now() - Date.parse(s.since)) / 1000) : "—"} hint={s.until ? fmt(X.live.until, { time: whenText(s.until) }) : undefined} />
          <KpiCard icon={<Upload size={16} aria-hidden />} label={C.upload} value={rateText(upKbps(s))} />
          <KpiCard icon={<Eye size={16} aria-hidden />} label={C.viewers} value={eyes.known ? String(eyes.total) : "—"} hint={eyes.known ? undefined : C.viewersUnknown} />
          <KpiCard icon={<MonitorPlay size={16} aria-hidden />} label={C.input} value={s.from === "main" || !s.from ? sizeText(s.media?.video) : "—"} hint={s.from ? X.from[s.from] : undefined} tone={s.from && s.from !== "main" ? "warning" : undefined} />
        </div>
      ) : null}

      <div className="grid grid-cols-1 items-start gap-6 lg:grid-cols-[minmax(0,1.6fr)_minmax(0,1fr)]">
        <div className="flex min-w-0 flex-col gap-6">
          <Card>
            <Card.Content className="flex flex-col gap-2">
              <Picture api={api} id={b.id} on={on} />
              <p className="text-xs text-[var(--muted)]">{on ? C.pictureHelp : C.noPicture}</p>
            </Card.Content>
          </Card>
          <Card>
            <Card.Header className="flex flex-row items-center justify-between gap-2"><Card.Title>{C.destinations}</Card.Title>
              {b.targets.length ? <Button size="sm" variant="ghost" onPress={() => edit("targets")} data-testid="restream-choose"><ListChecks size={15} aria-hidden /> {C.choose}</Button> : null}</Card.Header>
            <Card.Content>
              {b.targets.length === 0 ? (
                <div className="flex flex-col items-start gap-3">
                  <p className="text-sm text-[var(--muted)]">{C.noDestinations}</p>
                  {overview.destinations.length ? <Button variant="primary" onPress={() => edit("targets")}><ListChecks size={16} aria-hidden /> {C.choose}</Button>
                    : <Button variant="primary" onPress={() => setTarget(null)}><Plus size={16} aria-hidden /> {X.form.addTarget}</Button>}
                </div>
              ) : (
                <ul>
                  {b.targets.map((x) => {
                    const d = overview.destinations.find((y) => y.id === x.id);
                    return d ? <DestinationRow key={x.id} b={b} target={x} dest={d} busy={busy === x.id}
                      onToggle={(v) => void change(x.id, () => api.setTarget(b.id, x.id, !v), fmt(v ? C.turnedOn : C.turnedOff, { name: d.name }))}
                      onQuality={(q) => void change(x.id, () => api.saveBroadcast(withQuality(x.id, q)), X.saved)} onEdit={() => setTarget(d)} /> : null;
                  })}
                </ul>
              )}
            </Card.Content>
          </Card>
        </div>
        <div className="flex min-w-0 flex-col gap-6">
          {on ? <Card data-testid="restream-health">
            <Card.Header><Card.Title>{C.health}</Card.Title></Card.Header>
            <Card.Content>
              {hints.length ? <ul className="flex flex-col gap-3">{hints.map((h, i) => <HintRow key={i} hint={h} />)}</ul>
                : <p className="flex items-center gap-2 text-sm"><BadgeCheck size={16} aria-hidden className="text-[var(--success)]" /> {C.allGood}</p>}
            </Card.Content>
          </Card> : null}
          <WordsCard key={b.id} api={api} b={b} onSaved={reload} />
          <Card>
            <Card.Header><Card.Title>{C.more}</Card.Title></Card.Header>
            <Card.Content className="flex flex-col gap-4">
              <BackupPart b={b} names={names} onEdit={edit} />
              <Part title={C.schedule} onEdit={() => edit("schedule")}>
                <div className="flex flex-col gap-1 text-sm">
              {(b.schedule ?? []).length === 0 ? <p className="text-[var(--muted)]">{C.noSchedule}</p> : (b.schedule ?? []).map((x, i) => (
                <p key={i} className="flex flex-wrap justify-between gap-x-3"><span>{x.date || [1, 2, 3, 4, 5, 6, 0].filter((d) => x.days?.includes(d)).map((d) => X.form.days[d]).join(" ")}</span><span className="tabular-nums">{x.from}–{x.to}</span></p>
              ))}
              {!on && s.next ? <p className="text-[var(--muted)]">{fmt(X.live.nextSlot, { time: whenText(s.next) })}</p> : null}
                </div>
              </Part>
              <StudioPart api={api} id={b.id} server={client.baseUrl || window.location.origin} />
            </Card.Content>
          </Card>
        </div>
      </div>
      {on ? <Charts api={api} id={b.id} /> : null}
      {form.isOpen ? <BroadcastForm key={part ?? "all"} api={api} client={client} state={form} broadcast={b} overview={overview} only={part} onSaved={reload} onDestinations={reload} /> : null}
      {target !== undefined ? <DestinationForm api={api} overview={overview} destination={target} onClose={() => setTarget(undefined)}
        onSaved={(d) => { if (target) reload(); else void change(d.id, () => api.saveBroadcast({ ...b, targets: [...b.targets, { id: d.id }] })); }} /> : null}
    </div>
  );
}
