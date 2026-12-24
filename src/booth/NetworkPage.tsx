import { useState } from "react";
import { Button, Card, Label, ListBox, Select } from "@heroui/react";
import { Check, Gauge, Minus, X } from "lucide-react";
import { api, type BoothState, type ProbeResult, type Settings } from "./api";
import { B, engineError, errorText, fmt, num } from "./common";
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
        { id: "tunnel", label: T.tunnel, content: <TunnelCard settings={settings} onSaved={onSaved} /> },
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
              {!result ? <p className="text-sm text-[var(--muted)]">{N.noTest}</p> : <Result r={result} />}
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
      ]} />
    </div>
  );
}

function Stat({ label, value }: { label: string; value: string }) {
  return (
    <span className="flex flex-col">
      <span className="text-xs text-[var(--muted)]">{label}</span>
      <span className="font-semibold tabular-nums">{value}</span>
    </span>
  );
}

function Result({ r }: { r: ProbeResult }) {
  const up = r.upKbps ?? 0;
  const ratio = up && r.needKbps ? up / r.needKbps : 0;
  const advice = !up ? "" : ratio >= 4 ? N.plenty : ratio >= 1.5 ? N.tight : N.short;
  const latency = Math.max(120, Math.ceil((4 * r.rttMs) / 10) * 10);
  return (
    <div className="flex flex-col gap-3" data-testid="booth-probe-result">
      <ul className="flex flex-col gap-1.5">
        {r.steps.map((s) => (
          <li key={s.id} className="flex flex-wrap items-center gap-x-3 gap-y-0.5 text-sm">
            <span aria-hidden className={`flex size-5 items-center justify-center rounded-full ${s.ok ? "bg-[var(--success)]" : s.skipped ? "bg-[var(--surface-tertiary)]" : "bg-[var(--danger)]"} text-[var(--background)]`}>
              {s.ok ? <Check size={12} /> : s.skipped ? <Minus size={12} /> : <X size={12} />}
            </span>
            <span className="min-w-0 flex-1 font-semibold">{N.steps[s.id]}</span>
            <span className="tabular-nums text-[var(--muted)]">{s.ms} ms</span>
            {s.error ? <span className="basis-full break-words pl-8 text-xs text-[var(--danger)]">{engineError(s.error)}</span> : null}
            {s.skipped ? <span className="basis-full pl-8 text-xs text-[var(--muted)]">{N.skipped}</span> : null}
          </li>
        ))}
      </ul>
      <div className="flex flex-wrap gap-x-8 gap-y-2">
        {r.rttMs > 0 ? <Stat label={N.rtt} value={`${num(r.rttMs)} ms`} /> : null}
        {up ? <Stat label={N.up} value={`${num(up / 1000, 1)} Mbit/s`} /> : null}
        <Stat label={N.need} value={`${r.needKbps} kbit/s`} />
      </div>
      {advice ? <p className={`text-sm font-semibold ${ratio >= 4 ? "text-[var(--success)]" : "text-[var(--warning)]"}`}>{advice}</p> : null}
      {r.rttMs > 0 ? <p className="text-xs text-[var(--muted)]">{fmt(N.latency, { ms: latency })}</p> : null}
    </div>
  );
}
