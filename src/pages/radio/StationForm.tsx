import { useRef, useState } from "react";
import { Button, Input, Label, TextField, ToggleButton, toast, type UseOverlayStateReturn } from "@heroui/react";
import { Eye, EyeOff, Music, Plus, RefreshCw, Trash2, Upload } from "lucide-react";
import { mountOf, newPassword, type RadioApi, type RadioInput, type RadioStation, type RadioStationView } from "../../core/agent/radio";
import { Choice } from "../../components/Choice";
import { ForwardsEditor } from "./ForwardsEditor";
import { OutputsEditor } from "./OutputsEditor";
import { RecordEditor } from "./RecordEditor";
import { ResponsiveOverlay } from "../../components/ResponsiveOverlay";
import { SwitchField } from "../../components/SwitchField";
import { fmt } from "../../i18n/es";
import { Field, R, errorText } from "./common";

const F = R.form;
const HOLD_MAX = 20 << 20;
const SILENCES = ["0", "10", "30", "60", "120"] as const;

function readBase64(file: File): Promise<string> {
  return new Promise((resolve, reject) => {
    const r = new FileReader();
    r.onload = () => resolve(String(r.result).replace(/^data:[^,]*,/, ""));
    r.onerror = () => reject(r.error);
    r.readAsDataURL(file);
  });
}

/** A new station starts with the base studio; a booth over it is one button away. */
function blank(): RadioStation {
  return { id: "", name: "", genre: "", description: "", url: "", silenceSec: 30,
    inputs: [{ id: "main", name: F.defaultInput, password: newPassword(), priority: 0 }] };
}

function nextInputId(inputs: readonly RadioInput[]): string {
  for (let n = 2; ; n++) if (!inputs.some((i) => i.id === `cabina${n}`)) return `cabina${n}`;
}

