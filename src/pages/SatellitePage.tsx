import { useCallback, useEffect, useState, type FormEvent } from "react";
import { AlertDialog, Alert, Button, Card, Chip, FieldError, Form, Input, Label, ListBox, Select, TextField, toast, useOverlayState } from "@heroui/react";
import { Pencil, Plus, Satellite, Trash2 } from "lucide-react";
import { AgentError } from "../core/agent/api";
import type { DvbAdapter, DvbDetected, DvbView } from "../core/agent/types";
import { FormTabs } from "../components/FormTabs";
import { ResponsiveOverlay } from "../components/ResponsiveOverlay";
import { useActiveAgent } from "../hooks/useAgentClient";
import { fmt, t } from "../i18n/es";
import { ErrorView, LoadingView, problemOf } from "../components/StateViews";
import { hrefFor } from "../router";

/** The form keeps everything as text so half-typed numbers are never lost. */
interface DvbForm {
  id: string; name: string; adapter: string; frontend: string;
  system: string; freq: string; pol: string; symbolRate: string;
  modulation: string; fec: string; rolloff: string; pilot: string; inversion: string; streamId: string;
  lnb: string; lof1: string; lof2: string; slof: string; diseqc: string; toneBurst: string;
}

const blank = (adapter = 0): DvbForm => ({
  id: "", name: "", adapter: String(adapter), frontend: "0", system: "dvbs2", freq: "", pol: "H", symbolRate: "27500",
  modulation: "auto", fec: "auto", rolloff: "auto", pilot: "auto", inversion: "auto", streamId: "",
  lnb: "universal", lof1: "", lof2: "", slof: "", diseqc: "0", toneBurst: "",
});

function fromAdapter(a: DvbAdapter): DvbForm {
  const x = a.tune;
  return {
    id: a.id, name: a.name ?? "", adapter: String(a.adapter), frontend: String(a.frontend ?? 0),
    system: x.system, freq: String(x.freqMhz), pol: x.pol, symbolRate: String(x.symbolRateKsps),
    modulation: x.modulation ?? "auto", fec: x.fec ?? "auto", rolloff: x.rolloff ?? "auto", pilot: x.pilot ?? "auto", inversion: x.inversion ?? "auto",
    streamId: x.streamId === undefined ? "" : String(x.streamId),
    lnb: x.lnb.type, lof1: x.lnb.lof1 ? String(x.lnb.lof1) : "", lof2: x.lnb.lof2 ? String(x.lnb.lof2) : "", slof: x.lnb.slof ? String(x.lnb.slof) : "",
    diseqc: String(x.diseqc.port ?? 0), toneBurst: x.diseqc.toneBurst ?? "",
  };
}

const num = (s: string) => Number.parseInt(s, 10) || 0;

export function toAdapter(f: DvbForm): DvbAdapter {
  const lnb: DvbAdapter["tune"]["lnb"] = { type: f.lnb as "universal" };
  if (f.lnb !== "universal") lnb.lof1 = num(f.lof1);
  if (f.lnb === "custom") {
    lnb.lof2 = num(f.lof2);
    lnb.slof = num(f.slof);
  }
  return {
    id: f.id.trim(),
    ...(f.name.trim() ? { name: f.name.trim() } : {}),
    adapter: num(f.adapter),
    frontend: num(f.frontend),
    tune: {
      system: f.system as "dvbs2", freqMhz: num(f.freq), pol: f.pol as "H", symbolRateKsps: num(f.symbolRate),
      modulation: f.modulation, fec: f.fec, rolloff: f.rolloff, pilot: f.pilot, inversion: f.inversion,
      ...(f.streamId.trim() !== "" ? { streamId: num(f.streamId) } : {}),
      lnb,
      diseqc: { ...(num(f.diseqc) ? { port: num(f.diseqc) } : {}), ...(f.toneBurst ? { toneBurst: f.toneBurst } : {}) },
    },
  };
}

