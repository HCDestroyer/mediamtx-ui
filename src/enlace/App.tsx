import { useCallback, useEffect, useRef, useState } from "react";
import { Alert, Button, Card, Disclosure, Spinner, Toast, toast } from "@heroui/react";
import { Power } from "lucide-react";
import { SwitchField } from "../components/SwitchField";
import { Field } from "../pages/radio/common";
import { api, overall, type Overall, type Settings, type State } from "./api";
import { E, clock, mbps, say, size, wordsFor } from "./common";
import { LinksCard } from "./LinksCard";
import { ProgramCard } from "./ProgramCard";
import { QualityCard } from "./QualityCard";
import mark from "./public/favicon.svg";

const DOT: Record<Overall, string> = {
  off: "bg-[var(--muted)]", connecting: "bg-[var(--warning)]", ready: "bg-[var(--success)]", live: "bg-[var(--success)]", weak: "bg-[var(--warning)]", lost: "bg-[var(--danger)]",
};

type Save = (s: Partial<Settings>, password?: string) => Promise<boolean>;

function Figure({ label, value }: { label: string; value: string }) {
  return <div><p className="text-xs text-[var(--muted)]">{label}</p><p className="text-xl font-semibold tabular-nums">{value}</p></div>;
}

function StatusCard({ state, set }: { state: State; set: (s: State) => void }) {
  const how = overall(state);
  const [busy, setBusy] = useState(false);
  const { status, running, settings } = state;
  const error = state.error || status?.error;
  const toggle = async () => {
    setBusy(true);
    try {
      set(await (running ? api.disconnect() : api.connect()));
    } catch (e) {
      say(e, settings.port);
    } finally {
      setBusy(false);
    }
  };
  return (
    <Card data-testid="status" data-how={how}>
      <Card.Content className="flex flex-col gap-6">
        <div className="flex flex-wrap items-center gap-x-6 gap-y-4">
          <div className="flex min-w-0 flex-1 basis-64 items-start gap-4" role="status">
            <span className={`mt-2 size-3 shrink-0 rounded-full ${DOT[how]}`} aria-hidden />
            <div className="min-w-0">
              <p className="text-2xl font-semibold">{E.overall[how].title}</p>
              <p className="text-[var(--muted)]">{E.overall[how].text}</p>
            </div>
          </div>
          <Button size="lg" variant={running ? "secondary" : "primary"} isDisabled={!settings.address} isPending={busy} onPress={() => void toggle()} data-testid="connect"><Power size={18} aria-hidden /> {running ? E.disconnect : E.connect}</Button>
        </div>
        {error ? <Alert status="danger"><Alert.Content><Alert.Description>{wordsFor(error, settings.port)}</Alert.Description></Alert.Content></Alert> : null}
        {state.short && !(state.obs.own && !settings.fixed) ? <Alert status="warning" data-testid="short"><Alert.Content><Alert.Description>{E.short}</Alert.Description></Alert.Content></Alert> : null}
        {status?.source ? (
          <div className="grid grid-cols-3 gap-4">
            <Figure label={E.sending} value={mbps(status.mbps)} />
            <Figure label={E.time} value={clock(Date.now() / 1000 - (status.since ?? 0))} />
            <Figure label={E.sent} value={size(status.bytes)} />
          </div>
        ) : null}
      </Card.Content>
    </Card>
  );
}

function AddressCard({ state, save }: { state: State; save: Save }) {
  const A = E.address;
  const [open, setOpen] = useState(!state.settings.address);
  const [text, setText] = useState(state.settings.address);
  return (
    <Card>
      <Card.Content className="flex flex-col gap-4">
        <h2 className="text-lg font-semibold">{A.title}</h2>
        {open || !state.source ? (
          <>
            <Field label={A.label} value={text} onChange={setText} help={A.help} placeholder={A.placeholder} mode="url" testId="address" />
            <Button variant="primary" className="self-start" isDisabled={!text.trim()} data-testid="address-save"
              onPress={() => void save({ address: text.trim() }).then((ok) => { if (ok) { setOpen(false); toast.success(E.saved); } })}>{A.save}</Button>
          </>
        ) : (
          <div className="flex flex-wrap items-center gap-x-4 gap-y-3">
            <div className="min-w-0 flex-1 basis-40"><p className="text-xs text-[var(--muted)]">{A.server}</p><p className="break-all font-medium" data-testid="server">{state.source.server}</p></div>
            <Button variant="secondary" size="sm" onPress={() => { setText(state.settings.address); setOpen(true); }}>{A.change}</Button>
          </div>
        )}
      </Card.Content>
    </Card>
  );
}

