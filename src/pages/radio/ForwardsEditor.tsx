import { useState } from "react";
import { Button, Input, Label, TextField } from "@heroui/react";
import { Eye, EyeOff, Plus, Trash2 } from "lucide-react";
import type { RadioForward } from "../../core/agent/radio";
import { SwitchField } from "../../components/SwitchField";
import { fmt } from "../../i18n/es";
import { Field, R } from "./common";

const F = R.form;

function nextId(list: readonly RadioForward[]): string {
  for (let n = 1; ; n++) if (!list.some((f) => f.id === `fw${n}`)) return `fw${n}`;
}

/** The destinations a station pushes its audio to. */
export function ForwardsEditor({ value, onChange }: { value: readonly RadioForward[]; onChange: (v: RadioForward[]) => void }) {
  const set = (i: number, patch: Partial<RadioForward>) => onChange(value.map((f, j) => (j === i ? { ...f, ...patch } : f)));
  return (
    <section className="flex flex-col gap-3">
      <div>
        <h3 className="font-semibold">{F.forwards}</h3>
        <p className="text-xs text-[var(--muted)]">{F.forwardsHelp}</p>
      </div>
      {value.length ? (
        <ul className="flex flex-col gap-3">
          {value.map((fw, i) => (
            <li key={fw.id}>
              <ForwardRow fw={fw} onChange={(p) => set(i, p)} onRemove={() => onChange(value.filter((_, j) => j !== i))} />
            </li>
          ))}
        </ul>
      ) : null}
      <div>
        <Button variant="secondary" isDisabled={value.length >= 10} data-testid="radio-form-add-forward"
          onPress={() => onChange([...value, { id: nextId(value), name: "", url: "", user: "source", password: "" }])}>
          <Plus size={16} aria-hidden /> {F.addForward}
        </Button>
      </div>
    </section>
  );
}

function ForwardRow({ fw, onChange, onRemove }: { fw: RadioForward; onChange: (p: Partial<RadioForward>) => void; onRemove: () => void }) {
  const [show, setShow] = useState(false);
  return (
    <div className="grid gap-3 rounded-2xl border border-[var(--border)] p-3 sm:grid-cols-2">
      <Field label={F.forwardName} value={fw.name ?? ""} onChange={(v) => onChange({ name: v })} placeholder={F.forwardNamePlaceholder} />
      <Field label={F.forwardUrl} value={fw.url} onChange={(v) => onChange({ url: v.trim() })} mode="url" placeholder="http://radio.example:8000/live"
        testId={`radio-forward-url-${fw.id}`} />
      <Field label={F.forwardUser} value={fw.user ?? ""} onChange={(v) => onChange({ user: v.replace(/[:\s]/g, "") })} placeholder="source" />
      <div className="flex items-end gap-2">
        <TextField value={fw.password} onChange={(v) => onChange({ password: v.replace(/[\r\n]/g, "") })} className="min-w-0 flex-1">
          <Label>{F.forwardPassword}</Label>
          <Input fullWidth type={show ? "text" : "password"} autoCapitalize="none" autoCorrect="off" spellCheck={false} className="font-mono"
            data-testid={`radio-forward-password-${fw.id}`} />
        </TextField>
        <Button isIconOnly variant="ghost" aria-label={show ? F.hidePassword : F.showPassword} onPress={() => setShow((v) => !v)}>
          {show ? <EyeOff size={16} aria-hidden /> : <Eye size={16} aria-hidden />}
        </Button>
      </div>
      <div className="flex flex-wrap items-center justify-between gap-2 sm:col-span-2">
        <SwitchField label={F.forwardPaused} isSelected={Boolean(fw.disabled)} onChange={(v) => onChange({ disabled: v })} />
        <Button variant="ghost" onPress={onRemove} aria-label={fmt(F.removeForward, { name: fw.name || fw.url || fw.id })}>
          <Trash2 size={16} aria-hidden /> {R.stations.remove}
        </Button>
      </div>
    </div>
  );
}
