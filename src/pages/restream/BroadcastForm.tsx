import { useCallback, useState } from "react";
import { Alert, Button, Checkbox, Chip, Input, Label, TextArea, TextField, ToggleButton, ToggleButtonGroup, toast, type useOverlayState } from "@heroui/react";
import { Pencil, Plus, ScanSearch, SlidersHorizontal, Trash2 } from "lucide-react";
import { Choice } from "../../components/Choice";
import { FormTabs } from "../../components/FormTabs";
import { ResponsiveOverlay } from "../../components/ResponsiveOverlay";
import { SlatePicture } from "../../components/SlatePicture";

import {
  emptyBroadcast, rateText, sizeText, type RestreamApi, type RestreamBroadcast, type RestreamMedia, type RestreamOverview, type RestreamPlan, type RestreamPrivacy,
  type RestreamDestination, type RestreamSlot, type RestreamSource, type RestreamSources, type RestreamTarget,
} from "../../core/agent/restream";
import type { AgentClient } from "../../core/agent/api";
import { fmt } from "../../i18n/es";
import { Field, useLoad } from "../radio/common";
import { Pick, PlatformTile, X, errorText, sayError } from "./common";
import { DestinationForm } from "./DestinationForm";
import { QualityFields } from "./QualityFields";

const F = X.form;
type Part = keyof typeof F.tabs;
const PARTS = Object.keys(F.tabs) as Part[];

function SourceField({ label, value, onChange, sources, allowNone, plain, help, testId }: {
  label: string; value: RestreamSource; onChange: (s: RestreamSource) => void; sources: RestreamSources | null; allowNone?: boolean; plain?: boolean; help?: string; testId?: string;
}) {
  const list = (sources?.services ?? []).map((s) => [s.id, !s.running ? `${s.name} · ${F.stopped}` : !s.signal ? `${s.name} · ${F.noSignal}` : s.name] as const);
  const known = value.kind !== "service" || !value.id || list.some(([id]) => id === value.id);
  return (
    <div className="flex flex-col gap-2">
      {!plain && sources?.paths || value.kind === "path" ? (
        <Choice value={value.kind || "service"} onChange={(kind) => onChange({ kind, id: "" })} size="sm" aria-label={label}>
          <ToggleButton id="service">{F.fromList}</ToggleButton>
          <ToggleButton id="path">{F.fromPath}</ToggleButton>
        </Choice>
      ) : null}
      {value.kind === "path" ? (
        <Field label={F.path} value={value.id} onChange={(id) => onChange({ kind: "path", id: id.trim() })} help={F.pathHelp} />
      ) : (
        <Pick label={label} value={value.id || (allowNone ? "-" : "")} placeholder={F.choose} help={help} testId={testId}
          onChange={(id) => onChange({ kind: "service", id: id === "-" ? "" : id })}
          options={[...(allowNone ? [["-", F.none] as const] : []), ...(known ? [] : [[value.id, value.id] as const]), ...list]} />
      )}
    </div>
  );
}