function MoreCard({ state, save }: { state: State; save: Save }) {
  const M = E.more;
  const { settings } = state;
  const [port, setPort] = useState(String(settings.port));
  return (
    <Card>
      <Card.Content>
        <Disclosure>
          <Disclosure.Heading><Disclosure.Trigger className="flex w-full items-center justify-between text-lg font-semibold" data-testid="more">{M.title} <Disclosure.Indicator /></Disclosure.Trigger></Disclosure.Heading>
          <Disclosure.Content><Disclosure.Body className="flex flex-col gap-6 pt-5">
            <SwitchField label={M.mirror} help={M.mirrorHelp} isSelected={Boolean(settings.mirror)} onChange={(v) => void save({ mirror: v })} />
            <SwitchField label={M.network} help={M.networkHelp} isSelected={Boolean(settings.network)} onChange={(v) => void save({ network: v })} />
            <div className="flex flex-col items-start gap-3">
              <Field label={M.port} value={port} onChange={setPort} mode="numeric" testId="port" />
              {port !== String(settings.port) ? <Button size="sm" variant="secondary" onPress={() => void save({ port: Number(port) || 0 }).then((ok) => { if (ok) toast.success(E.saved); })} data-testid="port-save">{M.save}</Button> : null}
            </div>
          </Disclosure.Body></Disclosure.Content>
        </Disclosure>
      </Card.Content>
    </Card>
  );
}

export function EnlaceApp() {
  const [state, setState] = useState<State | null>(null);
  const [away, setAway] = useState(false);
  const turn = useRef(0); // an answer that was asked before a change must not undo it on the screen
  const set = useCallback((s: State) => { turn.current++; setState(s); }, []);
  useEffect(() => {
    let live = true;
    const load = () => {
      if (document.hidden) return;
      const mine = turn.current;
      api.state().then((s) => { if (live) { setAway(false); if (mine === turn.current) setState(s); } }, () => { if (live) setAway(true); });
    };
    load();
    const timer = setInterval(load, 1000);
    return () => { live = false; clearInterval(timer); };
  }, []);
  const save: Save = async (part, password) => {
    if (!state) return false;
    try {
      set(await api.save({ ...state.settings, ...part }, password));
      return true;
    } catch (e) {
      say(e, part.port ?? state.settings.port);
      return false;
    }
  };
  return (
    <>
      <Toast.Provider placement="bottom end" />
      <div className="mx-auto flex max-w-6xl flex-col gap-6 px-4 py-6 sm:px-8 sm:py-8">
        <header className="flex items-center gap-4">
          <img src={mark} width={44} height={44} alt="" aria-hidden />
          <div className="min-w-0 flex-1"><h1 className="text-xl font-semibold">{E.app}</h1><p className="text-sm text-[var(--muted)]">{E.tagline}</p></div>
          {state ? <span className="text-xs text-[var(--muted)]">{state.version}</span> : null}
        </header>
        {away ? <Alert status="danger"><Alert.Content><Alert.Description>{E.lost}</Alert.Description></Alert.Content></Alert> : null}
        {!state ? <div className="flex justify-center py-24"><Spinner aria-label={E.loading} /></div> : (
          <main className="flex flex-col gap-6">
            <StatusCard state={state} set={set} />
            <div className="grid grid-cols-1 items-start gap-6 lg:grid-cols-2">
              <div className="flex flex-col gap-6">
                <LinksCard state={state} onUse={(id, use) => void save({ uses: { ...state.settings.uses, [id]: use } })} />
                {state.settings.address ? <QualityCard state={state} save={save} set={set} /> : null}
              </div>
              <div className={`flex flex-col gap-6 ${state.settings.address ? "" : "max-lg:order-first"}`}>
                <AddressCard state={state} save={save} />
                <ProgramCard state={state} save={save} set={set} />
                <MoreCard state={state} save={save} />
              </div>
            </div>
          </main>
        )}
      </div>
    </>
  );
}
