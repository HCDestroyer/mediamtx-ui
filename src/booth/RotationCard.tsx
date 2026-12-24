import { useState } from "react";
import { Button, Card, Chip, Input, Label, ListBox, Select, TextField, ToggleButton, ToggleButtonGroup, toast } from "@heroui/react";
import { ArrowDown, ArrowUp, Pencil, Plus, Trash2, X } from "lucide-react";
import { api, type Clock } from "./api";
import { B, errorText, usePoll } from "./common";
import { IdentCard } from "./IdentCard";
import { TimeVoiceCard } from "./TimeVoiceCard";
import { moved } from "./lists";
import { boothAuto } from "../i18n/es/boothAuto";

const R = boothAuto.clocks;
const HOURS = Array.from({ length: 24 }, (_, h) => h);
const hh = (h: number) => String(h).padStart(2, "0");

/** Hours as ranges: 6, 7, 8, 12 → «06–08 h, 12 h». */
export function hoursText(hours?: number[]): string {
  if (!hours?.length) return R.allHours;
  const ranges: [number, number][] = [];
  for (const h of [...hours].sort((a, b) => a - b)) {
    const last = ranges[ranges.length - 1];
    if (last && h === last[1] + 1) last[1] = h;
    else ranges.push([h, h]);
  }
  const out = ranges.map(([a, b]) => (b > a ? `${hh(a)}–${hh(b)} h` : `${hh(a)} h`));
  return out.join(", ");
}

// A stable loader: usePoll loads again when its function changes.
const loadCategories = () => api.library("", 1);

/** The rotation clocks of the auto mode: which categories, in what order, at which hours. */
export function RotationCard() {
  const clocks = usePoll(api.clocks, 30000);
  const cats = usePoll(loadCategories, 0);
  const [editing, setEditing] = useState<Clock[] | null>(null);
  const list = clocks.data?.clocks ?? [];
  const categories = (cats.data?.categories ?? []).map((c) => c.name);
  return (
    <>
      <Card>
        <Card.Header className="flex flex-row flex-wrap items-center gap-2">
          <Card.Title className="min-w-0 flex-1">{R.title}</Card.Title>
          {!editing ? (
            <Button size="sm" variant="ghost" onPress={() => setEditing(list.map((c) => ({ ...c, slots: [...c.slots], hours: [...(c.hours ?? [])] })))} data-testid="booth-clocks-edit">
              <Pencil size={14} aria-hidden />{R.edit}
            </Button>
          ) : null}
        </Card.Header>
        <Card.Content className="flex flex-col gap-3">
          <p className="text-sm text-[var(--muted)]">{R.help}</p>
          {editing ? (
            <ClocksEditor initial={editing} categories={categories} onDone={() => { setEditing(null); clocks.reload(); }} />
          ) : list.length === 0 ? <p className="text-sm">{R.none}</p> : (
            <ul className="flex flex-col gap-3" data-testid="booth-clocks">
              {list.map((c) => (
                <li key={c.id} className="flex flex-col gap-1">
                  <span className="flex flex-wrap items-center gap-2">
                    <span className="font-semibold">{c.name}</span>
                    {clocks.data?.now === c.id ? <Chip size="sm" color="success">{R.now}</Chip> : null}
                    <span className="text-xs text-[var(--muted)]">{hoursText(c.hours)}</span>
                  </span>
                  <span className="flex flex-wrap gap-1">
                    {c.slots.map((s, i) => <Chip key={i} size="sm">{i + 1}. {s}</Chip>)}
                  </span>
                </li>
              ))}
            </ul>
          )}
        </Card.Content>
      </Card>
      <IdentCard categories={categories} />
      <TimeVoiceCard />
    </>
  );
}

