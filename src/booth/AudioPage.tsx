import { useMemo } from "react";
import { Card, Label, ListBox, Select, toast } from "@heroui/react";
import { SlidersVertical } from "lucide-react";
import { api, type BoothState, type Settings } from "./api";
import { Meters } from "./Meters";
import { MonitorCard } from "./MonitorCard";
import { ProcessCard } from "./ProcessCard";
import { B, engineError, errorText, fmt, usePoll } from "./common";
import { PageTabs, usePageTab } from "./PageTabs";
import { boothAuto } from "../i18n/es/boothAuto";

const A = B.audio;
const T = boothAuto.tabs.audio;

type Props = { state: BoothState; settings: Settings; onSaved: () => void };

/** Where the sound comes from: a recording device, what an output plays, or the test tone. */
export function AudioPage({ state, settings, onSaved }: Props) {
  const [tab, setTab] = usePageTab<keyof typeof T>("audio");
  const devices = usePoll(api.devices, 0);
  const chosen = settings.input || "default"; // a new booth has not chosen: it takes the computer's
  const options = useMemo(() => {
    const list = [
      { id: "auto", label: A.auto },
      { id: "loopback", label: A.defaultLoopback },
      { id: "default", label: A.defaultInput },
    ];
    for (const d of devices.data?.devices ?? []) list.push({ id: d.id, label: d.loopback ? fmt(A.loopback, { name: d.name }) : d.name });
    list.push({ id: "tone", label: A.tone });
    if (!list.some((o) => o.id === chosen)) list.push({ id: chosen, label: chosen });
    return list;
  }, [devices.data, chosen]);
  const pick = async (id: string) => {
    try {
      await api.save({ ...settings, input: id });
      onSaved();
    } catch (e) {
      toast.danger(B.failed, { description: errorText(e) });
    }
  };
  const input = state.status.input;
  return (
    <div className="flex flex-col gap-4">
      <header>
        <h1 className="text-2xl font-black">{A.title}</h1>
        <p className="text-sm text-[var(--muted)]">{A.help}</p>
      </header>
      <PageTabs page="audio" label={A.title} tab={tab} onTab={setTab} tabs={[
        { id: "input", label: T.input, content: (
          <Card>
            <Card.Content className="flex flex-col gap-4">
              <Select selectedKey={chosen} onSelectionChange={(k) => k !== null && void pick(String(k))} className="flex max-w-xl flex-col gap-1.5" data-testid="booth-input">
                <Label>{A.input}</Label>
                <Select.Trigger>
                  <Select.Value />
                  <Select.Indicator />
                </Select.Trigger>
                <Select.Popover>
                  <ListBox>
                    {options.map((o) => <ListBox.Item key={o.id} id={o.id} textValue={o.label}>{o.label}</ListBox.Item>)}
                  </ListBox>
                </Select.Popover>
              </Select>
              {devices.data && !devices.data.supported ? <p className="text-sm text-[var(--warning)]">{A.unsupported}</p> : null}
              {input.running ? (
                <div className="flex flex-col gap-2">
                  <span className="text-xs text-[var(--muted)]">{input.name} · {fmt(A.format, { rate: input.format.rate, ch: input.format.channels })}</span>
                  <Meters levels={input.levels ?? []} clip={input.clip} />
                </div>
              ) : input.error ? <p className="text-sm text-[var(--warning)]">{engineError(input.error)}</p> : null}
            </Card.Content>
          </Card>
        ) },
        { id: "process", label: T.process, content: <ProcessCard air={state.status.air} running={input.running} settings={settings} onSaved={onSaved} /> },
        { id: "monitor", label: T.monitor, content: <MonitorCard /> },
        { id: "console", label: T.console, content: (
          <Card>
            <Card.Header className="flex flex-row items-center gap-2">
              <SlidersVertical size={16} aria-hidden className="text-[var(--muted)]" />
              <Card.Title>{A.console}</Card.Title>
            </Card.Header>
            <Card.Content className="flex flex-col gap-2 text-sm">
              <p>{A.consoleHelp}</p>
              <p className="text-[var(--muted)]">{A.loopbackHelp}</p>
            </Card.Content>
          </Card>
        ) },
      ]} />
    </div>
  );
}
