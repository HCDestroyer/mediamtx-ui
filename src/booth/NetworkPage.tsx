import { useContext, useState } from "react";
import { Button, Card, Label, ListBox, Select } from "@heroui/react";
import { Gauge } from "lucide-react";
import { api, type BoothState, type ProbeResult, type Settings } from "./api";
import { B, errorText, GoTo, num } from "./common";
import { ProbeView, Stat } from "./ProbeView";
import { TunnelCard } from "./TunnelCard";
import { PageTabs, usePageTab } from "./PageTabs";
import { boothAuto } from "../i18n/es/boothAuto";

const N = B.network;
const T = boothAuto.tabs.network;

type Props = { state: BoothState; settings: Settings; onSaved: () => void };

/** The way to each server: the booth's WireGuard tunnel, a test without going on the air (name, connection,
 * password, upload) and, while on the air, how each SRT link is doing. */
export function NetworkPage({ state, settings, onSaved }: Props) {
  const [tab, setTab] = usePageTab<keyof typeof T>("network");
  const go = useContext(GoTo);
  const [id, setId] = useState(settings.outputs[0]?.id ?? "");
  const [result, setResult] = useState<ProbeResult | null>(null);
  const [busy, setBusy] = useState<"" | "test" | "speed">("");
  const [error, setError] = useState("");
  const output = settings.outputs.find((o) => o.id === id);
  const run = async (speed: boolean) => {
    if (!output) return;
    setBusy(speed ? "speed" : "test");
    setError("");
    try {
      setResult(await api.probe(output, speed));
    } catch (e) {
      setError(errorText(e));
    } finally {
      setBusy("");
    }
  };
  const live = (state.status.outputs ?? []).filter((o) => o.state === "on air");
  return (
    <div className="flex flex-col gap-4">
      <header>
        <h1 className="text-2xl font-black">{N.title}</h1>
        <p className="text-sm text-[var(--muted)]">{N.help}</p>
      </header>
      <PageTabs page="network" label={N.title} tab={tab} onTab={setTab} tabs={[
        { id: "test", label: T.test, content: (
          <Card>
            <Card.Content className="flex flex-col gap-4">
              <div className="flex flex-wrap items-end gap-2">
                <Select selectedKey={id || null} onSelectionChange={(k) => { if (k !== null) { setId(String(k)); setResult(null); } }} className="flex min-w-0 flex-1 basis-60 flex-col gap-1.5">
                  <Label>{N.output}</Label>
                  <Select.Trigger><Select.Value /><Select.Indicator /></Select.Trigger>
                  <Select.Popover>
                    <ListBox>{settings.outputs.map((o) => <ListBox.Item key={o.id} id={o.id} textValue={o.name || o.id}>{o.name || o.id}</ListBox.Item>)}</ListBox>
                  </Select.Popover>
                </Select>
                <Button variant="secondary" isDisabled={!output || !!busy} isPending={busy === "test"} onPress={() => void run(false)} data-testid="booth-probe">{busy === "test" ? N.testing : N.test}</Button>
                <Button variant="primary" isDisabled={!output || !!busy} isPending={busy === "speed"} onPress={() => void run(true)} data-testid="booth-speed"><Gauge size={16} aria-hidden />{N.speed}</Button>
              </div>
              {error ? <p role="alert" className="text-sm text-[var(--danger)]">{error}</p> : null}
              {!settings.outputs.length ? (
                <div className="flex flex-col items-start gap-3">
                  <p className="text-sm text-[var(--muted)]">{B.onAir.noOutputs}</p>
                  <Button variant="secondary" onPress={() => go("outputs", "add")}>{B.onAir.addOutput}</Button>
                </div>
              ) : !result ? <p className="text-sm text-[var(--muted)]">{N.noTest}</p> : <ProbeView r={result} srt={!!output?.url.startsWith("srt:")} />}
            </Card.Content>
          </Card>
        ) },
        { id: "live", label: T.live, content: (
          <Card>
            <Card.Header>
              <Card.Title>{N.live}</Card.Title>
              <Card.Description>{N.liveHelp}</Card.Description>
            </Card.Header>
            <Card.Content className="flex flex-col gap-2">
              {!live.length ? <p className="text-sm text-[var(--muted)]">{N.nothingLive}</p> : live.map((o) => (
                <div key={o.id} className="flex flex-wrap gap-x-6 gap-y-1 rounded-xl border border-[var(--border)] px-3 py-2 text-sm" data-testid={`booth-link-${o.id}`}>
                  <span className="min-w-0 flex-1 basis-40 font-semibold">{o.name || o.id}<span className="block text-xs font-normal text-[var(--muted)]">{o.codec.toUpperCase()} {o.kbps} k</span></span>
                  {o.link ? (
                    <>
                      <Stat label={N.rtt} value={`${num(o.link.rttMs)} ms`} />
                      <Stat label={N.loss} value={`${num(o.link.lossPct, 1)} %`} />
                      <Stat label={N.retrans} value={`${num(o.link.retransPct, 1)} %`} />
                      <Stat label={N.buffer} value={`${num(o.link.bufferMs)} ms`} />
                    </>
                  ) : <Stat label={N.sent} value={`${num(o.bytes / 1024)} KiB`} />}
                  <Stat label={N.reconnects} value={num(o.reconnects)} />
                </div>
              ))}
            </Card.Content>
          </Card>
        ) },
        { id: "tunnel", label: T.tunnel, content: <TunnelCard settings={settings} onSaved={onSaved} /> },
      ]} />
    </div>
  );
}
