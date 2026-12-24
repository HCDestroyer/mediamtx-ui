import { useState } from "react";
import { Button, Input, Label, TextField, ToggleButton, toast } from "@heroui/react";
import { Save, Trash2 } from "lucide-react";
import { Choice } from "../components/Choice";
import { api, type RelayStation } from "./api";
import { B, errorText, fmt, usePoll } from "./common";
import { ConfirmRemove } from "./ConfirmRemove";
import { boothAuto } from "../i18n/es/boothAuto";

const R = boothAuto.relay;

/** `minutes` 0 or none is with no end; -1 is a time still to be written. */
type Relay = { url?: string; minutes?: number };

const PRESETS = ["0", "30", "60", "120"] as const;
const isAddress = (url?: string) => /^https?:\/\/\S+$/i.test((url ?? "").trim());

/** What another station's address needs to be taken: the booth says the rest when it connects. */
export const relayReady = (r: Relay) => isAddress(r.url) && (r.minutes ?? 0) >= 0 && (r.minutes ?? 0) <= 1440;

/** For how long, in words. */
export const relayTime = (minutes?: number) => (minutes ? fmt(R.min, { n: minutes }) : R.times[0]);

/** Another station: a saved one or its address, and for how long. */
export function RelayFields({ value, onChange }: { value: Relay; onChange: (r: Relay) => void }) {
  const minutes = value.minutes ?? 0;
  const [other, setOther] = useState(!PRESETS.some((p) => Number(p) === minutes));
  return (
    <div className="flex flex-col gap-4">
      <Stations url={value.url ?? ""} onUrl={(url) => onChange({ url })} />
      <div className="flex flex-col gap-2">
        <span className="text-xs font-semibold">{R.howLong}</span>
        <div className="flex flex-wrap items-center gap-2">
          <Choice value={other ? "other" : String(minutes)} aria-label={R.howLong} className="flex flex-wrap justify-start gap-2"
            onChange={(v: string) => { setOther(v === "other"); onChange({ minutes: v === "other" ? -1 : Number(v) }); }}>
            {PRESETS.map((p) => <ToggleButton key={p} id={p} data-testid={`booth-relay-time-${p}`}>{R.times[Number(p) as keyof typeof R.times]}</ToggleButton>)}
            <ToggleButton id="other" data-testid="booth-relay-time-other">{R.other}</ToggleButton>
          </Choice>
          {other ? (
            <TextField aria-label={R.minutes} value={minutes > 0 ? String(minutes) : ""} onChange={(v) => onChange({ minutes: Number(v.replace(/\D/g, "").slice(0, 4)) || -1 })} className="w-28">
              <Input inputMode="numeric" placeholder={R.minutes} data-testid="booth-relay-minutes" />
            </TextField>
          ) : null}
        </div>
        <span className="text-xs text-[var(--muted)]">{minutes === 0 && !other ? R.helpStay : R.helpTime}</span>
      </div>
    </div>
  );
}

