import { useState } from "react";
import { Button, Card, Chip, Input, Label, ListBox, Select, TextField, ToggleButton, ToggleButtonGroup, toast } from "@heroui/react";
import { Pencil, Plus, Trash2 } from "lucide-react";
import { api, type AutoMode, type BoothEvent, type EventAction, type SavedList } from "./api";
import { B, errorText, fmt, usePoll } from "./common";
import { RelayFields, relayReady, relayTime } from "./RelayForm";
import { PathField } from "./PathField";
import { Choice } from "../components/Choice";
import { SwitchField } from "../components/SwitchField";
import { boothAuto } from "../i18n/es/boothAuto";

const E = boothAuto.events;
const ACTIONS: EventAction[] = ["play", "playlist", "relay", "time", "start", "stop", "mode"];

const REPEATS = [0, 60, 30, 15] as const;
const repeatName = (n?: number) => E.repeats[(n ?? 0) as (typeof REPEATS)[number]];

const hhmm = (iso: string) => new Date(iso).toLocaleTimeString("es", { hour: "2-digit", minute: "2-digit" });

/** The timed events: what the automation does by itself at a time of the day. */
export function EventsPage() {
  const ev = usePoll(api.events, 5000);
  const [editing, setEditing] = useState<{ at: number; e: BoothEvent } | null>(null);
  const saved = usePoll(api.lists, 0);
  const listName = (id?: string) => saved.data?.lists.find((l) => l.id === id)?.name ?? "";
  const list = [...(ev.data?.events ?? [])];
  const save = async (events: BoothEvent[]) => {
    try {
      await api.saveEvents(events);
      toast.success(B.saved);
      setEditing(null);
      ev.reload();
      return true;
    } catch (e) {
      toast.danger(B.failed, { description: errorText(e) });
      return false;
    }
  };
  // The service names an unnamed event by its action's code: show the action in words instead.
  const named = <T extends { id: string; name: string }>(x?: T): T | undefined => {
    const e = x && list.find((y) => y.id === x.id);
    return x && e ? { ...x, name: e.name || listName(e.list) || E.actions[e.action] } : x;
  };
  const next = named(ev.data?.next);
  const last = named(ev.data?.last);
  const sorted = list.map((e, i) => ({ e, i })).sort((a, b) => a.e.time.localeCompare(b.e.time));
  return (
    <div className="flex flex-col gap-4">
      <header>
        <h1 className="text-2xl font-black">{E.title}</h1>
        <p className="text-sm text-[var(--muted)]">{E.help}</p>
      </header>
      {next || last ? (
        <div className="flex flex-col gap-1 text-sm">
          {next ? (
            <span className="font-semibold" data-testid="booth-events-next">
              {new Date(next.at).toDateString() === new Date().toDateString()
                ? fmt(E.next, { name: next.name, time: hhmm(next.at) })
                : fmt(E.nextDay, { name: next.name, time: hhmm(next.at), day: E.dayNames[new Date(next.at).getDay()] ?? "" })}
            </span>
          ) : null}
          {last ? (
            <span className={last.error ? "text-[var(--warning)]" : "text-[var(--muted)]"}>
              {last.error ? fmt(E.lastFailed, { name: last.name, time: hhmm(last.at), error: last.error }) : fmt(E.last, { name: last.name, time: hhmm(last.at) })}
            </span>
          ) : null}
        </div>
      ) : null}
      {editing ? (
        <EventForm event={editing.e} lists={saved.data?.lists ?? []} onCancel={() => setEditing(null)}
          onSave={(e) => save(editing.at < 0 ? [...list, e] : list.map((x, i) => (i === editing.at ? e : x)))} />
      ) : (
        <div>
          <Button variant="primary" onPress={() => setEditing({ at: -1, e: { id: "", time: "10:00", action: "play" } })} data-testid="booth-events-add">
            <Plus size={14} aria-hidden />{E.add}
          </Button>
        </div>
      )}
      {editing ? null : <Card>
        <Card.Content>
          {sorted.length === 0 ? <p className="text-sm text-[var(--muted)]">{E.none}</p> : (
            <ul className="flex flex-col divide-y divide-[var(--border)]" data-testid="booth-events">
              {sorted.map(({ e, i }) => (
                <li key={e.id || i} className="flex flex-wrap items-center gap-x-3 gap-y-1 py-2">
                  <span className="w-14 shrink-0 text-lg font-bold tabular-nums">{e.time}</span>
                  <span className="flex min-w-0 flex-1 basis-48 flex-col">
                    <span className="break-words text-sm font-semibold">{e.name || listName(e.list) || E.actions[e.action]}</span>
                    <span className="break-all text-xs text-[var(--muted)]">
                      {e.every ? `${repeatName(e.every)} · ` : ""}{days(e.days)} · {E.actions[e.action]}{e.mode ? ` (${boothAuto.auto.modes[e.mode]})` : ""}{e.list ? ` · ${listName(e.list)}` : e.path ? ` · ${e.path}` : e.url ? ` · ${e.url} · ${relayTime(e.minutes)}` : ""}
                    </span>
                  </span>
                  <span className="flex shrink-0 flex-wrap items-center gap-1">
                    {e.over ? <Chip size="sm">{E.over}</Chip> : null}
                    {e.cut ? <Chip size="sm" color="warning">{E.cut}</Chip> : null}
                    {e.disabled ? <Chip size="sm">{B.state.disabled}</Chip> : null}
                    <Button isIconOnly size="sm" variant="ghost" aria-label={E.edit} onPress={() => setEditing({ at: i, e: { ...e } })}><Pencil size={14} aria-hidden /></Button>
                    <Button isIconOnly size="sm" variant="ghost" aria-label={E.remove} onPress={() => void save(list.filter((_, j) => j !== i))}><Trash2 size={14} aria-hidden /></Button>
                  </span>
                </li>
              ))}
            </ul>
          )}
        </Card.Content>
      </Card>}
    </div>
  );
}