function Pick({ label, value, onChange, options }: { label: string; value: string; onChange: (v: string) => void; options: Array<[string, string]> }) {
  return (
    <Select selectedKey={value} onSelectionChange={(k) => onChange(String(k))} aria-label={label}>
      <Label>{label}</Label>
      <Select.Trigger><Select.Value /><Select.Indicator /></Select.Trigger>
      <Select.Popover>
        <ListBox>{options.map(([id, text]) => <ListBox.Item key={id} id={id} textValue={text}>{text}</ListBox.Item>)}</ListBox>
      </Select.Popover>
    </Select>
  );
}

const auto = (...values: string[]): Array<[string, string]> => [["auto", t.satellite.auto], ...values.map((v): [string, string] => [v, v.toUpperCase()])];

function Field({ label, value, onChange, help, mode = "text", disabled }: { label: string; value: string; onChange: (v: string) => void; help?: string; mode?: "text" | "numeric"; disabled?: boolean }) {
  return (
    <TextField value={value} onChange={onChange} isDisabled={disabled}>
      <Label>{label}</Label>
      <Input inputMode={mode} autoCapitalize="none" autoCorrect="off" spellCheck={false} />
      {help ? <p className="text-xs text-[var(--muted)]">{help}</p> : null}
    </TextField>
  );
}

