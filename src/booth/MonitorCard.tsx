import { useMemo } from "react";
import { Card, Label, ListBox, Select, toast } from "@heroui/react";
import { Headphones } from "lucide-react";
import { api, type MonitorSettings } from "./api";
import { B, engineError, errorText, fmt, usePoll } from "./common";
import { SwitchField } from "../components/SwitchField";
import { boothAuto } from "../i18n/es/boothAuto";

const M = boothAuto.monitor;

/** The monitor: the air on this computer's speakers or headphones. */
export function MonitorCard() {
  const mon = usePoll(api.monitor, 1000);
  const devices = usePoll(api.devices, 0);
  const st = mon.data;
  const options = useMemo(() => {
    const list = [{ id: "default", label: M.defaultDevice }];
    for (const d of devices.data?.devices ?? []) if (d.loopback) list.push({ id: d.id, label: d.name });
    return list;
  }, [devices.data]);
  const set = async (p: Partial<MonitorSettings>) => {
    if (!st) return;
    try {
      await api.setMonitor({ on: st.on, device: st.device, keepOnMic: st.keepOnMic, ...p });
      mon.reload();
    } catch (e) {
      toast.danger(B.failed, { description: errorText(e) });
    }
  };
  if (!st) return null;
  const unsupported = devices.data && !devices.data.supported;
  return (
    <Card>
      <Card.Header className="flex flex-row items-center gap-2">
        <Headphones size={16} aria-hidden className="text-[var(--muted)]" />
        <Card.Title>{M.title}</Card.Title>
      </Card.Header>
      <Card.Content className="flex flex-col gap-3">
        <p className="text-sm text-[var(--muted)]">{M.help}</p>
        {unsupported ? <p className="text-sm text-[var(--warning)]">{M.unsupported}</p> : (
          <>
            <SwitchField label={M.on} isSelected={st.on} onChange={(v) => void set({ on: v })} />
            <Select selectedKey={st.device || "default"} onSelectionChange={(k) => k !== null && void set({ device: k === "default" ? "" : String(k) })}
              className="flex max-w-xl flex-col gap-1.5" data-testid="booth-monitor-device">
              <Label>{M.device}</Label>
              <Select.Trigger><Select.Value /><Select.Indicator /></Select.Trigger>
              <Select.Popover>
                <ListBox>{options.map((o) => <ListBox.Item key={o.id} id={o.id} textValue={o.label}>{o.label}</ListBox.Item>)}</ListBox>
              </Select.Popover>
            </Select>
            <SwitchField label={M.keepOnMic} help={M.keepOnMicHelp} isSelected={!!st.keepOnMic} onChange={(v) => void set({ keepOnMic: v })} />
            {st.on && st.name ? <p className="text-xs text-[var(--muted)]">{st.muted ? M.muted : fmt(M.playing, { name: st.name })}</p> : null}
            {st.error ? <p className="break-words text-sm text-[var(--warning)]">{engineError(st.error)}</p> : null}
          </>
        )}
      </Card.Content>
    </Card>
  );
}
