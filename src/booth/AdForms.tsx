import { useState } from "react";
import { Button, Card, Input, Label, ListBox, Select, TextField, ToggleButton, ToggleButtonGroup } from "@heroui/react";
import { ArrowDown, ArrowUp, X } from "lucide-react";
import type { AdBreak, AdSpot } from "./api";
import { Choice } from "../components/Choice";
import { SwitchField } from "../components/SwitchField";
import { PathField } from "./PathField";
import { fmt } from "./common";
import { moved, parseTimes } from "./lists";
import { boothAuto } from "../i18n/es/boothAuto";
import { boothLists } from "../i18n/es/boothLists";

const A = boothLists.ads;

type SpotProps = { value: AdSpot; advertisers: string[]; onSave: (s: AdSpot) => Promise<void>; onCancel: () => void };

export function SpotForm({ value, advertisers, onSave, onCancel }: SpotProps) {
  const T = A.spot;
  const [s, setS] = useState(value);
  const set = (p: Partial<AdSpot>) => setS((x) => ({ ...x, ...p }));
  // The names already used, to press instead of writing them again (and a little differently).
  const known = advertisers.filter((a) => a !== s.advertiser && a.toLowerCase().includes(s.advertiser.trim().toLowerCase())).slice(0, 6);
  return (
    <Card>
      <Card.Content className="flex flex-col gap-4">
        <div className="flex flex-col gap-2">
          <TextField value={s.advertiser} onChange={(v) => set({ advertiser: v })} className="max-w-xl">
            <Label className="text-xs">{T.advertiser}</Label>
            <Input placeholder={T.advertiserPlaceholder} data-testid="booth-spot-advertiser" />
          </TextField>
          {known.length ? (
            <div className="flex flex-wrap gap-1">
              {known.map((a) => <Button key={a} size="sm" variant="ghost" onPress={() => set({ advertiser: a })}>{a}</Button>)}
            </div>
          ) : null}
        </div>
        <PathField label={A.file} value={s.path} onChange={(v) => set({ path: v })} testId="booth-spot-path" />
        <TextField value={s.name} onChange={(v) => set({ name: v })} className="max-w-xl">
          <Label className="text-xs">{T.name}</Label>
          <Input placeholder={T.namePlaceholder} data-testid="booth-spot-name" />
        </TextField>
        <div className="flex flex-col gap-1">
          <div className="flex flex-wrap gap-3">
            <TextField type="date" value={s.from ?? ""} onChange={(v) => set({ from: v || undefined })} className="w-44"><Label className="text-xs">{T.from}</Label><Input data-testid="booth-spot-from" /></TextField>
            <TextField type="date" value={s.to ?? ""} onChange={(v) => set({ to: v || undefined })} className="w-44"><Label className="text-xs">{T.to}</Label><Input data-testid="booth-spot-to" /></TextField>
          </div>
          <span className="text-xs text-[var(--muted)]">{T.datesHelp}</span>
        </div>
        <SwitchField label={A.enabled} isSelected={!s.disabled} onChange={(v) => set({ disabled: !v })} />
        <Buttons ok={!!s.advertiser.trim() && !!s.path.trim()} onSave={() => onSave(s)} onCancel={onCancel} testId="booth-spot-save" />
      </Card.Content>
    </Card>
  );
}

type BreakProps = { value: AdBreak; spots: AdSpot[]; onSave: (b: AdBreak) => Promise<void>; onCancel: () => void };

