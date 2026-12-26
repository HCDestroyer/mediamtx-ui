import { useState } from "react";
import { Button, Card, ToggleButton, toast, useOverlayState } from "@heroui/react";
import { CircleCheck, Play, Settings2, Square, TriangleAlert } from "lucide-react";
import { Choice } from "../components/Choice";
import { SwitchField } from "../components/SwitchField";
import { Confirm, CopyRow, Field } from "../pages/radio/common";
import { api, type Settings, type State } from "./api";
import { E, fmt, say, wordsFor } from "./common";

const P = E.program;

function ObsPart({ state, save, set }: { state: State; save: (s: Partial<Settings>, password?: string) => Promise<boolean>; set: (s: State) => void }) {
  const { obs, settings } = state;
  const [password, setPassword] = useState("");
  const [host, setHost] = useState(settings.obsHost ?? "");
  const [busy, setBusy] = useState("");
  const ask = useOverlayState();
  const run = async (what: "setup" | "start" | "stop") => {
    setBusy(what);
    try {
      set(await api.obs(what));
    } catch (e) {
      say(e, settings.port);
    } finally {
      setBusy("");
    }
  };
  return (
    <div className="flex flex-col gap-5">
      <SwitchField label={P.obsOn} help={P.obsHelp} isSelected={Boolean(settings.obs)} onChange={(v) => void save({ obs: v })} />
      {settings.obs && !obs.connected ? (
        <div className="flex flex-col gap-4" data-testid="obs-login">
          {obs.error ? <p className="flex items-start gap-2 text-sm"><TriangleAlert size={16} aria-hidden className="mt-0.5 shrink-0 text-[var(--warning)]" /> {wordsFor(obs.error, settings.port)}</p> : null}
          <div className="grid grid-cols-1 gap-4 sm:grid-cols-2">
            <Field label={P.obsPassword} type="password" value={password} onChange={setPassword} placeholder={state.hasObsPassword ? P.obsPasswordKept : ""} testId="obs-password" />
            <Field label={P.obsHost} value={host} onChange={setHost} testId="obs-host" />
          </div>
          <Button variant="secondary" className="self-start" data-testid="obs-save"
            onPress={() => void save({ obsHost: host.trim() }, password || undefined).then((ok) => { if (ok) { setPassword(""); toast.success(E.saved); } })}>{P.obsSave}</Button>
        </div>
      ) : null}
      {settings.obs && obs.connected ? (
        <div className="flex flex-col gap-4 rounded-2xl bg-[var(--surface-secondary)] p-4" data-testid="obs-connected">
          <div className="flex items-start gap-3">
            {obs.ready ? <CircleCheck size={20} aria-hidden className="mt-0.5 shrink-0 text-[var(--success)]" /> : <TriangleAlert size={20} aria-hidden className="mt-0.5 shrink-0 text-[var(--warning)]" />}
            <div className="min-w-0">
              <p className="font-medium">{obs.ready ? P.obsReady : P.obsNotReady}</p>
              <p className="text-sm text-[var(--muted)]">{fmt(P.obsConnected, { v: obs.version ?? "" })}{obs.streaming ? ` · ${fmt(P.obsDropped, { n: obs.dropped })}` : ""}</p>
            </div>
          </div>
          <div className="flex flex-wrap gap-2">
            {!obs.ready && !obs.streaming ? <Button variant="primary" isPending={busy === "setup"} onPress={ask.open} data-testid="obs-setup"><Settings2 size={16} aria-hidden /> {P.obsSetup}</Button> : null}
            {obs.streaming ? <Button variant="danger-soft" isPending={busy === "stop"} onPress={() => void run("stop")} data-testid="obs-stop"><Square size={16} aria-hidden /> {P.obsStop}</Button>
              : obs.ready ? <Button variant="primary" isDisabled={!state.status?.connected} isPending={busy === "start"} onPress={() => void run("start")} data-testid="obs-start"><Play size={16} aria-hidden /> {P.obsStart}</Button> : null}
          </div>
        </div>
      ) : null}
      {!obs.ready ? (
        <div className="flex flex-col gap-3">
          <p className="text-sm text-[var(--muted)]">{P.byHand}</p>
          <CopyRow label={P.url} value={state.source!.url} testId="source-url" />
        </div>
      ) : null}
      <Confirm state={ask} title={P.obsSetupTitle} body={P.obsSetupBody} action={P.obsSetup} onConfirm={() => void run("setup")} />
    </div>
  );
}

/** What the program that makes the stream has to be told: OBS by itself, the others with the data to copy. */
export function ProgramCard(props: { state: State; save: (s: Partial<Settings>, password?: string) => Promise<boolean>; set: (s: State) => void }) {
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
              </div>
            )}
            {source.lan ? <p className="text-sm" data-testid="lan">{fmt(P.lan, { ip: source.lan })}</p> : null}
          </>
        )}
      </Card.Content>
    </Card>
  );
}
