import { Button, ToggleButton } from "@heroui/react";
import { Plus, Trash2, TriangleAlert } from "lucide-react";
import { OUTPUT_KBPS, outputName, type OutputCodec, type RadioOutput } from "../../core/agent/radio";
import { Choice } from "../../components/Choice";
import { SwitchField } from "../../components/SwitchField";
import { fmt } from "../../i18n/es";
import { Field, R } from "./common";

const F = R.form;
const CODECS: { id: OutputCodec; label: string }[] = [{ id: "aac", label: "AAC" }, { id: "opus", label: "Opus" }, { id: "mp3", label: "MP3" }];

/** The transcoded versions of a station. */
export function OutputsEditor({ station, value, transcode, onChange }: {
  station: string; value: readonly RadioOutput[]; transcode: boolean; onChange: (v: RadioOutput[]) => void;
}) {
  const set = (i: number, patch: Partial<RadioOutput>) => onChange(value.map((o, j) => (j === i ? { ...o, ...patch } : o)));
  return (
    <section className="flex flex-col gap-3">
      <div>
        <h3 className="font-semibold">{F.outputs}</h3>
        <p className="text-xs text-[var(--muted)]">{F.outputsHelp}</p>
      </div>
      {!transcode && value.length ? (
        <p className="flex items-start gap-2 text-sm text-[var(--warning)]"><TriangleAlert size={16} aria-hidden className="mt-0.5 shrink-0" /> {F.outputsNoFFmpeg}</p>
      ) : null}
      {value.length ? (
        <ul className="flex flex-col gap-3">
          {value.map((o, i) => (
            <li key={i}>
              <OutputRow station={station} out={o} onChange={(p) => set(i, p)} onRemove={() => onChange(value.filter((_, j) => j !== i))} />
            </li>
          ))}
        </ul>
      ) : null}
      <div>
        <Button variant="secondary" isDisabled={value.length >= 5} data-testid="radio-form-add-output"
          onPress={() => onChange([...value, { id: "", codec: "aac", kbps: 48 }])}>
          <Plus size={16} aria-hidden /> {F.addOutput}
        </Button>
      </div>
    </section>
  );
}

function OutputRow({ station, out, onChange, onRemove }: {
  station: string; out: RadioOutput; onChange: (p: Partial<RadioOutput>) => void; onRemove: () => void;
}) {
  const rates = OUTPUT_KBPS[out.codec];
  const pickCodec = (c: OutputCodec) => {
    const list = OUTPUT_KBPS[c];
    onChange({ codec: c, kbps: list.includes(out.kbps) ? out.kbps : list[Math.min(1, list.length - 1)] });
  };
  return (
    <div className="flex flex-col gap-3 rounded-2xl border border-[var(--border)] p-3">
      <div className="flex flex-col gap-1">
        <span className="text-xs font-medium text-[var(--muted)]">{F.outputCodec}</span>
        <Choice value={out.codec} onChange={(v) => pickCodec(v as OutputCodec)} aria-label={F.outputCodec} className="flex flex-wrap gap-2">
          {CODECS.map((c) => <ToggleButton key={c.id} id={c.id}>{c.label}</ToggleButton>)}
        </Choice>
      </div>
      <div className="flex flex-col gap-1">
        <span className="text-xs font-medium text-[var(--muted)]">{F.outputKbps}</span>
        <Choice value={String(out.kbps)} onChange={(v) => onChange({ kbps: Number(v) })} aria-label={F.outputKbps} className="flex flex-wrap gap-2">
          {[...(rates.includes(out.kbps) ? [] : [out.kbps]), ...rates].map((k) => <ToggleButton key={k} id={String(k)}>{k} kbps</ToggleButton>)}
        </Choice>
      </div>
      <Field label={F.outputMount} value={out.id} onChange={(v) => onChange({ id: v.trim() })} help={F.outputMountHelp}
        placeholder={`${station || "radio"}-${out.codec}${out.kbps}`} />
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="flex flex-wrap gap-4">
          <SwitchField label={F.outputMono} isSelected={Boolean(out.mono)} onChange={(v) => onChange({ mono: v })} />
          <SwitchField label={F.outputPaused} isSelected={Boolean(out.disabled)} onChange={(v) => onChange({ disabled: v })} />
        </div>
        <Button variant="ghost" onPress={onRemove} aria-label={fmt(F.removeOutput, { name: out.id || outputName(out, F.outputMono) })}>
          <Trash2 size={16} aria-hidden /> {R.stations.remove}
        </Button>
      </div>
    </div>
  );
}