export function BreakForm({ value, spots, onSave, onCancel }: BreakProps) {
  const T = A.break;
  const [b, setB] = useState(value);
  const [times, setTimes] = useState(value.times.join(" "));
  const set = (p: Partial<AdBreak>) => setB((x) => ({ ...x, ...p }));
  const read = parseTimes(times);
  const name = (id: string) => {
    const s = spots.find((x) => x.id === id);
    return s ? `${s.advertiser} · ${s.name}` : id;
  };
  return (
    <Card>
      <Card.Content className="flex flex-col gap-4">
        <TextField value={b.name} onChange={(v) => set({ name: v })} className="max-w-xl">
          <Label className="text-xs">{T.name}</Label>
          <Input placeholder={T.namePlaceholder} data-testid="booth-break-name" />
        </TextField>
        <div className="flex flex-col gap-1">
          <TextField value={times} onChange={setTimes} validationBehavior="aria" isInvalid={!!read.bad} className="max-w-xl">
            <Label className="text-xs">{T.times}</Label>
            <Input placeholder="08:00 08:30 09:00" data-testid="booth-break-times" />
          </TextField>
          <span className={`text-xs ${read.bad ? "text-[var(--danger)]" : "text-[var(--muted)]"}`}>{read.bad ? fmt(T.badTime, { time: read.bad }) : T.timesHelp}</span>
        </div>
        <div className="flex flex-col gap-2">
          <span className="text-xs font-semibold">{T.days}</span>
          <ToggleButtonGroup selectionMode="multiple" aria-label={T.days} className="flex flex-wrap gap-2"
            selectedKeys={(b.days ?? []).map(String)} onSelectionChange={(k) => set({ days: [...k].map(Number).sort() })}>
            {boothAuto.events.dayNames.map((d, i) => <ToggleButton key={i} id={String(i)}>{d}</ToggleButton>)}
          </ToggleButtonGroup>
          {!b.days?.length ? <span className="text-xs text-[var(--muted)]">{boothAuto.events.everyDay}</span> : null}
        </div>
        <div className="flex flex-col gap-1.5">
          <span className="text-xs font-semibold">{T.spots}</span>
          {b.spots.length === 0 ? <p className="text-sm text-[var(--muted)]">{T.noSpots}</p> : (
            <ol className="flex flex-col gap-1" data-testid="booth-break-spots">
              {b.spots.map((id, k) => (
                <li key={`${k}-${id}`} className="flex items-center gap-2">
                  <span className="w-6 shrink-0 text-right text-xs tabular-nums text-[var(--muted)]">{k + 1}</span>
                  <span className="min-w-0 flex-1 break-words text-sm">{name(id)}</span>
                  <span className="flex shrink-0 gap-1">
                    <Button isIconOnly size="sm" variant="ghost" aria-label={T.up} isDisabled={k === 0} onPress={() => set({ spots: moved(b.spots, k, k - 1) })}><ArrowUp size={14} aria-hidden /></Button>
                    <Button isIconOnly size="sm" variant="ghost" aria-label={T.down} isDisabled={k === b.spots.length - 1} onPress={() => set({ spots: moved(b.spots, k, k + 1) })}><ArrowDown size={14} aria-hidden /></Button>
                    <Button isIconOnly size="sm" variant="ghost" aria-label={T.takeOut} onPress={() => set({ spots: b.spots.filter((_, j) => j !== k) })}><X size={14} aria-hidden /></Button>
                  </span>
                </li>
              ))}
            </ol>
          )}
          {spots.length ? (
            <Select selectedKey={null} onSelectionChange={(k) => k !== null && set({ spots: [...b.spots, String(k)] })}
              className="flex max-w-xl flex-col gap-1" aria-label={T.addSpot} placeholder={T.addSpot} data-testid="booth-break-add-spot">
              <Select.Trigger><Select.Value /><Select.Indicator /></Select.Trigger>
              <Select.Popover>
                <ListBox>{spots.map((s) => <ListBox.Item key={s.id} id={s.id} textValue={name(s.id)}>{name(s.id)}</ListBox.Item>)}</ListBox>
              </Select.Popover>
            </Select>
          ) : <p className="text-xs text-[var(--warning)]">{T.firstSpot}</p>}
        </div>
        <div className="flex flex-col gap-2">
          <span className="text-xs font-semibold">{T.max}</span>
          <div className="flex flex-wrap items-end gap-3">
            <Choice value={b.max ? "some" : "all"} onChange={(m: "all" | "some") => set({ max: m === "all" ? 0 : b.max || 2 })} aria-label={T.max} className="flex flex-wrap gap-2">
              <ToggleButton id="all">{T.all}</ToggleButton>
              <ToggleButton id="some" data-testid="booth-break-turns">{T.some}</ToggleButton>
            </Choice>
            {b.max ? (
              <TextField value={String(b.max)} onChange={(v) => set({ max: Math.max(1, Number(v.replace(/\D/g, "").slice(0, 2)) || 1) })} className="w-36">
                <Label className="text-xs">{T.maxCount}</Label>
                <Input inputMode="numeric" />
              </TextField>
            ) : null}
          </div>
          {b.max ? <span className="text-xs text-[var(--muted)]">{T.maxHelp}</span> : null}
        </div>
        <PathField label={T.open} value={b.open ?? ""} onChange={(v) => set({ open: v })} />
        <PathField label={T.close} value={b.close ?? ""} onChange={(v) => set({ close: v })} />
        <SwitchField label={T.cut} help={T.cutHelp} isSelected={!!b.cut} onChange={(v) => set({ cut: v })} />
        <SwitchField label={A.enabled} isSelected={!b.disabled} onChange={(v) => set({ disabled: !v })} />
        <Buttons ok={!read.bad && !!b.name.trim()} onSave={() => onSave({ ...b, times: read.times })} onCancel={onCancel} testId="booth-break-save" />
      </Card.Content>
    </Card>
  );
}

function Buttons({ ok, onSave, onCancel, testId }: { ok: boolean; onSave: () => Promise<void>; onCancel: () => void; testId: string }) {
  const [busy, setBusy] = useState(false);
  return (
    <div className="flex flex-wrap gap-2">
      <Button variant="primary" isDisabled={!ok} isPending={busy} onPress={() => { setBusy(true); void onSave().finally(() => setBusy(false)); }} data-testid={testId}>{A.save}</Button>
      <Button variant="ghost" onPress={onCancel}>{A.cancel}</Button>
    </div>
  );
}