/** The saved stations, and the address: a new one is given a name and saved, a saved one is changed or removed. */
function Stations({ url, onUrl }: { url: string; onUrl: (url: string) => void }) {
  const saved = usePoll(api.relays, 0);
  const all = saved.data ?? [];
  const [picked, setPicked] = useState<string | null>(null);
  const [name, setName] = useState<string | null>(null);
  const [removing, setRemoving] = useState<RelayStation | null>(null);
  const [busy, setBusy] = useState(false);
  const at = url.trim();
  // The one that was picked, also while its address is being changed; an event's comes only with its address.
  const station = all.find((s) => s.id === picked) ?? all.find((s) => s.url === at);
  const title = name ?? station?.name ?? "";
  const changed = !station || station.url !== at || station.name !== title.trim();
  const run = async (f: () => Promise<unknown>, done: string) => {
    setBusy(true);
    try {
      await f();
      toast.success(done);
      setName(null);
      saved.reload();
    } catch (e) {
      toast.danger(B.failed, { description: errorText(e) });
    }
    setBusy(false);
  };
  const pick = (id: string) => {
    const s = all.find((o) => o.id === id);
    setPicked(s?.id ?? null);
    setName(null);
    onUrl(s?.url ?? "");
  };
  return (
    <div className="flex flex-col gap-3">
      {all.length ? (
        <div className="flex flex-col gap-2">
          <span className="text-xs font-semibold">{R.saved}</span>
          <Choice value={station?.id ?? "new"} onChange={pick} aria-label={R.saved} className="flex flex-wrap justify-start gap-2">
            {all.map((s) => <ToggleButton key={s.id} id={s.id} className="h-auto min-h-9 max-w-full whitespace-normal break-words" data-testid="booth-relay-saved">{s.name}</ToggleButton>)}
            <ToggleButton id="new" data-testid="booth-relay-new">{R.another}</ToggleButton>
          </Choice>
        </div>
      ) : null}
      <TextField value={url} onChange={onUrl} className="min-w-0">
        <Label className="text-xs">{R.url}</Label>
        <Input inputMode="url" spellCheck={false} placeholder="https://radio.example/vivo" data-testid="booth-relay-url" />
      </TextField>
      <div className="flex flex-wrap items-end gap-2">
        <TextField value={title} onChange={setName} className="min-w-0 max-w-sm flex-1 basis-48">
          <Label className="text-xs">{R.name}</Label>
          <Input placeholder={R.namePlaceholder} data-testid="booth-relay-name" />
        </TextField>
        <Button variant="ghost" isPending={busy} isDisabled={!changed || !title.trim() || !isAddress(url)} data-testid="booth-relay-save"
          onPress={() => void run(() => api.saveRelay({ id: station?.id ?? "", name: title.trim(), url: at }), R.savedOk)}>
          <Save size={14} aria-hidden />{station ? R.saveChanges : R.save}
        </Button>
        {station ? (
          <Button isIconOnly variant="ghost" aria-label={R.remove} onPress={() => setRemoving(station)} data-testid="booth-relay-remove"><Trash2 size={14} aria-hidden /></Button>
        ) : null}
      </div>
      <span className="text-xs text-[var(--muted)]">{R.help}</span>
      {removing ? (
        <ConfirmRemove title={R.removeTitle} text={fmt(R.removeText, { name: removing.name })} action={R.remove}
          onConfirm={() => void run(() => api.deleteRelay(removing.id), R.removed)} onClose={() => setRemoving(null)} />
      ) : null}
    </div>
  );
}

/** Puts another station on the air, now or when the song ends. */
export function RelayForm({ onDone }: { onDone: () => void }) {
  const [v, setV] = useState<Relay>({ minutes: 0 });
  const [busy, setBusy] = useState(false);
  const go = async (now: boolean) => {
    setBusy(true);
    try {
      await api.relay((v.url ?? "").trim(), v.minutes ?? 0, now);
      onDone();
    } catch (e) {
      toast.danger(B.failed, { description: errorText(e) });
      setBusy(false);
    }
  };
  return (
    <div className="flex flex-col gap-4 rounded-xl bg-[var(--surface-secondary)] p-3" data-testid="booth-relay">
      <span className="text-sm font-semibold">{R.title}</span>
      <RelayFields value={v} onChange={(p) => setV((x) => ({ ...x, ...p }))} />
      <div className="flex flex-wrap gap-2">
        <Button variant="primary" isPending={busy} isDisabled={!relayReady(v)} onPress={() => void go(false)} data-testid="booth-relay-after">{R.after}</Button>
        <Button variant="secondary" isDisabled={busy || !relayReady(v)} onPress={() => void go(true)} data-testid="booth-relay-now">{R.now}</Button>
        <Button variant="ghost" onPress={onDone}>{B.cancel}</Button>
      </div>
    </div>
  );
}
