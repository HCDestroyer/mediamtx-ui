import { useMemo } from "react";
import { Button, Card, Label, ListBox, ProgressBar, Select, toast } from "@heroui/react";
import { Mic, MicOff } from "lucide-react";
import { api, meterShare } from "./api";
import { B, engineError, errorText, usePoll } from "./common";
import { boothAuto } from "../i18n/es/boothAuto";

const M = boothAuto.mic;

/** The microphone over the automation: its input, open or closed, and its level. */
export function MicCard() {
  const mic = usePoll(api.mic, 200);
  const devices = usePoll(api.devices, 0);
  const st = mic.data;
  const options = useMemo(() => {
    const list = [{ id: "default", label: B.audio.defaultInput }];
    for (const d of devices.data?.devices ?? []) if (!d.loopback) list.push({ id: d.id, label: d.name });
    list.push({ id: "tone:1000", label: M.tone });
    if (st?.device && !list.some((o) => o.id === st.device)) list.push({ id: st.device, label: st.device });
    return list;
  }, [devices.data, st?.device]);
  const set = async (on: boolean, device?: string) => {
    try {
      await api.setMic(on, device);
      mic.reload();
    } catch (e) {
      toast.danger(B.failed, { description: errorText(e) });
    }
  };
  if (!st) return null;
  return (
    <Card>
      <Card.Header className="flex flex-row flex-wrap items-center gap-2">
        <Card.Title className="min-w-0 flex-1">{M.title}</Card.Title>
        {st.on ? <span className="rounded-lg bg-[var(--danger)] px-2 py-0.5 text-xs font-bold text-white">{M.on}</span> : null}
      </Card.Header>
      <Card.Content className="flex flex-col gap-3">
        <p className="text-sm text-[var(--muted)]">{M.help}</p>
        <div className="flex flex-wrap items-end gap-2">
          <Select placeholder={M.choosePlaceholder} selectedKey={st.device || null} onSelectionChange={(k) => k !== null && void set(st.on, String(k))} className="flex min-w-0 flex-1 basis-56 flex-col gap-1.5" data-testid="booth-mic-device">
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
        {st.on ? (
          <ProgressBar aria-label={M.title} value={meterShare(st.peak) * 100} className="w-full">
            <ProgressBar.Track><ProgressBar.Fill /></ProgressBar.Track>
          </ProgressBar>
        ) : null}
        {st.error ? <p className="break-words text-sm text-[var(--warning)]">{engineError(st.error)}</p> : null}
      </Card.Content>
    </Card>
  );
}