export function StationForm({ api, state, station, others, transcode, onSaved }: {
  api: RadioApi; state: UseOverlayStateReturn; station: RadioStationView | null; others: readonly RadioStationView[]; transcode: boolean;
  onSaved: () => void;
}) {
  const editing = Boolean(station);
  const [s, setS] = useState<RadioStation>(() => {
    if (!station) return blank();
    // Only the station itself goes back: the server refuses the view's own fields (live state, addresses).
    const { live: _live, links: _links, outputsLive: _outputsLive, listenPath: _listenPath, outputPaths: _outputPaths, recording: _recording, ...rest } = station;
    return { ...rest, inputs: rest.inputs.map((i) => ({ ...i })) };
  });
  const [mountTouched, setMountTouched] = useState(editing);
  const [maxText, setMaxText] = useState(station?.maxListeners ? String(station.maxListeners) : "");
  const [busy, setBusy] = useState(false);
  const [uploading, setUploading] = useState(false);
  const [error, setError] = useState("");
  const file = useRef<HTMLInputElement>(null);

  const set = (patch: Partial<RadioStation>) => setS((x) => ({ ...x, ...patch }));
  const setInput = (i: number, patch: Partial<RadioInput>) => setS((x) => ({ ...x, inputs: x.inputs.map((v, j) => (j === i ? { ...v, ...patch } : v)) }));
  const addInput = () => setS((x) => {
    const top = Math.max(0, ...x.inputs.map((i) => i.priority));
    const id = nextInputId(x.inputs);
    return { ...x, inputs: [...x.inputs, { id, name: fmt(F.boothInput, { n: id.replace("cabina", "") }), password: newPassword(), priority: top + 10 }] };
  });
  const removeInput = (i: number) => setS((x) => ({ ...x, inputs: x.inputs.filter((_, j) => j !== i) }));

  const save = async () => {
    setError("");
    const id = (s.id || mountOf(s.name)).trim();
    if (s.inputs.some((i) => i.url !== undefined && !i.url)) {
      setError(F.relayUrlMissing);
      return;
    }
    if (!editing && others.some((o) => o.id.toLowerCase() === id.toLowerCase())) {
      setError(F.mountTaken);
      return;
    }
    setBusy(true);
    try {
      const body: RadioStation = { ...s, id, maxListeners: Number.parseInt(maxText || "0", 10) || 0 };
      if (editing) await api.saveStation(body);
      else await api.addStation(body);
      toast.success(R.saved);
      onSaved();
      state.close();
    } catch (e) {
      setError(errorText(e));
    } finally {
      setBusy(false);
    }
  };

  const upload = async (f: File | undefined) => {
    if (!f || !station) return;
    if (f.size > HOLD_MAX) {
      toast.danger(F.holdTooBig);
      return;
    }
    setUploading(true);
    try {
      const r = await api.setHold(station.id, f.name, await readBase64(f));
      set({ hold: r.hold });
      toast.success(fmt(F.holdDone, { s: Math.round(r.seconds), format: r.format.toUpperCase() }));
      onSaved();
    } catch (e) {
      toast.danger(R.failed, { description: errorText(e) });
    } finally {
      setUploading(false);
      if (file.current) file.current.value = "";
    }
  };
  const removeHold = async () => {
    if (!station) return;
    try {
      await api.removeHold(station.id);
      set({ hold: "" });
      toast.success(F.holdRemoved);
      onSaved();
    } catch (e) {
      toast.danger(R.failed, { description: errorText(e) });
    }
  };

  return (
    <ResponsiveOverlay state={state} size="xl" title={editing ? F.edit : F.add}
      footer={<Button variant="primary" isPending={busy} onPress={() => void save()} data-testid="radio-form-save">{editing ? F.save : F.create}</Button>}>
      <div className="flex flex-col gap-5" data-testid="radio-form">
        <div className="grid gap-4 sm:grid-cols-2">
          <Field label={F.name} value={s.name} autoFocus={!editing} placeholder={F.namePlaceholder} testId="radio-form-name"
            onChange={(v) => set({ name: v, ...(mountTouched ? {} : { id: mountOf(v) }) })} />
          <Field label={F.mount} value={s.id} isDisabled={editing} help={F.mountHelp} placeholder="radio-ejemplo" testId="radio-form-mount"
            onChange={(v) => { setMountTouched(true); set({ id: v.replace(/[^A-Za-z0-9._-]/g, "").slice(0, 64) }); }} />
          <Field label={F.genre} value={s.genre ?? ""} onChange={(v) => set({ genre: v })} />
          <Field label={F.url} value={s.url ?? ""} onChange={(v) => set({ url: v })} mode="url" placeholder="https://" />
          <div className="sm:col-span-2">
            <Field label={F.description} value={s.description ?? ""} onChange={(v) => set({ description: v })} />
          </div>
          <Field label={F.maxListeners} value={maxText} onChange={(v) => setMaxText(v.replace(/\D/g, "").slice(0, 6))} help={F.maxListenersHelp} mode="numeric" placeholder="0" />
          <div className="flex flex-col gap-3">
            <SwitchField label={F.public} help={F.publicHelp} isSelected={Boolean(s.public)} onChange={(v) => set({ public: v })} />
            <SwitchField label={F.shortUrl} help={fmt(F.shortUrlHelp, { mount: s.id || "emisora" })} isSelected={Boolean(s.shortUrl)} onChange={(v) => set({ shortUrl: v })} />
            {editing ? <SwitchField label={F.disabled} help={F.disabledHelp} isSelected={Boolean(s.disabled)} onChange={(v) => set({ disabled: v })} /> : null}
          </div>
        </div>

        <section className="flex flex-col gap-3">
          <div>
            <h3 className="font-semibold">{F.inputs}</h3>
            <p className="text-xs text-[var(--muted)]">{F.inputsHelp}</p>
          </div>
          <ul className="flex flex-col gap-3">
            {s.inputs.map((input, i) => (
              <li key={i}>
                <InputRow input={input} canRemove={s.inputs.length > 1} onChange={(p) => setInput(i, p)} onRemove={() => removeInput(i)} />
              </li>
            ))}
          </ul>
          <div>
            <Button variant="secondary" onPress={addInput} isDisabled={s.inputs.length >= 20} data-testid="radio-form-add-input"><Plus size={16} aria-hidden /> {F.addInput}</Button>
          </div>
        </section>

        <SilenceChoice value={s.silenceSec ?? 0} onChange={(n) => set({ silenceSec: n })} />

        <RecordEditor value={s.record} kbps={station?.live.kbps || 128} onChange={(v) => set({ record: v })} />

        <OutputsEditor station={s.id || mountOf(s.name)} value={s.outputs ?? []} transcode={transcode} onChange={(v) => set({ outputs: v })} />

        <ForwardsEditor value={s.forwards ?? []} onChange={(v) => set({ forwards: v })} />

        <section className="flex flex-col gap-3">
          <div>
            <h3 className="font-semibold">{F.hold}</h3>
            <p className="text-xs text-[var(--muted)]">{F.holdHelp}</p>
          </div>
          <Field label={F.holdTitle} value={s.holdTitle ?? ""} onChange={(v) => set({ holdTitle: v })} placeholder={F.holdTitlePlaceholder} />
          {editing ? (
            <div className="flex flex-wrap items-center gap-2">
              {s.hold ? <span className="flex min-w-0 items-center gap-2 break-all text-sm"><Music size={16} aria-hidden className="shrink-0" /> {s.hold}</span> : null}
              {/* native: hidden file picker opened from a HeroUI Button; HeroUI has no file trigger */}
              <input ref={file} type="file" accept="audio/mpeg,audio/aac,audio/ogg,.mp3,.aac,.ogg,.opus" className="hidden" data-testid="radio-hold-file"
                onChange={(e) => void upload(e.target.files?.[0])} />
              <Button variant="secondary" isPending={uploading} onPress={() => file.current?.click()}>
                <Upload size={16} aria-hidden /> {uploading ? F.holdUploading : s.hold ? F.holdReplace : F.holdUpload}
              </Button>
              {s.hold ? <Button variant="ghost" onPress={() => void removeHold()}><Trash2 size={16} aria-hidden /> {F.holdRemove}</Button> : null}
            </div>
          ) : <p className="text-sm text-[var(--muted)]">{F.holdAfterCreate}</p>}
        </section>
        {error ? <p role="alert" className="text-sm text-[var(--danger)]">{error}</p> : null}
      </div>
    </ResponsiveOverlay>
  );
}