function ClocksEditor({ initial, categories, onDone }: { initial: Clock[]; categories: string[]; onDone: () => void }) {
  const [list, setList] = useState<Clock[]>(initial);
  const [busy, setBusy] = useState(false);
  const set = (i: number, p: Partial<Clock>) => setList((l) => l.map((c, j) => (j === i ? { ...c, ...p } : c)));
  const save = async () => {
    setBusy(true);
    try {
      await api.saveClocks(list);
      toast.success(B.saved);
      onDone();
    } catch (e) {
      toast.danger(B.failed, { description: errorText(e) });
    } finally {
      setBusy(false);
    }
  };
  return (
    <div className="flex flex-col gap-4">
      {categories.length === 0 ? <p className="text-sm text-[var(--warning)]">{R.noCategories}</p> : null}
      {list.map((c, i) => (
        <div key={c.id || i} className="flex flex-col gap-3 rounded-xl bg-[var(--surface-secondary)] p-3">
          <div className="flex flex-wrap items-end gap-2">
            <TextField value={c.name} onChange={(v) => set(i, { name: v })} className="min-w-0 flex-1 basis-48">
              <Label className="text-xs">{R.name}</Label>
              <Input placeholder={R.namePlaceholder} data-testid={`booth-clock-name-${i}`} />
            </TextField>
            <Button variant="ghost" onPress={() => setList((l) => l.filter((_, j) => j !== i))}><Trash2 size={14} aria-hidden />{R.remove}</Button>
          </div>
          <div className="flex flex-col gap-1.5">
            <span className="text-xs font-semibold">{R.hours}</span>
            <ToggleButtonGroup selectionMode="multiple" aria-label={R.hours} className="flex flex-wrap gap-1"
              selectedKeys={(c.hours ?? []).map(String)} onSelectionChange={(k) => set(i, { hours: [...k].map(Number).sort((a, b) => a - b) })}>
              {HOURS.map((h) => <ToggleButton key={h} id={String(h)} size="sm" className="min-w-11">{hh(h)}</ToggleButton>)}
            </ToggleButtonGroup>
            <span className="text-xs text-[var(--muted)]">{c.hours?.length ? hoursText(c.hours) : R.hoursHelp}</span>
          </div>
          <div className="flex flex-col gap-1.5">
            <span className="text-xs font-semibold">{R.slots}</span>
            <ol className="flex flex-col gap-1">
              {c.slots.map((s, k) => (
                <li key={k} className="flex flex-wrap items-center gap-2">
                  <span className="w-6 text-right text-xs tabular-nums text-[var(--muted)]">{k + 1}</span>
                  <span className="min-w-0 flex-1 break-words text-sm">{s}</span>
                  <Button isIconOnly size="sm" variant="ghost" aria-label={R.up} isDisabled={k === 0}
                    onPress={() => set(i, { slots: moved(c.slots, k, k - 1) })}><ArrowUp size={14} aria-hidden /></Button>
                  <Button isIconOnly size="sm" variant="ghost" aria-label={R.down} isDisabled={k === c.slots.length - 1}
                    onPress={() => set(i, { slots: moved(c.slots, k, k + 1) })}><ArrowDown size={14} aria-hidden /></Button>
                  <Button isIconOnly size="sm" variant="ghost" aria-label={R.removeSlot}
                    onPress={() => set(i, { slots: c.slots.filter((_, j) => j !== k) })}><X size={14} aria-hidden /></Button>
                </li>
              ))}
            </ol>
            {categories.length ? (
              <Select selectedKey={null} onSelectionChange={(k) => k !== null && set(i, { slots: [...c.slots, String(k)] })}
                className="flex max-w-xs flex-col gap-1" aria-label={R.addSlot} placeholder={R.addSlot} data-testid={`booth-clock-add-${i}`}>
                <Select.Trigger><Select.Value /><Select.Indicator /></Select.Trigger>
                <Select.Popover>
                  <ListBox>{categories.map((n) => <ListBox.Item key={n} id={n} textValue={n}>{n}</ListBox.Item>)}</ListBox>
                </Select.Popover>
              </Select>
            ) : null}
          </div>
        </div>
      ))}
      <div className="flex flex-wrap gap-2">
        <Button variant="ghost" onPress={() => setList((l) => [...l, { id: "", name: "", hours: [], slots: [] }])} data-testid="booth-clocks-add">
          <Plus size={14} aria-hidden />{R.add}
        </Button>
        <Button variant="primary" isPending={busy} onPress={() => void save()} data-testid="booth-clocks-save">{R.save}</Button>
        <Button variant="ghost" onPress={onDone}>{R.cancel}</Button>
      </div>
    </div>
  );
}