function ReceiverForm({ state, initial, isNew, detected, onSave }: {
  state: ReturnType<typeof useOverlayState>; initial: DvbForm; isNew: boolean; detected: DvbDetected[]; onSave: (a: DvbAdapter) => Promise<void>;
}) {
  const [f, setF] = useState(initial);
  const [tab, setTab] = useState("transponder");
  const [error, setError] = useState("");
  const [pending, setPending] = useState(false);
  const set = (k: keyof DvbForm) => (v: string) => setF((p) => ({ ...p, [k]: v }));
  const cards = Array.from(new Set([...detected.map((d) => d.adapter), num(f.adapter)])).sort((a, b) => a - b);
  const nameOf = (n: number) => detected.find((d) => d.adapter === n)?.name;

  const submit = async (event: FormEvent) => {
    event.preventDefault();
    setPending(true);
    setError("");
    try {
      await onSave(toAdapter(f));
      state.close();
    } catch (e) {
      setError(e instanceof AgentError ? (e.status === 409 ? t.satellite.exists : e.detail ?? t.satellite.failed) : t.satellite.failed);
      setPending(false);
    }
  };

  const tabs = [
    {
      id: "transponder", label: t.satellite.tabs.transponder,
      content: (
        <div className="grid gap-3 sm:grid-cols-2">
          <Pick label={t.satellite.card} value={f.adapter} onChange={set("adapter")} options={cards.map((n): [string, string] => [String(n), `${n}${nameOf(n) ? ` · ${nameOf(n)}` : ""}`])} />
          <Pick label={t.satellite.system} value={f.system} onChange={set("system")} options={[["dvbs", "DVB-S"], ["dvbs2", "DVB-S2 / S2X"]]} />
          <Field label={t.satellite.freq} help={t.satellite.freqHelp} value={f.freq} onChange={set("freq")} mode="numeric" />
          <Pick label={t.satellite.pol} value={f.pol} onChange={set("pol")} options={[["H", "H"], ["V", "V"], ["L", "L"], ["R", "R"]]} />
          <Field label={t.satellite.symbolRate} value={f.symbolRate} onChange={set("symbolRate")} mode="numeric" />
          <Field label={t.satellite.streamId} value={f.streamId} onChange={set("streamId")} mode="numeric" />
        </div>
      ),
    },
    {
      id: "lnb", label: t.satellite.tabs.lnb,
      content: (
        <div className="grid gap-3 sm:grid-cols-2">
          <Pick label={t.satellite.lnb} value={f.lnb} onChange={set("lnb")} options={[["universal", t.satellite.lnbUniversal], ["single", t.satellite.lnbSingle], ["custom", t.satellite.lnbCustom]]} />
          <span />
          {f.lnb !== "universal" ? <Field label={t.satellite.lof1} value={f.lof1} onChange={set("lof1")} mode="numeric" /> : null}
          {f.lnb === "custom" ? <Field label={t.satellite.lof2} value={f.lof2} onChange={set("lof2")} mode="numeric" /> : null}
          {f.lnb === "custom" ? <Field label={t.satellite.slof} value={f.slof} onChange={set("slof")} mode="numeric" /> : null}
          <Pick label={t.satellite.diseqc} value={f.diseqc} onChange={set("diseqc")} options={[["0", t.satellite.diseqcNone], ["1", "1 (A)"], ["2", "2 (B)"], ["3", "3 (C)"], ["4", "4 (D)"]]} />
          <Pick label={t.satellite.toneBurst} value={f.toneBurst || "none"} onChange={(v) => set("toneBurst")(v === "none" ? "" : v)} options={[["none", t.satellite.diseqcNone], ["a", "A"], ["b", "B"]]} />
        </div>
      ),
    },
    {
      id: "advanced", label: t.satellite.tabs.advanced,
      content: (
        <div className="grid gap-3 sm:grid-cols-2">
          <Pick label={t.satellite.modulation} value={f.modulation} onChange={set("modulation")} options={auto("qpsk", "8psk", "16apsk", "32apsk")} />
          <Pick label={t.satellite.fec} value={f.fec} onChange={set("fec")} options={auto("1/2", "2/3", "3/4", "5/6", "7/8", "8/9", "9/10", "3/5", "4/5")} />
          <Pick label={t.satellite.rolloff} value={f.rolloff} onChange={set("rolloff")} options={auto("35", "25", "20")} />
          <Pick label={t.satellite.pilot} value={f.pilot} onChange={set("pilot")} options={[["auto", t.satellite.auto], ["on", "ON"], ["off", "OFF"]]} />
          <Pick label={t.satellite.inversion} value={f.inversion} onChange={set("inversion")} options={[["auto", t.satellite.auto], ["on", "ON"], ["off", "OFF"]]} />
        </div>
      ),
    },
  ];

  return (
    <ResponsiveOverlay
      state={state}
      title={isNew ? t.satellite.add : t.satellite.edit}
      size="lg"
      footer={
        <>
          <Button variant="primary" type="submit" form="dvb-form" isPending={pending} isDisabled={!f.id.trim() || !f.freq.trim()}>{t.satellite.save}</Button>
        </>
      }
    >
      <Form id="dvb-form" onSubmit={submit} className="flex flex-col gap-4" validationBehavior="aria">
        {error ? <Alert status="danger"><Alert.Indicator /><Alert.Content><Alert.Description>{error}</Alert.Description></Alert.Content></Alert> : null}
        <div className="grid gap-3 sm:grid-cols-2">
          <TextField value={f.id} onChange={set("id")} isDisabled={!isNew} autoFocus={isNew}>
            <Label>{t.satellite.id}</Label>
            <Input autoCapitalize="none" autoCorrect="off" spellCheck={false} placeholder="hispasat" />
            <p className="text-xs text-[var(--muted)]">{t.satellite.idHelp}</p>
            <FieldError />
          </TextField>
          <Field label={t.satellite.name} value={f.name} onChange={set("name")} />
        </div>
        <FormTabs tabs={tabs} selected={tab} onSelect={setTab} label={t.satellite.title} />
      </Form>
    </ResponsiveOverlay>
  );
}