function SlotFields({ slot, n, onChange, onRemove }: { slot: RestreamSlot; n: number; onChange: (s: RestreamSlot) => void; onRemove: () => void }) {
  const once = slot.date !== undefined;
  return (
    <fieldset className="flex flex-col gap-3 rounded-2xl border border-[var(--border)] p-4">
      <div className="flex flex-wrap items-center gap-2">
        <legend className="mr-auto text-sm font-medium">{fmt(F.slot, { n })}</legend>
        <Choice size="sm" value={once ? "once" : "weekly"} aria-label={fmt(F.slot, { n })}
          onChange={(v) => onChange(v === "once" ? { date: "", from: slot.from, to: slot.to } : { days: [], from: slot.from, to: slot.to })}>
          <ToggleButton id="weekly">{F.weekly}</ToggleButton>
          <ToggleButton id="once">{F.once}</ToggleButton>
        </Choice>
        <Button size="sm" variant="ghost" isIconOnly aria-label={`${X.remove} ${fmt(F.slot, { n })}`} onPress={onRemove}><Trash2 size={15} aria-hidden /></Button>
      </div>
      {once ? <Field label={F.date} type="date" value={slot.date ?? ""} onChange={(date) => onChange({ ...slot, date })} /> : (
        <ToggleButtonGroup selectionMode="multiple" size="sm" className="flex-wrap" aria-label={F.weekly} selectedKeys={(slot.days ?? []).map(String)}
          onSelectionChange={(keys) => onChange({ ...slot, days: [...keys].map(Number).sort() })}>
          {[1, 2, 3, 4, 5, 6, 0].map((d) => <ToggleButton key={d} id={String(d)} aria-label={F.dayNames[d]}>{F.days[d]}</ToggleButton>)}
        </ToggleButtonGroup>
      )}
      <div className="grid grid-cols-2 gap-3">
        <Field label={F.begins} type="time" value={slot.from} onChange={(from) => onChange({ ...slot, from })} />
        <Field label={F.ends} type="time" value={slot.to} onChange={(to) => onChange({ ...slot, to })} />
      </div>
      {slot.from && slot.to && slot.to <= slot.from ? <p className="text-xs text-[var(--muted)]">{F.nextDay}</p> : null}
    </fieldset>
  );
}

const slotReady = (s: RestreamSlot) => Boolean(s.from && s.to && (s.date !== undefined ? s.date : s.days?.length));

/** The server's clock now, "18:30": the schedule is in its time. */
export function serverTime(o: Pick<RestreamOverview, "now" | "utcOffset">): string {
  return new Date(Date.parse(o.now) + o.utcOffset * 1000).toISOString().slice(11, 16);
}

