import { useState } from "react";
import { Button, Input, Label, TextField, toast } from "@heroui/react";
import { api } from "./api";
import { B, errorText } from "./common";
import { boothAuto } from "../i18n/es/boothAuto";

const R = boothAuto.relay;

type Relay = { url?: string; minutes?: number };

/** What another station's address needs to be taken: the booth says the rest when it connects. */
export const relayReady = (r: Relay) => /^https?:\/\/\S+$/i.test((r.url ?? "").trim()) && (r.minutes ?? 0) >= 1 && (r.minutes ?? 0) <= 1440;

/** Another station's address and for how many minutes. */
export function RelayFields({ value, onChange }: { value: Relay; onChange: (r: Relay) => void }) {
  return (
    <div className="flex flex-col gap-1">
      <div className="flex flex-wrap gap-3">
        <TextField value={value.url ?? ""} onChange={(url) => onChange({ url })} className="min-w-0 flex-1 basis-56">
          <Label className="text-xs">{R.url}</Label>
          <Input inputMode="url" spellCheck={false} placeholder="https://radio.example/vivo" data-testid="booth-relay-url" />
        </TextField>
        <TextField value={value.minutes ? String(value.minutes) : ""} onChange={(v) => onChange({ minutes: Number(v.replace(/\D/g, "").slice(0, 4)) || undefined })} className="w-28">
          <Label className="text-xs">{R.minutes}</Label>
          <Input inputMode="numeric" data-testid="booth-relay-minutes" />
        </TextField>
      </div>
      <span className="text-xs text-[var(--muted)]">{R.help}</span>
    </div>
  );
}

/** Puts another station on the air for a while, now or when the song ends. */
export function RelayForm({ onDone }: { onDone: () => void }) {
  const [v, setV] = useState<Relay>({ minutes: 60 });
  const [busy, setBusy] = useState(false);
  const go = async (now: boolean) => {
    setBusy(true);
    try {
      await api.relay((v.url ?? "").trim(), v.minutes ?? 0, now);
      onDone();
    } catch (e) {
      toast.danger(B.failed, { description: errorText(e) });
    } finally {
      setBusy(false);
    }
  };
  return (
    <div className="flex flex-col gap-3 rounded-xl bg-[var(--surface-secondary)] p-3" data-testid="booth-relay">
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
