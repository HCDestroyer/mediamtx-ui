import { useCallback, useState } from "react";
import { Button, Card, Chip, ToggleButton, toast, useOverlayState } from "@heroui/react";
import type { RadioApi, RadioSettings, RadioSettingsView } from "../../core/agent/radio";
import { Choice } from "../../components/Choice";
import { ErrorView, LoadingView, problemOf } from "../../components/StateViews";
import { SwitchField } from "../../components/SwitchField";
import { fmt } from "../../i18n/es";
import { withoutTv } from "../../core/product";
import { setModuleOff, useAgentInfo } from "../../store/agentInfo";
import { Confirm, Field, R, errorText, useLoad } from "./common";
import { LicenseLink } from "../licenses/LicenseLink";
import { RadioAlertsCard } from "./RadioAlerts";
import { CabinaCard } from "./CabinaCard";

const S = R.settings;
const BURSTS = ["0", "1000", "2000", "5000"] as const;
type ScMode = "next" | "other" | "off";
type SrtMode = "default" | "other" | "off";

function digits(v: string, n = 5) {
  return v.replace(/\D/g, "").slice(0, n);
}

export function RadioSettingsView({ api }: { api: RadioApi }) {
  const { data, error, reload } = useLoad(useCallback(() => api.settings(), [api]));
  const extra = useAgentInfo((s) => !withoutTv(s.modules));
  if (error && !data) return <ErrorView title={R.failed} problem={problemOf(error)} onRetry={reload} />;
  if (!data) return <LoadingView label={R.loading} rows={3} />;
  const power = extra || data.off ? <PowerCard api={api} data={data} onSaved={reload} /> : null;
  if (data.off) return <div className="flex flex-col gap-4">{power}</div>;
  return (
    <div className="flex flex-col gap-4">
      {power}
      <LicenseLink />
      <SettingsForm key={JSON.stringify(data)} api={api} data={data} onSaved={reload} />
      <RadioAlertsCard api={api} />
      <CabinaCard api={api} />
    </div>
  );
}

/** The switch of the whole radio, for servers where it is an extra: in the TV edition it comes turned off. Turning it off asks first. */
function PowerCard({ api, data, onSaved }: { api: RadioApi; data: RadioSettingsView; onSaved: () => void }) {
  const [busy, setBusy] = useState(false);
  const asking = useOverlayState();
  const turn = async (off: boolean) => {
    setBusy(true);
    try {
      const { port, shoutcastPort, burstMs, metaInt, maxListeners, publicUrl, srtPort } = data;
      await api.saveSettings({ port, shoutcastPort, burstMs, metaInt, maxListeners, publicUrl, srtPort, off });
      setModuleOff("radio", off);
      toast.success(off ? S.turnedOff : S.turnedOn);
      onSaved();
    } catch (e) {
      toast.danger(R.failed, { description: errorText(e) });
    } finally {
      setBusy(false);
    }
  };
  return (
    <Card className="max-w-2xl" data-testid="radio-power">
      <Card.Content className="flex flex-col gap-3">
        <SwitchField label={S.power} help={S.powerHelp} isSelected={!data.off} isPending={busy} onChange={(on) => { if (on) void turn(false); else asking.open(); }} />
        {data.off ? <p className="text-sm text-[var(--muted)]">{S.powerOff}</p> : null}
      </Card.Content>
      <Confirm state={asking} title={S.turnOffTitle} body={S.turnOffText} action={S.turnOff} onConfirm={() => void turn(true)} />
    </Card>
  );
}