/** What a broadcast sends, where, with what words and what covers it when it fails. A new one asks for the channel and the destinations; `only` shows one part. */
export function BroadcastForm({ api, client, state, broadcast, overview, only, onSaved, onDestinations }: {
  api: RestreamApi; client: AgentClient; state: ReturnType<typeof useOverlayState>; broadcast: RestreamBroadcast | null; overview: RestreamOverview; only?: Part;
  onSaved: (id: string) => void; onDestinations: () => void;
}) {
  const [b, setB] = useState<RestreamBroadcast>(() => {
    if (!broadcast) return emptyBroadcast();
    const none: RestreamSource = { kind: "service", id: "" };
    return { ...broadcast, schedule: broadcast.schedule ?? [], backup: { ...broadcast.backup, source: broadcast.backup.source.id ? broadcast.backup.source : none } };
  });
  const [part, setPart] = useState<Part>(only ?? "source");
  const [one, setOne] = useState(only);
  const [short, setShort] = useState(!broadcast);
  const [saving, setSaving] = useState(false);
  const [tried, setTried] = useState(false);
  const [dest, setDest] = useState<RestreamDestination | null | undefined>();
  const [look, setLook] = useState<{ media: RestreamMedia; plan: RestreamPlan } | string | null>(null);
  const [looking, setLooking] = useState(false);
  const sources = useLoad(useCallback(() => api.sources(), [api]));
  const set = (p: Partial<RestreamBroadcast>) => setB((x) => ({ ...x, ...p }));
  const setBackup = (p: Partial<RestreamBroadcast["backup"]>) => setB((x) => ({ ...x, backup: { ...x.backup, ...p } }));
  const setTarget = (id: string, p: Partial<RestreamTarget>) => setB((x) => ({ ...x, targets: x.targets.map((y) => (y.id === id ? { ...y, ...p } : y)) }));

  const bad: Partial<Record<Part, string>> = {
    source: !b.source.id ? F.needs.source : !b.name.trim() ? F.needs.name : undefined,
    backup: b.backup.source.id && b.backup.source.id === b.source.id && b.backup.source.kind === b.source.kind ? F.needs.backup : undefined,
    schedule: (b.schedule ?? []).every(slotReady) ? undefined : F.needs.slot,
  };
  const problem = PARTS.find((p) => bad[p]);
  const clip = b.backup.clip ?? "";
  const clipKind = clip === "" ? "none" : clip === "card" ? "card" : "file";
  const media = look && typeof look !== "string" ? look.media : null;
  const chosen = b.targets.flatMap((x) => { const d = overview.destinations.find((y) => y.id === x.id); return d ? [{ target: x, dest: d }] : []; });

  const save = async () => {
    setTried(true);
    if (problem) {
      if (problem !== one) setOne(undefined);
      setPart(problem);
      return;
    }
    setSaving(true);
    try {
      const clean = { ...b, name: b.name.trim(), backup: { ...b.backup, clip: clip === "file" ? "" : clip } };
      const saved = broadcast ? await api.saveBroadcast(clean) : await api.addBroadcast(clean);
      toast.success(X.saved);
      state.close();
      onSaved(saved.id);
    } catch (e) {
      sayError(e);
    } finally {
      setSaving(false);
    }
  };
  const check = async () => {
    setLooking(true);
    setLook(null);
    try {
      setLook(await api.check(b.source, b.quality));
    } catch (e) {
      setLook(errorText(e));
    } finally {
      setLooking(false);
    }
  };

  const show = (part: Part) => (
    <div className="flex flex-col gap-5 pt-1">
      {tried && bad[part] ? <Alert status="danger"><Alert.Content><Alert.Description>{bad[part]}</Alert.Description></Alert.Content></Alert> : null}

      {part === "source" ? (
        <>
          <SourceField label={F.channel} value={b.source} sources={sources.data} plain={short} testId="restream-source" onChange={(source) => {
            setLook(null);
            const s = source.kind === "service" ? sources.data?.services.find((x) => x.id === source.id) : undefined;
            const before = sources.data?.services.find((x) => x.id === b.source.id)?.name ?? "";
            set({ source, ...(s && (!b.name || b.name === before) ? { name: s.name } : {}) });
          }} />
          <Field label={F.name} value={b.name} onChange={(name) => set({ name })} help={F.nameHelp} testId="restream-name" />
          {short ? null : <div className="flex flex-col items-start gap-2">
            <Button variant="secondary" onPress={() => void check()} isPending={looking} isDisabled={!b.source.id}><ScanSearch size={16} aria-hidden /> {looking ? F.checking : F.check}</Button>
            {look ? (
              <p role="status" className={`text-sm ${typeof look === "string" ? "text-[var(--danger)]" : "text-[var(--muted)]"}`}>
                {typeof look === "string" ? look : look.plan.copy ? fmt(F.checkCopy, { size: sizeText(look.plan.video) }) : fmt(F.checkEncode, {
                  size: sizeText(look.media.video), codec: (look.media.video?.codec ?? "").toUpperCase(),
                  out: `${sizeText(look.plan.video)}, ${rateText(look.plan.kbps ?? 0)}`, why: F.why[look.plan.why ?? ""] ?? "",
                })}
              </p>
            ) : null}
          </div>}
        </>
      ) : null}

      {part === "targets" ? (
        <div className="flex flex-col gap-3">
          <p className="text-sm text-[var(--muted)]">{F.targetsHelp}</p>
          {overview.destinations.length === 0 ? <p className="text-sm">{F.noTargets}</p> : null}
          <ul className="grid grid-cols-1 gap-2 sm:grid-cols-2">
            {overview.destinations.map((d) => {
              const on = b.targets.some((x) => x.id === d.id);
              return (
                <li key={d.id} className={`flex items-center gap-1 rounded-2xl border py-1.5 pl-3 pr-1.5 ${on ? "border-[var(--accent)]" : "border-[var(--border)]"}`}>
                  <Checkbox isSelected={on} className="min-w-0 flex-1"
                    onChange={(v) => set({ targets: v ? [...b.targets, { id: d.id }] : b.targets.filter((x) => x.id !== d.id) })}>
                    <Checkbox.Content className="flex w-full min-w-0 items-center gap-3 font-normal">
                      <Checkbox.Control><Checkbox.Indicator /></Checkbox.Control>
                      <PlatformTile platform={d.platform} size={28} />
                      <span className="min-w-0 break-words text-sm">{d.name}{d.owner ? <span className="text-[var(--muted)]"> · {fmt(X.lending.of, { user: d.owner })}</span> : null}</span>
                    </Checkbox.Content>
                  </Checkbox>
                  {d.owner ? null : <Button isIconOnly size="sm" variant="ghost" aria-label={`${X.edit} ${d.name}`} onPress={() => setDest(d)}><Pencil size={15} aria-hidden /></Button>}
                </li>
              );
            })}
          </ul>
          <Button variant="secondary" className="self-start" onPress={() => setDest(null)}><Plus size={16} aria-hidden /> {F.addTarget}</Button>
        </div>
      ) : null}

      {part === "words" ? (
        <>
          <p className="text-sm text-[var(--muted)]">{X.room.wordsHelp}</p>
          <WordsFields title={b.title ?? ""} description={b.description ?? ""} placeholder={b.name} onChange={set} />
          <div className="flex flex-col gap-1.5">
            <Label>{F.privacy}</Label>
            <Choice value={(b.privacy || "public") as RestreamPrivacy} onChange={(privacy) => set({ privacy })} aria-label={F.privacy} isDetached className="flex-wrap justify-start gap-1.5">
              {(["public", "unlisted", "private"] as const).map((p) => <ToggleButton key={p} id={p}>{F.privacies[p]}</ToggleButton>)}
            </Choice>
            <p className="text-xs text-[var(--muted)]">{F.privacyHelp}</p>
          </div>
          {chosen.filter((c) => c.dest.account).map(({ target, dest }) => (
            <TextField key={dest.id} value={target.title ?? ""} onChange={(title) => setTarget(dest.id, { title: title || undefined })}>
              <Label>{fmt(F.ownWords, { name: dest.name })}</Label>
              <Input fullWidth maxLength={100} />
              <p className="text-xs text-[var(--muted)]">{F.ownWordsHelp}</p>
            </TextField>
          ))}
        </>
      ) : null}

      {part === "quality" ? (
        <>
          <QualityFields value={b.quality} onChange={(quality) => set({ quality })} gpu={overview.gpu} audio={media?.audio} />
          {chosen.length ? (
            <section className="flex flex-col gap-3 border-t border-[var(--border)] pt-4">
              <div>
                <h3 className="text-sm font-semibold">{X.quality.per}</h3>
                <p className="text-xs text-[var(--muted)]">{X.quality.perHelp}</p>
              </div>
              {chosen.map(({ target, dest }) => (
                <div key={dest.id} className="flex flex-col gap-3 rounded-2xl border border-[var(--border)] p-4">
                  <div className="flex flex-wrap items-center gap-3">
                    <PlatformTile platform={dest.platform} size={28} />
                    <span className="min-w-0 flex-1 break-words text-sm font-medium">{dest.name}</span>
                    <Choice size="sm" value={target.quality ? "own" : "same"} aria-label={fmt(X.room.quality, { name: dest.name })}
                      onChange={(v) => setTarget(dest.id, { quality: v === "own" ? { mode: "encode", height: 720 } : undefined })}>
                      <ToggleButton id="same">{X.room.sameQuality}</ToggleButton>
                      <ToggleButton id="own">{X.room.otherQuality}</ToggleButton>
                    </Choice>
                  </div>
                  {target.quality ? <QualityFields inline value={target.quality} onChange={(quality) => setTarget(dest.id, { quality })} gpu={overview.gpu} /> : null}
                </div>
              ))}
            </section>
          ) : null}
        </>
      ) : null}

      {part === "backup" ? (
        <>
          <p className="text-sm text-[var(--muted)]">{F.backupHelp}</p>
          <SourceField label={F.backupChannel} allowNone value={b.backup.source} sources={sources.data} help={F.backupChannelHelp} onChange={(source) => setBackup({ source })} testId="restream-backup-source" />
          <div className="flex flex-col gap-1.5">
            <Label>{F.clip}</Label>
            <Choice value={clipKind} aria-label={F.clip} isDetached className="flex-wrap justify-start gap-1.5" onChange={(k) => setBackup({ clip: k === "none" ? "" : k })}>
              {(["none", "card", "file"] as const).map((k) => <ToggleButton key={k} id={k}>{F.clips[k]}</ToggleButton>)}
            </Choice>
          </div>
          {clipKind === "card" ? <Field label={F.clipText} value={b.backup.text ?? ""} placeholder={F.clipTextPlaceholder} onChange={(text) => setBackup({ text })} /> : null}
          {clipKind === "file" ? <SlatePicture client={client} value={clip === "file" ? "" : clip} onChange={(id) => setBackup({ clip: id || "file" })} /> : null}
          {b.quality.mode !== "encode" && (b.backup.source.id || clip) ? <p className="text-xs text-[var(--muted)]">{F.backupCopy}</p> : null}
        </>
      ) : null}

      {part === "schedule" ? (
        <div className="flex flex-col gap-3">
          <p className="text-sm text-[var(--muted)]">{fmt(F.scheduleHelp, { time: serverTime(overview) })}</p>
          {(b.schedule ?? []).map((s, i) => (
            <SlotFields key={i} slot={s} n={i + 1} onChange={(next) => set({ schedule: b.schedule!.map((x, j) => (j === i ? next : x)) })}
              onRemove={() => set({ schedule: b.schedule!.filter((_, j) => j !== i) })} />
          ))}
          <Button variant="secondary" className="self-start" onPress={() => set({ schedule: [...(b.schedule ?? []), { days: [1, 2, 3, 4, 5], from: "18:00", to: "19:00" }] })}>
            <Plus size={16} aria-hidden /> {F.addSlot}
          </Button>
        </div>
      ) : null}
    </div>
  );

  return (
    <ResponsiveOverlay state={state} size="xl" title={one ? F.tabs[one] : broadcast ? F.editTitle : F.addTitle} footer={(
      <>
        {short ? <Button variant="ghost" className="mr-auto" onPress={() => setShort(false)} data-testid="restream-more"><SlidersHorizontal size={15} aria-hidden /> {F.more}</Button> : null}
        <Button variant="primary" onPress={() => void save()} isPending={saving} data-testid="restream-save">{X.save}</Button>
      </>
    )}>
      <div className="flex flex-col gap-5" data-testid="restream-form">
        {short ? <>{show("source")}<section className="flex flex-col gap-2 border-t border-[var(--border)] pt-4"><h3 className="text-sm font-semibold">{F.tabs.targets}</h3>{show("targets")}</section></> : one ? show(one) : <FormTabs label={F.label} selected={part} onSelect={(p) => setPart(p as Part)}
          tabs={PARTS.map((p) => ({ id: p, label: F.tabs[p], content: p === part ? show(p) : null, count: p === "targets" && b.targets.length ? b.targets.length : undefined, invalid: tried && Boolean(bad[p]) }))} />}
        <p className="border-t border-[var(--border)] pt-3 text-xs text-[var(--muted)]">{X.rights}</p>
      </div>
      {dest !== undefined ? <DestinationForm api={api} overview={overview} destination={dest} onClose={() => setDest(undefined)}
        onSaved={(d) => { if (!dest) set({ targets: [...b.targets, { id: d.id }] }); onDestinations(); }} /> : null}
    </ResponsiveOverlay>
  );
}

export function WordsFields({ title, description, placeholder, onChange }: {
  title: string; description: string; placeholder: string; onChange: (p: { title?: string; description?: string }) => void;
}) {
  return (
    <>
      <TextField value={title} onChange={(v) => onChange({ title: v })}>
        <span className="flex items-baseline justify-between gap-2"><Label>{X.room.titleLabel}</Label><Chip size="sm" variant="soft">{[...title].length}/100</Chip></span>
        <Input fullWidth maxLength={100} placeholder={placeholder} data-testid="restream-title" />
      </TextField>
      <TextField value={description} onChange={(v) => onChange({ description: v })}>
        <Label>{X.room.descriptionLabel}</Label>
        <TextArea fullWidth rows={5} maxLength={5000} data-testid="restream-description" />
      </TextField>
    </>
  );
}
