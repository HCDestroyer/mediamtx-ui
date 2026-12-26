import { useState } from "react";
import { Alert, Button, Card, Disclosure, ToggleButton, toast, useOverlayState } from "@heroui/react";
import { CircleCheck, Play, Search, Settings2, Square, TriangleAlert } from "lucide-react";
import { Choice } from "../components/Choice";
import { SwitchField } from "../components/SwitchField";
import { Confirm, CopyRow, Field } from "../pages/radio/common";
import { api, type ObsDo, type Plan, type Settings, type State } from "./api";
import { E, fmt, mbps, planWords, say, wordsFor } from "./common";

const P = E.program;

type Save = (s: Partial<Settings>, password?: string) => Promise<boolean>;

/** The data to sign in to OBS, for one in another computer or with settings that are out of reach. */
function Login({ state, save }: { state: State; save: Save }) {
  const [password, setPassword] = useState("");
  const [host, setHost] = useState(state.settings.obsHost ?? "");
  return (
    <Disclosure>
      <Disclosure.Heading><Disclosure.Trigger className="flex items-center gap-2 text-sm font-medium" data-testid="obs-manual">{P.obsManual} <Disclosure.Indicator /></Disclosure.Trigger></Disclosure.Heading>
      <Disclosure.Content><Disclosure.Body className="flex flex-col gap-4 pt-4">
        <div className="grid grid-cols-1 gap-4 sm:grid-cols-2">
          <Field label={P.obsPassword} type="password" value={password} onChange={setPassword} placeholder={state.hasObsPassword ? P.obsPasswordKept : ""} testId="obs-password" />
          <Field label={P.obsHost} value={host} onChange={setHost} testId="obs-host" />
        </div>
        <Button variant="secondary" className="self-start" data-testid="obs-save"
          onPress={() => void save({ obsHost: host.trim() }, password || undefined).then((ok) => { if (ok) { setPassword(""); toast.success(E.saved); } })}>{P.obsSave}</Button>
      </Disclosure.Body></Disclosure.Content>
    </Disclosure>
  );
}

function ObsPart({ state, save, set }: { state: State; save: Save; set: (s: State) => void }) {
  const { obs, settings } = state;
  const [busy, setBusy] = useState("");
  const ask = useOverlayState();
  const lighter = useOverlayState();
  const run = async (what: ObsDo, done?: string) => {
    setBusy(what);
    try {
      set(await api.obs(what));
      if (done) toast.success(done);
    } catch (e) {
      say(e, settings.port);
    } finally {
      setBusy("");
    }
  };
  const lowered = Boolean(obs.own && obs.streaming && obs.video && settings.using && obs.video < settings.using.video * 0.95);
  return (
    <div className="flex flex-col gap-5">
      <SwitchField label={P.obsOn} help={P.obsHelp} isSelected={Boolean(settings.obs)} onChange={(v) => void save({ obs: v })} />
      {settings.obs && !obs.connected ? (
        <div className="flex flex-col gap-4" data-testid="obs-login">
          {obs.error ? <p className="flex items-start gap-2 text-sm"><TriangleAlert size={16} aria-hidden className="mt-0.5 shrink-0 text-[var(--warning)]" /> {wordsFor(obs.error, settings.port)}</p> : null}
          <div className="flex flex-col items-start gap-2">
            <Button variant="primary" isPending={busy === "find"} onPress={() => void run("find", P.obsFound)} data-testid="obs-find"><Search size={16} aria-hidden /> {P.obsFind}</Button>
            <p className="text-xs text-[var(--muted)]">{P.obsFindHelp}</p>
          </div>
          <Login state={state} save={save} />
        </div>
      ) : null}
      {settings.obs && obs.connected ? (
        <div className="flex flex-col gap-4 rounded-2xl bg-[var(--surface-secondary)] p-4" data-testid="obs-connected">
          <div className="flex items-start gap-3">
            {obs.ready ? <CircleCheck size={20} aria-hidden className="mt-0.5 shrink-0 text-[var(--success)]" /> : <TriangleAlert size={20} aria-hidden className="mt-0.5 shrink-0 text-[var(--warning)]" />}
            <div className="min-w-0">
              <p className="font-medium">{obs.ready ? P.obsReady : P.obsNotReady}</p>
              {obs.own && settings.using ? <p className="text-sm">{lowered ? fmt(P.obsLowered, { mbps: mbps(obs.video! / 1000) }) : fmt(P.obsUses, { plan: planWords(settings.using) })}</p> : null}
              <p className="text-sm text-[var(--muted)]">{fmt(P.obsConnected, { v: obs.version ?? "" })}{obs.streaming ? ` · ${fmt(P.obsDropped, { n: obs.dropped })}` : ""}</p>
            </div>
          </div>
          {obs.trouble ? (
            <Alert status="warning" data-testid="obs-trouble"><Alert.Content>
              <Alert.Description>{obs.trouble === "render" ? P.obsRender : P.obsEncode}</Alert.Description>
              {obs.own ? <Button size="sm" variant="secondary" className="mt-3 self-start" isPending={busy === "lighten"} onPress={lighter.open} data-testid="obs-lighten">{P.obsLighten}</Button> : null}
            </Alert.Content></Alert>
          ) : null}
          <div className="flex flex-wrap gap-2">
            {!obs.ready && !obs.streaming ? <Button variant="primary" isPending={busy === "setup"} onPress={ask.open} data-testid="obs-setup"><Settings2 size={16} aria-hidden /> {P.obsSetup}</Button> : null}
            {obs.streaming ? <Button variant="danger-soft" isPending={busy === "stop"} onPress={() => void run("stop")} data-testid="obs-stop"><Square size={16} aria-hidden /> {P.obsStop}</Button>
              : obs.ready ? <Button variant="primary" isDisabled={!state.status?.connected || state.measuring} isPending={busy === "start"} onPress={() => void run("start")} data-testid="obs-start"><Play size={16} aria-hidden /> {P.obsStart}</Button> : null}
            {obs.own && !obs.streaming && settings.userProfile ? <Button variant="tertiary" isPending={busy === "restore"} onPress={() => void run("restore", P.obsRestored)} data-testid="obs-restore">{P.obsRestore}</Button> : null}
          </div>
        </div>
      ) : null}
      {!obs.ready ? (
        <div className="flex flex-col gap-3">
          <p className="text-sm text-[var(--muted)]">{P.byHand}</p>
          <CopyRow label={P.url} value={state.source!.url} testId="source-url" />
        </div>
      ) : null}
      <Confirm state={ask} title={P.obsSetupTitle} body={fmt(P.obsSetupBody, { plan: planWords(state.plan) })} action={P.obsSetup} onConfirm={() => void run("setup")} />
      <Confirm state={lighter} title={P.obsLightenTitle} body={P.obsLightenBody} action={P.obsLighten} onConfirm={() => void run("lighten", P.obsLightened)} />
    </div>
  );
}