function SettingsForm({ api, data, onSaved }: { api: RadioApi; data: RadioSettingsView; onSaved: () => void }) {
  const [port, setPort] = useState(String(data.port));
  const [scMode, setScMode] = useState<ScMode>(data.shoutcastPort < 0 ? "off" : data.shoutcastPort === 0 ? "next" : "other");
  const [scPort, setScPort] = useState(data.shoutcastPort > 0 ? String(data.shoutcastPort) : "");
  const [burst, setBurst] = useState(BURSTS.includes(String(data.burstMs) as (typeof BURSTS)[number]) ? String(data.burstMs) : "2000");
  const [meta, setMeta] = useState(data.metaInt > 0);
  const [max, setMax] = useState(data.maxListeners ? String(data.maxListeners) : "");
  const [url, setUrl] = useState(data.publicUrl ?? "");
  const srtNow = data.srtPort ?? 0;
  const srtDefault = data.srtDefault || 8890;
  const [srtMode, setSrtMode] = useState<SrtMode>(srtNow === 0 ? "off" : srtNow === srtDefault ? "default" : "other");
  const [srtPort, setSrtPort] = useState(srtNow > 0 && srtNow !== srtDefault ? String(srtNow) : "");
  const [busy, setBusy] = useState(false);
  const portN = Number.parseInt(port || "0", 10) || 0;

  const save = async () => {
    const body: RadioSettings = {
      port: portN,
      shoutcastPort: scMode === "off" ? -1 : scMode === "next" ? 0 : Number.parseInt(scPort || "0", 10) || 0,
      burstMs: Number(burst),
      metaInt: meta ? (data.metaInt || 16000) : 0,
      maxListeners: Number.parseInt(max || "0", 10) || 0,
      publicUrl: url.trim(),
      srtPort: srtMode === "off" ? 0 : srtMode === "default" ? srtDefault : Number.parseInt(srtPort || "0", 10) || 0,
    };
    setBusy(true);
    try {
      await api.saveSettings(body);
      toast.success(R.saved);
      onSaved();
    } catch (e) {
      toast.danger(R.failed, { description: errorText(e) });
    } finally {
      setBusy(false);
    }
  };

  return (
    <section className="flex max-w-2xl flex-col gap-4" data-testid="radio-settings">
      <Card>
        <Card.Content className="flex flex-row flex-wrap items-center justify-start gap-2">
          <span className="text-sm font-medium">{S.listening}</span>
          {data.listening.length ? data.listening.map((a) => <Chip key={a} size="sm" variant="soft" color="success" className="font-mono">{a}</Chip>)
            : <Chip size="sm" variant="soft" color="danger">{S.notListening}</Chip>}
          {data.srt ? <Chip size="sm" variant="soft" color="success" className="font-mono">SRT {data.srt}</Chip> : null}
          {data.error ? <p role="alert" className="w-full break-words text-sm text-[var(--danger)]">{data.error}</p> : null}
        </Card.Content>
      </Card>
      <Card>
        <Card.Content className="flex flex-col gap-5">
          <Field label={S.port} value={port} onChange={(v) => setPort(digits(v))} help={S.portHelp} mode="numeric" placeholder="8000" testId="radio-port" />
          <div className="flex flex-col gap-2">
            <span className="text-sm font-medium">{S.shoutcast}</span>
            <p className="text-xs text-[var(--muted)]">{S.shoutcastHelp}</p>
            <Choice value={scMode} onChange={setScMode} aria-label={S.shoutcast} className="flex flex-wrap gap-2">
              <ToggleButton id="next">{fmt(S.shoutcastNext, { port: portN + 1 })}</ToggleButton>
              <ToggleButton id="other">{S.shoutcastOther}</ToggleButton>
              <ToggleButton id="off">{S.shoutcastOff}</ToggleButton>
            </Choice>
            {scMode === "other" ? <Field label={S.shoutcastPort} value={scPort} onChange={(v) => setScPort(digits(v))} mode="numeric" placeholder="8001" /> : null}
          </div>
          <div className="flex flex-col gap-2">
            <span className="text-sm font-medium">{S.burst}</span>
            <p className="text-xs text-[var(--muted)]">{S.burstHelp}</p>
            <Choice value={burst} onChange={setBurst} aria-label={S.burst} className="flex flex-wrap gap-2">
              {BURSTS.map((b) => <ToggleButton key={b} id={b} data-testid={`radio-burst-${b}`}>{S.burstOptions[b]}</ToggleButton>)}
            </Choice>
          </div>
          <div className="flex flex-col gap-2">
            <span className="text-sm font-medium">{S.srt}</span>
            <p className="text-xs text-[var(--muted)]">{S.srtHelp}</p>
            <Choice value={srtMode} onChange={setSrtMode} aria-label={S.srt} className="flex flex-wrap gap-2">
              <ToggleButton id="default" data-testid="radio-srt-default">{fmt(S.srtOn, { port: srtDefault })}</ToggleButton>
              <ToggleButton id="other">{S.srtOther}</ToggleButton>
              <ToggleButton id="off" data-testid="radio-srt-off">{S.srtOffOption}</ToggleButton>
            </Choice>
            {srtMode === "other" ? <Field label={S.srtPort} value={srtPort} onChange={(v) => setSrtPort(digits(v))} mode="numeric" placeholder="9000" /> : null}
          </div>
          <SwitchField label={S.metaOn} help={S.metaIntHelp} isSelected={meta} onChange={setMeta} />
          <Field label={S.maxListeners} value={max} onChange={(v) => setMax(digits(v, 6))} help={S.maxListenersHelp} mode="numeric" placeholder="0" />
          <Field label={S.publicUrl} value={url} onChange={setUrl} help={S.publicUrlHelp} mode="url" placeholder="http://radio.example:8000" />
          <div className="flex justify-end">
            <Button variant="primary" isPending={busy} onPress={() => void save()} data-testid="radio-settings-save">{S.save}</Button>
          </div>
        </Card.Content>
      </Card>
    </section>
  );
}
