import { useState } from "react";
import { Button, Card, Chip, Input, Label, ListBox, Select, TextField, ToggleButton, ToggleButtonGroup, toast } from "@heroui/react";
import { FolderOpen, Pencil, Plus, Trash2 } from "lucide-react";
import { api, type AutoMode, type BoothEvent, type EventAction } from "./api";
import { B, errorText, fmt, usePoll } from "./common";
import { Choice } from "../components/Choice";
import { SwitchField } from "../components/SwitchField";
import { boothAuto } from "../i18n/es/boothAuto";

const E = boothAuto.events;
const ACTIONS: EventAction[] = ["play", "playlist", "time", "start", "stop", "mode"];

const hhmm = (iso: string) => new Date(iso).toLocaleTimeString("es", { hour: "2-digit", minute: "2-digit" });

/** The timed events: what the automation does by itself at a time of the day. */
export function EventsPage() {
  const ev = usePoll(api.events, 5000);
  const [editing, setEditing] = useState<{ at: number; e: BoothEvent } | null>(null);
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
    return x && e ? { ...x, name: e.name || E.actions[e.action] } : x;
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
        <EventForm event={editing.e} onCancel={() => setEditing(null)}
          onSave={(e) => save(editing.at < 0 ? [...list, e] : list.map((x, i) => (i === editing.at ? e : x)))} />
      ) : (
        <div>
          <Button variant="primary" onPress={() => setEditing({ at: -1, e: { id: "", time: "10:00", action: "play" } })} data-testid="booth-events-add">
            <Plus size={14} aria-hidden />{E.add}
          </Button>
        </div>
      )}
      <Card>
        <Card.Content>
          {sorted.length === 0 ? <p className="text-sm text-[var(--muted)]">{E.none}</p> : (
            <ul className="flex flex-col divide-y divide-[var(--border)]" data-testid="booth-events">
              {sorted.map(({ e, i }) => (
                <li key={e.id || i} className="flex flex-wrap items-center gap-x-3 gap-y-1 py-2">
                  <span className="w-14 shrink-0 text-lg font-bold tabular-nums">{e.time}</span>
                  <span className="flex min-w-0 flex-1 basis-48 flex-col">
                    <span className="break-words text-sm font-semibold">{e.name || E.actions[e.action]}</span>
                    <span className="break-all text-xs text-[var(--muted)]">
                      {days(e.days)} · {E.actions[e.action]}{e.mode ? ` (${boothAuto.auto.modes[e.mode]})` : ""}{e.path ? ` · ${e.path}` : ""}
                    </span>
                  </span>
                  <span className="flex shrink-0 flex-wrap items-center gap-1">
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
      </Card>
    </div>
  );
}

function days(d?: number[]): string {
  return !d || d.length === 0 || d.length === 7 ? E.everyDay : d.map((n) => E.dayNames[n]).join(", ");
}

function EventForm({ event, onSave, onCancel }: { event: BoothEvent; onSave: (e: BoothEvent) => Promise<boolean>; onCancel: () => void }) {
  const [e, setE] = useState<BoothEvent>(event);
  const [busy, setBusy] = useState(false);
  const set = (p: Partial<BoothEvent>) => setE((x) => ({ ...x, ...p }));
  const needsPath = e.action === "play" || e.action === "playlist" || e.action === "time";
  const browse = async () => {
    const chosen = e.action === "time" ? await window.cabinaPickFolder?.() : await window.cabinaPickAudio?.(e.path ?? "");
    if (chosen) set({ path: chosen });
  };
  const canBrowse = e.action === "time" ? !!window.cabinaPickFolder : !!window.cabinaPickAudio;
  const submit = async () => {
    setBusy(true);
    const clean: BoothEvent = { ...e, path: needsPath ? e.path : undefined, mode: e.action === "mode" ? e.mode ?? "auto" : undefined };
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
        <div className="flex flex-col gap-2">
          <span className="text-xs font-semibold">{E.days}</span>
          <ToggleButtonGroup selectionMode="multiple" aria-label={E.days} className="flex flex-wrap gap-2"
            selectedKeys={(e.days ?? []).map(String)} onSelectionChange={(keys) => set({ days: [...keys].map(Number).sort() })}>
            {E.dayNames.map((d, i) => <ToggleButton key={i} id={String(i)}>{d}</ToggleButton>)}
          </ToggleButtonGroup>
          {!e.days?.length ? <span className="text-xs text-[var(--muted)]">{E.everyDay}</span> : null}
        </div>
        <Select selectedKey={e.action} onSelectionChange={(k) => k !== null && set({ action: String(k) as EventAction })} className="flex max-w-xl flex-col gap-1.5" data-testid="booth-event-action">
          <Label>{E.action}</Label>
          <Select.Trigger><Select.Value /><Select.Indicator /></Select.Trigger>
          <Select.Popover>
            <ListBox>{ACTIONS.map((a) => <ListBox.Item key={a} id={a} textValue={E.actions[a]}>{E.actions[a]}</ListBox.Item>)}</ListBox>
          </Select.Popover>
        </Select>
        {needsPath ? (
          <div className="flex flex-col gap-1">
            <div className="flex flex-wrap items-end gap-2">
              <TextField value={e.path ?? ""} onChange={(v) => set({ path: v })} className="min-w-0 flex-1 basis-56">
                <Label className="text-xs">{E.path[e.action as "play" | "playlist" | "time"]}</Label>
                <Input spellCheck={false} data-testid="booth-event-path" />
              </TextField>
              {canBrowse ? <Button variant="secondary" onPress={() => void browse()}><FolderOpen size={14} aria-hidden />{boothAuto.carts.browse}</Button> : null}
            </div>
            {e.action === "time" ? <span className="text-xs text-[var(--muted)]">{E.timeHelp}</span> : null}
          </div>
        ) : null}
        {e.action === "mode" ? (
          <Choice value={e.mode ?? "auto"} onChange={(m: AutoMode) => set({ mode: m })} aria-label={E.action} className="flex flex-wrap gap-2">
            {(["auto", "assisted"] as const).map((m) => <ToggleButton key={m} id={m}>{boothAuto.auto.modes[m]}</ToggleButton>)}
          </Choice>
        ) : null}
        {needsPath ? <SwitchField label={E.cut} help={E.cutHelp} isSelected={!!e.cut} onChange={(v) => set({ cut: v })} /> : null}
        <SwitchField label={E.enabled} isSelected={!e.disabled} onChange={(v) => set({ disabled: !v })} />
        <div className="flex flex-wrap gap-2">
          <Button variant="primary" isPending={busy} onPress={() => void submit()} data-testid="booth-event-save">{E.save}</Button>
          <Button variant="ghost" onPress={onCancel}>{E.cancel}</Button>
        </div>
      </Card.Content>
    </Card>
  );
}