/** What to choose by hand in a program that cannot be told from here. */
function Advised({ plan }: { plan: Plan }) {
  return (
    <div className="flex flex-col gap-3" data-testid="advised">
      <p className="text-sm font-medium">{P.advised}</p>
      <dl className="grid grid-cols-1 gap-x-6 gap-y-2 text-sm sm:grid-cols-2">
        {[[P.size, `${plan.width} × ${plan.height}`], [P.rate, (plan.rate.num / plan.rate.den).toLocaleString("es", { maximumFractionDigits: 2 })], [P.video, String(plan.video)], [P.audio, String(plan.audio)], [P.keys, P.keysValue]].map(([k, v]) => (
          <div key={k} className="flex flex-wrap justify-between gap-x-3"><dt className="text-[var(--muted)]">{k}</dt><dd className="font-medium tabular-nums">{v}</dd></div>
        ))}
      </dl>
    </div>
  );
}

/** What the program that makes the stream has to be told: OBS by itself, the others with the data to copy. */
export function ProgramCard(props: { state: State; save: Save; set: (s: State) => void }) {
  const { source } = props.state;
  const [which, setWhich] = useState<"obs" | "other">("obs");
  return (
    <Card>
      <Card.Content className="flex flex-col gap-5">
        <h2 className="text-lg font-semibold">{P.title}</h2>
        {!source ? <p className="text-sm text-[var(--muted)]">{P.needAddress}</p> : (
          <>
            <Choice value={which} onChange={setWhich} aria-label={P.which}>
              <ToggleButton id="obs">{P.obs}</ToggleButton>
              <ToggleButton id="other">{P.other}</ToggleButton>
            </Choice>
            {which === "obs" ? <ObsPart {...props} /> : (
              <div className="flex flex-col gap-4" data-testid="other">
                <p className="text-sm text-[var(--muted)]">{P.fields}</p>
                <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
                  <CopyRow label={P.type} value="Caller" />
                  <CopyRow label={P.host} value="127.0.0.1" />
                  <CopyRow label={P.port} value={String(source.port)} />
                  <CopyRow label={P.latency} value={String(source.latency)} />
                  {source.passphrase ? <CopyRow label={P.passphrase} value={source.passphrase} /> : null}
                  {source.streamid ? <CopyRow label={P.streamid} value={source.streamid} /> : null}
                </div>
                <p className="text-sm text-[var(--muted)]">{P.urlHelp}</p>
                <CopyRow label={P.url} value={source.url} testId="source-url" />
                <Advised plan={props.state.plan} />
              </div>
            )}
            {source.lan ? <p className="text-sm" data-testid="lan">{fmt(P.lan, { ip: source.lan })}</p> : null}
          </>
        )}
      </Card.Content>
    </Card>
  );
}
