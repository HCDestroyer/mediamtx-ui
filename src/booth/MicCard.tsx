import { useMemo } from "react";
import { Button, Card, Label, ListBox, Select, toast } from "@heroui/react";
import { Headphones, Mic, MicOff, Volume2, VolumeX } from "lucide-react";
import { api, type MicLevels as Levels } from "./api";
import { B, engineError, errorText, useOnPhone, usePoll } from "./common";
import { Meters } from "./Meters";
import { MicLevels, useLevelSender } from "./MicLevels";
import { boothAuto } from "../i18n/es/boothAuto";

const M = boothAuto.mic;

/** The microphone over the automation: its input, tried or on the air, its levels, and the announcer's own listening. */
export function MicCard() {
  const mic = usePoll(api.mic, 200);
  const devices = usePoll(api.devices, 0);
  const phone = useOnPhone();
  const st = mic.data;
  const options = useMemo(() => {
    const list = [{ id: "default", label: B.audio.defaultInput }];
    for (const d of devices.data?.devices ?? []) if (!d.loopback) list.push({ id: d.id, label: d.name });
    list.push({ id: "tone:1000", label: M.tone });
    if (st?.device && !list.some((o) => o.id === st.device)) list.push({ id: st.device, label: st.device });
    return list;
  }, [devices.data, st?.device]);
  // The headphones are this computer's: not a phone's, nor a booth's in the cloud.
  const outputs = useMemo(() => {
    if (phone || !devices.data?.supported) return null;
    return [{ id: "default", label: boothAuto.monitor.defaultDevice }, ...(devices.data.devices ?? []).filter((d) => d.loopback).map((d) => ({ id: d.id, label: d.name }))];
  }, [devices.data, phone]);
  const run = async (f: () => Promise<unknown>) => {
    try {
      await f();
      mic.reload();
    } catch (e) {
      toast.danger(B.failed, { description: errorText(e) });
    }
  };
  const set = (on: boolean, device?: string, test = false) => run(() => api.setMic(on, device, test));
  const setLevels = useLevelSender((l: Partial<Levels>) => run(() => api.micLevels(l)));
  if (!st) return null;
  const open = st.on || !!st.test;
  return (
    <Card>
      <Card.Header className="flex flex-row flex-wrap items-center gap-2">
        <Card.Title className="min-w-0 flex-1">{M.title}</Card.Title>
        {st.on ? <span className={`rounded-lg px-2 py-0.5 text-xs font-bold ${st.muted ? "bg-[var(--surface-secondary)]" : "bg-[var(--danger)] text-white"}`} data-testid="booth-mic-state">{st.muted ? M.muted : M.on}</span>
          : st.test ? <span className="rounded-lg bg-[var(--surface-secondary)] px-2 py-0.5 text-xs font-bold" data-testid="booth-mic-state">{M.testing}</span> : null}
      </Card.Header>
      <Card.Content className="flex flex-col gap-3">
        <p className="text-sm text-[var(--muted)]">{M.help}</p>
        <div className="flex flex-wrap items-end gap-2">
          <Select placeholder={M.choosePlaceholder} selectedKey={st.device || null} onSelectionChange={(k) => k !== null && void set(st.on, String(k), !!st.test)} className="flex min-w-0 flex-1 basis-56 flex-col gap-1.5" data-testid="booth-mic-device">
            <Label>{M.device}</Label>
            <Select.Trigger><Select.Value /><Select.Indicator /></Select.Trigger>
            <Select.Popover>
              <ListBox>{options.map((o) => <ListBox.Item key={o.id} id={o.id} textValue={o.label}>{o.label}</ListBox.Item>)}</ListBox>
            </Select.Popover>
          </Select>
          <Button variant={st.on ? "danger" : "primary"} isDisabled={!st.device} onPress={() => void set(!st.on)} data-testid="booth-mic-toggle">
            {st.on ? <MicOff size={16} aria-hidden /> : <Mic size={16} aria-hidden />}{st.on ? M.close : M.open}
          </Button>
        </div>
        {!st.device ? <p className="text-xs text-[var(--muted)]">{M.choose}</p> : null}
        <div className="flex flex-wrap gap-2">
          {st.on ? (
            <Button size="sm" variant="secondary" onPress={() => void run(() => api.muteMic(!st.muted))} data-testid="booth-mic-mute">
              {st.muted ? <Volume2 size={14} aria-hidden /> : <VolumeX size={14} aria-hidden />}{st.muted ? M.unmute : M.mute}
            </Button>
          ) : (
            <Button size="sm" variant="secondary" isDisabled={!st.device} onPress={() => void set(!st.test, undefined, !st.test)} data-testid="booth-mic-test">
              <Headphones size={14} aria-hidden />{st.test ? M.testOff : M.test}
            </Button>
          )}
        </div>
        {st.test ? <p className="text-xs text-[var(--muted)]">{M.testHelp}</p> : null}
        {open ? (
          <>
            <Meters levels={[{ peak: st.peak, rms: st.peak }]} clip={false} />
            {st.clip ? <p role="status" className="text-xs font-bold text-[var(--danger)]" data-testid="booth-mic-clip">{M.clip}</p> : null}
          </>
        ) : null}
        {st.error ? <p className="break-words text-sm text-[var(--warning)]">{engineError(st.error)}</p> : null}
        <MicLevels st={st} outputs={outputs} onSet={setLevels} />
      </Card.Content>
    </Card>
  );
}
