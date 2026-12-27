import { useContext, useEffect, useState } from "react";
import { Button, Card, Chip, Input, Label, TextField, ToggleButton, toast } from "@heroui/react";
import { FolderOpen, Mic, Plus, Send } from "lucide-react";
import { api, pickFile, type BoothState, type Settings } from "./api";
import { Choice } from "../components/Choice";
import { Meters } from "./Meters";
import { airState, B, clock, engineError, errorText, fmt, GoTo, num, outputState, useOnPhone } from "./common";
import { boothRemote } from "../i18n/es/boothRemote";
import { ConfirmRemove } from "./ConfirmRemove";
import { TalkCard } from "./TalkCard";

const O = B.onAir;

type Props = { cloud: boolean; state: BoothState; settings: Settings; onSaved: () => void };

/** On the air: the big button, the input's levels, «now playing» and how each output is doing. */
export function OnAirPage({ cloud, state, settings, onSaved }: Props) {
  const [busy, setBusy] = useState(false);
  const on = state.onAir;
  const air = airState(state);
  const phone = useOnPhone();
  const go = useContext(GoTo);
  // Which of the two is being asked about; a change from elsewhere (the tray, a phone) takes the question away.
  const [asking, setAsking] = useState<"on" | "off" | null>(null);
  const toggle = async () => {
    setBusy(true);
    try {
      await api.onAir(!on);
    } catch (e) {
      toast.danger(B.failed, { description: errorText(e) });
    } finally {
      setBusy(false);
    }
  };
  const { input, air: sound } = state.status;
  const canGo = on || settings.outputs.some((o) => !o.disabled);
  return (
    <div className="flex flex-col gap-4">
      {state.error ? <p role="alert" className="rounded-xl bg-[var(--danger-soft)] p-3 text-sm text-[var(--danger)]">{engineError(state.error)}</p> : null}
      <Button
        onPress={() => setAsking(on ? "off" : "on")}
        isPending={busy}
        variant={air.is === "live" ? "danger" : on ? "secondary" : "primary"}
        isDisabled={!canGo}
        aria-pressed={on}
        className="h-auto min-h-24 w-full flex-col gap-1 rounded-3xl py-4"
        data-testid="booth-onair"
      >
        <span className="max-w-full whitespace-normal text-2xl font-black tracking-wide">{O.button[air.is]}</span>
        <span className="max-w-full whitespace-normal text-sm font-semibold opacity-85">{!canGo ? (settings.outputs.length ? O.allOff : phone ? boothRemote.phone.noOutputs : O.needsOutput) : air.is === "live" && air.up < air.all ? fmt(O.someHelp, { up: air.up, all: air.all }) : O.buttonHelp[air.is]}</span>
      </Button>
      {!settings.outputs.length && !phone ? (
        <Button variant="primary" className="w-full sm:w-fit sm:self-center" onPress={() => go("outputs", "add")} data-testid="booth-add-output"><Plus size={16} aria-hidden />{O.addOutput}</Button>
      ) : null}
      {asking === (on ? "off" : "on") ? (
        <ConfirmRemove key={asking} go={!on} title={on ? O.offTitle : O.onTitle} text={on ? O.offText : O.onText} action={on ? O.offAction : O.onAction}
          onConfirm={() => void toggle()} onClose={() => setAsking(null)} />
      ) : null}
      {phone || cloud ? <TalkCard onAir={air.is === "live"} /> : null}
      {!phone && !cloud && state.voice.on ? (
        <p role="status" className="flex items-center gap-2 rounded-xl bg-[var(--surface-secondary)] p-3 text-sm font-semibold" data-testid="booth-voice">
          <Mic size={16} aria-hidden className="shrink-0 text-[var(--danger)]" />{fmt(boothRemote.talk.other, { who: state.voice.who ?? "" })}
        </p>
      ) : null}
      <div className="grid gap-4 lg:grid-cols-2">
        <Card>
          <Card.Header className="flex flex-row flex-wrap items-center gap-2">
            <Mic size={16} aria-hidden className="text-[var(--muted)]" />
            <Card.Title className="min-w-0 flex-1">{O.input}</Card.Title>
            <span className="min-w-0 break-words text-sm text-[var(--muted)]">{input.running ? input.name : O.noInput}</span>
          </Card.Header>
          <Card.Content>
            {input.running && sound.levels?.length ? <Meters levels={sound.levels} clip={input.clip} />
              : <p className="text-sm text-[var(--warning)]">{input.error ? engineError(input.error) : O.noInput}</p>}
          </Card.Content>
        </Card>
        <TitleCard current={state.status.title} settings={settings} onSaved={onSaved} />
      </div>
      <Card>
        <Card.Header><Card.Title>{O.outputs}</Card.Title></Card.Header>
        <Card.Content className="flex flex-col gap-2">
          {!settings.outputs.length ? <p className="text-sm text-[var(--muted)]">{phone ? boothRemote.phone.noOutputs : O.noOutputs}</p> : null}
          {settings.outputs.map((cfg) => {
            const o = state.status.outputs?.find((x) => x.id === cfg.id);
            const st = o ? outputState(o, !!cfg.disabled) : { label: B.state.off, tone: "default" as const };
            return (
              <div key={cfg.id} className="flex flex-wrap items-center gap-x-3 gap-y-1 rounded-xl border border-[var(--border)] px-3 py-2" data-testid={`booth-output-${cfg.id}`}>
                <span className="min-w-0 flex-1 basis-48">
                  <span className="block break-words font-semibold">{cfg.name || cfg.id}</span>
                  <span className="block break-words text-xs text-[var(--muted)]">
                    {cfg.codec.toUpperCase()} {cfg.kbps} k{o && o.bytes ? ` · ${fmt(O.sent, { kib: num(o.bytes / 1024) })}` : ""}
                  </span>
                  {o?.state === "retrying" && o.error ? (
                    <span className="block break-words text-xs text-[var(--warning)]">
                      {engineError(o.error)}{o.retry ? ` · ${fmt(B.state.retryAt, { time: clock(o.retry) })}` : ""}
                    </span>
                  ) : null}
                  {o && o.drops > 0 ? <span className="block text-xs text-[var(--warning)]">{fmt(O.drops, { n: o.drops })}</span> : null}
                </span>
                <Chip size="sm" variant="soft" color={st.tone} data-testid={`booth-output-state-${cfg.id}`}>{st.label}</Chip>
              </div>
            );
          })}
        </Card.Content>
      </Card>
    </div>
  );
}