function days(d?: number[]): string {
  return !d || d.length === 0 || d.length === 7 ? E.everyDay : d.map((n) => E.dayNames[n]).join(", ");
}

function EventForm({ event, lists, onSave, onCancel }: { event: BoothEvent; lists: SavedList[]; onSave: (e: BoothEvent) => Promise<boolean>; onCancel: () => void }) {
  const [e, setE] = useState<BoothEvent>(event);
  const [busy, setBusy] = useState(false);
  const set = (p: Partial<BoothEvent>) => setE((x) => ({ ...x, ...p }));
  const needsPath = e.action === "play" || e.action === "playlist" || e.action === "time";
  const [fromFile, setFromFile] = useState(event.action === "playlist" && !!event.path);
  const usesList = e.action === "playlist" && !fromFile;
  const [ownVoice, setOwnVoice] = useState(event.action === "time" && !!event.path);
  const says = e.action === "time";
  const relays = e.action === "relay";
  const noPath = usesList || (says && !ownVoice);
  // Saying the time is usually every hour and over the music: what a new one starts with.
  const setAction = (action: EventAction) =>
    set(action === "time" && !event.id && !says ? { action, path: "", every: 60, over: true, time: e.time.replace(/:.*/, ":00") } : { action, minutes: action === "relay" ? e.minutes ?? 60 : e.minutes });
  const submit = async () => {
    setBusy(true);
    const clean: BoothEvent = { ...e, path: needsPath && !noPath ? e.path : undefined, over: says && e.over, cut: e.cut && !(says && e.over), url: relays ? e.url?.trim() : undefined, minutes: relays ? e.minutes : undefined, list: usesList ? e.list : undefined, mode: e.action === "mode" ? e.mode ?? "auto" : undefined };
    await onSave(clean);
    setBusy(false);
  };
  return (
    <Card>
      <Card.Content className="flex flex-col gap-4">
        <div className="flex flex-wrap gap-3">
          <TextField value={e.name ?? ""} onChange={(v) => set({ name: v })} className="min-w-0 flex-1 basis-56">
            <Label className="text-xs">{E.name}</Label>
            <Input placeholder={E.namePlaceholder} />
          </TextField>
          <TextField value={e.time} onChange={(v) => set({ time: v.replace(/[^\d:]/g, "").slice(0, 5) })} className="w-32">
            <Label className="text-xs">{E.time}</Label>
            <Input inputMode="numeric" placeholder="10:00" data-testid="booth-event-time" />
          </TextField>
        </div>
        <Select selectedKey={String(e.every ?? 0)} onSelectionChange={(k) => k !== null && set({ every: Number(k) || undefined })} className="flex max-w-xs flex-col gap-1.5" data-testid="booth-event-every">
          <Label className="text-xs">{E.repeat}</Label>
          <Select.Trigger><Select.Value /><Select.Indicator /></Select.Trigger>
          <Select.Popover>
            <ListBox>{REPEATS.map((n) => <ListBox.Item key={n} id={String(n)} textValue={E.repeats[n]}>{E.repeats[n]}</ListBox.Item>)}</ListBox>
          </Select.Popover>
        </Select>
        <div className="flex flex-col gap-2">
          <span className="text-xs font-semibold">{E.days}</span>
          <ToggleButtonGroup selectionMode="multiple" aria-label={E.days} className="flex flex-wrap gap-2"
            selectedKeys={(e.days ?? []).map(String)} onSelectionChange={(keys) => set({ days: [...keys].map(Number).sort() })}>
            {E.dayNames.map((d, i) => <ToggleButton key={i} id={String(i)}>{d}</ToggleButton>)}
          </ToggleButtonGroup>
          {!e.days?.length ? <span className="text-xs text-[var(--muted)]">{E.everyDay}</span> : null}
        </div>
        <Select selectedKey={e.action} onSelectionChange={(k) => k !== null && setAction(String(k) as EventAction)} className="flex max-w-xl flex-col gap-1.5" data-testid="booth-event-action">
          <Label>{E.action}</Label>
          <Select.Trigger><Select.Value /><Select.Indicator /></Select.Trigger>
          <Select.Popover>
            <ListBox>{ACTIONS.map((a) => <ListBox.Item key={a} id={a} textValue={E.actions[a]}>{E.actions[a]}</ListBox.Item>)}</ListBox>
          </Select.Popover>
        </Select>
        {needsPath ? (
          <div className="flex flex-col gap-1">
            {e.action === "playlist" ? (
              <Choice value={fromFile ? "file" : "saved"} onChange={(v: "saved" | "file") => setFromFile(v === "file")} aria-label={E.list} className="mb-2 flex flex-wrap gap-2">
                {(["saved", "file"] as const).map((v) => <ToggleButton key={v} id={v}>{E.listFrom[v]}</ToggleButton>)}
              </Choice>
            ) : null}
            {says ? (
              <Choice value={ownVoice ? "own" : "nodo"} onChange={(v: "nodo" | "own") => setOwnVoice(v === "own")} aria-label={E.voice} className="mb-2 flex flex-wrap gap-2">
                {(["nodo", "own"] as const).map((v) => <ToggleButton key={v} id={v} data-testid={`booth-event-voice-${v}`}>{E.voices[v]}</ToggleButton>)}
              </Choice>
            ) : null}
            {says && !ownVoice ? null : !usesList ? (
              <PathField label={E.path[e.action as "play" | "playlist" | "time"]} value={e.path ?? ""} onChange={(v) => set({ path: v })} folder={says} testId="booth-event-path" />
            ) : lists.length === 0 ? <p className="text-sm text-[var(--warning)]">{E.noLists}</p> : (
              <Select selectedKey={e.list ?? null} onSelectionChange={(k) => k !== null && set({ list: String(k) })} placeholder={E.chooseList} className="flex max-w-xl flex-col gap-1.5" data-testid="booth-event-list">
                <Label className="text-xs">{E.list}</Label>
                <Select.Trigger><Select.Value /><Select.Indicator /></Select.Trigger>
                <Select.Popover>
                  <ListBox>{lists.map((l) => <ListBox.Item key={l.id} id={l.id} textValue={l.name}>{l.name}</ListBox.Item>)}</ListBox>
                </Select.Popover>
              </Select>
            )}
            {says ? <span className="text-xs text-[var(--muted)]">{ownVoice ? E.timeHelp : E.voiceHelp}</span> : null}
          </div>
        ) : null}
        {relays ? <RelayFields value={e} onChange={set} /> : null}
        {e.action === "mode" ? (
          <Choice value={e.mode ?? "auto"} onChange={(m: AutoMode) => set({ mode: m })} aria-label={E.action} className="flex flex-wrap gap-2">
            {(["auto", "assisted"] as const).map((m) => <ToggleButton key={m} id={m}>{boothAuto.auto.modes[m]}</ToggleButton>)}
          </Choice>
        ) : null}
        {says ? <SwitchField label={E.over} help={E.overHelp} isSelected={!!e.over} onChange={(v) => set({ over: v })} /> : null}
        {(needsPath || relays) && !(says && e.over) ? <SwitchField label={E.cut} help={E.cutHelp} isSelected={!!e.cut} onChange={(v) => set({ cut: v })} /> : null}
        <SwitchField label={E.enabled} isSelected={!e.disabled} onChange={(v) => set({ disabled: !v })} />
        <div className="flex flex-wrap gap-2">
          <Button variant="primary" isPending={busy} isDisabled={(usesList && !e.list) || (says && ownVoice && !e.path) || (relays && !relayReady(e))} onPress={() => void submit()} data-testid="booth-event-save">{E.save}</Button>
          <Button variant="ghost" onPress={onCancel}>{E.cancel}</Button>
        </div>
      </Card.Content>
    </Card>
  );
}