/** How long the booth on the air may send silence; a value set elsewhere shows as its own option. */
function SilenceChoice({ value, onChange }: { value: number; onChange: (n: number) => void }) {
  const known = (SILENCES as readonly string[]).includes(String(value));
  return (
    <section className="flex flex-col gap-2">
      <div>
        <h3 className="font-semibold">{F.silence}</h3>
        <p className="text-xs text-[var(--muted)]">{F.silenceHelp}</p>
      </div>
      <Choice value={String(value)} onChange={(v) => onChange(Number(v))} aria-label={F.silence} className="flex flex-wrap gap-2">
        {[
          ...SILENCES.map((n) => <ToggleButton key={n} id={n} data-testid={`radio-silence-${n}`}>{F.silenceOptions[n]}</ToggleButton>),
          ...(known ? [] : [<ToggleButton key="other" id={String(value)}>{fmt(F.silenceOther, { n: value })}</ToggleButton>]),
        ]}
      </Choice>
    </section>
  );
}

function InputRow({ input, canRemove, onChange, onRemove }: {
  input: RadioInput; canRemove: boolean; onChange: (p: Partial<RadioInput>) => void; onRemove: () => void;
}) {
  const [show, setShow] = useState(false);
  const relay = input.url !== undefined;
  return (
    <div className="grid gap-3 rounded-2xl border border-[var(--border)] p-3 sm:grid-cols-[1fr_7rem]">
      <div className="sm:col-span-2">
        <Choice value={relay ? "relay" : "booth"} aria-label={F.inputKind} className="flex flex-wrap gap-2"
          onChange={(k) => onChange(k === "relay" ? { url: input.url ?? "", password: "" } : { url: undefined, password: input.password || newPassword() })}>
          <ToggleButton id="booth">{F.kindBooth}</ToggleButton>
          <ToggleButton id="relay" data-testid={`radio-input-relay-${input.id}`}>{F.kindRelay}</ToggleButton>
        </Choice>
      </div>
      <Field label={F.inputName} value={input.name} onChange={(v) => onChange({ name: v })} placeholder={F.inputNamePlaceholder} />
      <TextField value={String(input.priority)} onChange={(v) => onChange({ priority: Number.parseInt(v.replace(/[^\d-]/g, "") || "0", 10) || 0 })}>
        <Label>{F.priority}</Label>
        <Input fullWidth inputMode="numeric" />
        <p className="text-xs text-[var(--muted)]">{F.priorityHelp}</p>
      </TextField>
      {relay ? (
        <div className="flex flex-wrap items-end gap-2 sm:col-span-2">
          <div className="min-w-0 flex-1 basis-52">
            <Field label={F.relayUrl} value={input.url ?? ""} onChange={(v) => onChange({ url: v.trim() })} help={F.relayUrlHelp} mode="url"
              placeholder="http://radio.example:8000/live" testId={`radio-relay-url-${input.id}`} />
          </div>
          {canRemove ? (
            <Button isIconOnly variant="ghost" aria-label={fmt(F.removeInput, { name: input.name || input.id })} onPress={onRemove}>
              <Trash2 size={16} aria-hidden />
            </Button>
          ) : null}
        </div>
      ) : (
      <div className="flex flex-wrap items-end gap-2 sm:col-span-2">
        <TextField value={input.password} onChange={(v) => onChange({ password: v.replace(/[:\s]/g, "") })} className="min-w-0 flex-1 basis-52">
          <Label>{F.password}</Label>
          <Input fullWidth type={show ? "text" : "password"} autoCapitalize="none" autoCorrect="off" spellCheck={false} className="font-mono" />
        </TextField>
        <Button isIconOnly variant="ghost" aria-label={show ? F.hidePassword : F.showPassword} onPress={() => setShow((v) => !v)}>
          {show ? <EyeOff size={16} aria-hidden /> : <Eye size={16} aria-hidden />}
        </Button>
        <Button variant="ghost" onPress={() => { onChange({ password: newPassword() }); setShow(true); }}><RefreshCw size={16} aria-hidden /> {F.newPassword}</Button>
        {canRemove ? (
          <Button isIconOnly variant="ghost" aria-label={fmt(F.removeInput, { name: input.name || input.id })} onPress={onRemove}>
            <Trash2 size={16} aria-hidden />
          </Button>
        ) : null}
      </div>
      )}
    </div>
  );
}