function TitleCard({ current, settings, onSaved }: { current: string; settings: Settings; onSaved: () => void }) {
  const [title, setTitle] = useState(current);
  const [file, setFile] = useState(settings.titleFile ?? "");
  useEffect(() => setFile(settings.titleFile ?? ""), [settings.titleFile]);
  const send = async () => {
    try {
      await api.title(title);
      toast.success(O.titleSent);
      onSaved();
    } catch (e) {
      toast.danger(B.failed, { description: errorText(e) });
    }
  };
  const fixed = !!settings.titleFixed;
  // Going manual keeps what is shown now, ready to be edited; going automatic brings the song back at once.
  const choose = async (mode: "auto" | "manual") => {
    const text = mode === "manual" ? current : settings.title ?? "";
    try {
      await api.title(text, mode === "manual");
      setTitle(text);
      toast.success(mode === "manual" ? O.titleIsManual : O.titleIsAuto);
      onSaved();
    } catch (e) {
      toast.danger(B.failed, { description: errorText(e) });
    }
  };
  const canBrowse = !!window.cabinaPickFile;
  const phone = useOnPhone();
  const saveFile = async (path = file) => {
    try {
      await api.save({ ...settings, titleFile: path.trim() });
      toast.success(B.saved);
      onSaved();
    } catch (e) {
      toast.danger(B.failed, { description: errorText(e) });
    }
  };
  // A file chosen in the dialog is saved at once; one typed waits for «Guardar».
  const browse = async () => {
    const chosen = await pickFile(file.trim());
    if (chosen) {
      setFile(chosen);
      await saveFile(chosen);
    }
  };
  return (
    <Card>
      <Card.Header className="flex flex-row flex-wrap items-baseline gap-2">
        <Card.Title className="min-w-0 flex-1">{O.title}</Card.Title>
        <span className="min-w-0 break-words text-sm text-[var(--muted)]" data-testid="booth-title-now">{current}</span>
      </Card.Header>
      <Card.Content className="flex flex-col gap-3">
        <Choice value={fixed ? "manual" : "auto"} onChange={(k) => void choose(k)} aria-label={O.title} className="flex flex-wrap gap-2">
          <ToggleButton id="auto" data-testid="booth-title-auto">{O.titleAuto}</ToggleButton>
          <ToggleButton id="manual" data-testid="booth-title-manual">{O.titleManual}</ToggleButton>
        </Choice>
        <p className="text-xs text-[var(--muted)]">{fixed ? O.titleManualHelp : O.titleAutoHelp}</p>
        <form className="flex flex-wrap items-end gap-2" onSubmit={(e) => { e.preventDefault(); void send(); }}>
          <TextField value={title} onChange={setTitle} aria-label={O.title} className="min-w-0 flex-1 basis-56">
            <Input placeholder={O.titlePlaceholder} data-testid="booth-title" />
          </TextField>
          <Button type="submit" variant="secondary"><Send size={14} aria-hidden />{O.send}</Button>
        </form>
        {phone || fixed ? null : <form className="flex flex-wrap items-end gap-2" onSubmit={(e) => { e.preventDefault(); void saveFile(); }}>
          <TextField value={file} onChange={setFile} className="min-w-0 flex-1 basis-56">
            <Label className="text-xs">{O.titleFile}</Label>
            <Input placeholder={O.titleFilePlaceholder} spellCheck={false} />
          </TextField>
          {canBrowse ? (
            <Button variant="secondary" onPress={() => void browse()} data-testid="booth-title-browse">
              <FolderOpen size={14} aria-hidden />{O.browse}
            </Button>
          ) : null}
          <Button type="submit" variant="ghost" isDisabled={file.trim() === (settings.titleFile ?? "")}>{B.save}</Button>
        </form>}
      </Card.Content>
    </Card>
  );
}