function Meter({ label, value }: { label: string; value: number }) {
  return (
    <div className="min-w-24">
      <div className="flex justify-between text-xs text-[var(--muted)]"><span>{label}</span><span className="tabular-nums">{value}%</span></div>
      <div className="mt-1 h-1.5 overflow-hidden rounded-full bg-[var(--surface-secondary)]" role="meter" aria-label={label} aria-valuenow={value} aria-valuemin={0} aria-valuemax={100}>
        <div className="h-full rounded-full bg-[var(--accent)]" style={{ width: `${value}%` }} />
      </div>
    </div>
  );
}

const STATE_COLOR = { idle: "default", tuning: "warning", locked: "success", failed: "danger" } as const;

export default function SatellitePage() {
  const { client } = useActiveAgent();
  const [cards, setCards] = useState<DvbView[] | null>(null);
  const [detected, setDetected] = useState<DvbDetected[]>([]);
  const [failed, setFailed] = useState<ReturnType<typeof problemOf> | null>(null);
  const [editing, setEditing] = useState<{ form: DvbForm; isNew: boolean } | null>(null);
  const [removing, setRemoving] = useState<DvbView | null>(null);
  const formState = useOverlayState();
  const removeState = useOverlayState();

  const load = useCallback(async () => {
    if (!client) return;
    try {
      const [list, found] = await Promise.all([client.dvbList(), client.dvbDevices()]);
      setCards(list);
      setDetected(found);
      setFailed(null);
    } catch (e) {
      setFailed(problemOf(e));
    }
  }, [client]);

  useEffect(() => {
    void load();
    const timer = window.setInterval(() => void load(), 3000);
    return () => window.clearInterval(timer);
  }, [load]);

  const open = (form: DvbForm, isNew: boolean) => {
    setEditing({ form, isNew });
    formState.open();
  };

  if (!client) {
    return <p className="text-sm text-[var(--muted)]">{t.satellite.noServer} <a className="underline" href={hrefFor({ name: "servers" })}>{t.play.noAgentAction}</a></p>;
  }

  const stateText = { idle: t.satellite.stateIdle, tuning: t.satellite.stateTuning, locked: t.satellite.stateLocked, failed: t.satellite.stateFailed };

  return (
    <div className="mx-auto flex w-full max-w-4xl flex-col gap-4">
      <div className="flex flex-wrap items-end justify-between gap-2">
        <div>
          <h1 className="page-title">{t.satellite.title}</h1>
          <p className="text-sm text-[var(--muted)]">{t.satellite.subtitle}</p>
        </div>
        <Button variant="primary" onPress={() => open(blank(detected[0]?.adapter ?? 0), true)}><Plus size={16} aria-hidden /> {t.satellite.add}</Button>
      </div>

      {failed && cards === null ? <ErrorView title={t.satellite.loadFailed} problem={failed} onRetry={load} /> : null}
      {failed && cards !== null ? <Alert status="warning"><Alert.Indicator /><Alert.Content><Alert.Description>{t.states.why.offline}</Alert.Description></Alert.Content></Alert> : null}
      {cards === null && !failed ? <LoadingView variant="cards" rows={3} /> : null}

      <Card>
        <Card.Header><Card.Title>{t.satellite.detected}</Card.Title></Card.Header>
        <Card.Content>
          {detected.length === 0 ? (
            <p className="text-sm text-[var(--muted)]">{t.satellite.noneDetected}</p>
          ) : (
            <ul className="flex flex-wrap gap-2" data-testid="dvb-detected">
              {detected.map((d) => (
                <li key={`${d.adapter}/${d.frontend}`}>
                  <Button size="sm" variant="secondary" onPress={() => open(blank(d.adapter), true)} aria-label={`${t.satellite.addFor}: ${d.adapter}`}>
                    <Satellite size={14} aria-hidden /> {d.adapter} · {d.name}
                  </Button>
                </li>
              ))}
            </ul>
          )}
        </Card.Content>
      </Card>

      {cards && cards.length === 0 ? <p className="py-6 text-center text-sm text-[var(--muted)]">{t.satellite.empty}</p> : null}
      <ul className="flex flex-col gap-2">
        {(cards ?? []).map((c) => {
          const x = c.adapter.tune;
          return (
            <li key={c.adapter.id} data-testid={`dvb-${c.adapter.id}`}>
              <Card>
                <Card.Content className="flex flex-wrap items-center gap-x-4 gap-y-2">
                  <div className="min-w-40 flex-1">
                    <div className="flex items-center gap-2">
                      <span className="font-semibold">{c.adapter.name || c.adapter.id}</span>
                      <Chip size="sm" variant="soft" color={STATE_COLOR[c.state]}>{stateText[c.state]}</Chip>
                    </div>
                    <p className="text-xs text-[var(--muted)]">
                      <code>dvb://{c.adapter.id}</code> · #{c.adapter.adapter} · {fmt(t.satellite.transponder, { freq: x.freqMhz, pol: x.pol, sr: x.symbolRateKsps })}
                    </p>
                    {c.state === "idle" ? <p className="text-xs text-[var(--muted)]">{t.satellite.idleHint}</p> : null}
                    {c.error ? <p className="text-xs text-[var(--danger)]">{c.error}</p> : null}
                  </div>
                  {c.state !== "idle" ? (
                    <>
                      <Meter label={t.satellite.signal} value={c.status.signal} />
                      <Meter label={t.satellite.quality} value={c.status.quality} />
                      <div className="text-right text-xs text-[var(--muted)]">
                        <div className="tabular-nums">{(c.bitrateKbps / 1000).toFixed(1)} Mbps</div>
                        <div>{fmt(t.satellite.readers, { n: c.subscribers })}</div>
                      </div>
                    </>
                  ) : null}
                  <div className="flex gap-1">
                    <Button isIconOnly size="sm" variant="ghost" aria-label={`${t.satellite.edit}: ${c.adapter.id}`} onPress={() => open(fromAdapter(c.adapter), false)}><Pencil size={14} /></Button>
                    <Button isIconOnly size="sm" variant="ghost" aria-label={`${t.satellite.remove}: ${c.adapter.id}`} onPress={() => { setRemoving(c); removeState.open(); }}><Trash2 size={14} /></Button>
                  </div>
                </Card.Content>
              </Card>
            </li>
          );
        })}
      </ul>

      {editing && formState.isOpen ? (
        <ReceiverForm
          key={editing.form.id + String(editing.isNew)}
          state={formState}
          initial={editing.form}
          isNew={editing.isNew}
          detected={detected}
          onSave={async (a) => {
            await client.dvbSave(a, editing.isNew);
            toast.success(editing.isNew ? t.satellite.created : t.satellite.saved);
            void load();
          }}
        />
      ) : null}

      <AlertDialog isOpen={removeState.isOpen} onOpenChange={removeState.setOpen}>
        <AlertDialog.Backdrop>
          <AlertDialog.Container>
            <AlertDialog.Dialog>
              <AlertDialog.Header><AlertDialog.Heading>{t.satellite.removeTitle}</AlertDialog.Heading></AlertDialog.Header>
              <AlertDialog.Body>{fmt(t.satellite.removeBody, { name: removing?.adapter.name || removing?.adapter.id || "" })}</AlertDialog.Body>
              <AlertDialog.Footer>
                <Button variant="secondary" onPress={removeState.close}>{t.satellite.cancel}</Button>
                <Button variant="danger" onPress={async () => {
                  if (!removing) return;
                  try {
                    await client.dvbDelete(removing.adapter.id);
                    toast.success(t.satellite.removed);
                    void load();
                  } catch {
                    toast.danger(t.satellite.failed);
                  }
                  removeState.close();
                }}>{t.satellite.remove}</Button>
              </AlertDialog.Footer>
            </AlertDialog.Dialog>
          </AlertDialog.Container>
        </AlertDialog.Backdrop>
      </AlertDialog>
    </div>
  );
}
