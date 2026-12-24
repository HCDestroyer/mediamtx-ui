import { useState } from "react";
import { ToggleButton } from "@heroui/react";
import { RECORD_DAYS, recordedBytes, type RadioRecord } from "../../core/agent/radio";
import { humanBytes } from "../../core/agent/service";
import { Choice } from "../../components/Choice";
import { SwitchField } from "../../components/SwitchField";
import { fmt } from "../../i18n/es";
import { Field, R } from "./common";

const F = R.form;
const DAYS = ["7", "30", "60", "90"] as const;

const whole = (v: string, n: number) => Number.parseInt(v.replace(/\D/g, "").slice(0, n) || "0", 10);

/** Whether a station records its air, for how long the files stay and how much they may take. */
export function RecordEditor({ value, kbps, onChange }: { value: RadioRecord | undefined; kbps: number; onChange: (v: RadioRecord) => void }) {
  const rec: RadioRecord = value ?? { on: false };
  const days = rec.days || RECORD_DAYS;
  const [other, setOther] = useState(!(DAYS as readonly string[]).includes(String(days)));
  const [text, setText] = useState(String(days));
  const set = (patch: Partial<RadioRecord>) => onChange({ ...rec, ...patch });
  return (
    <section className="flex flex-col gap-3" data-testid="radio-record">
      <div>
        <h3 className="font-semibold">{F.record}</h3>
        <p className="text-xs text-[var(--muted)]">{F.recordHelp}</p>
      </div>
      <SwitchField label={F.recordOn} isSelected={rec.on} onChange={(on) => set({ on })} />
      {rec.on ? (
        <>
          <div className="flex flex-col gap-2">
            <span className="text-sm font-medium">{F.recordDays}</span>
            <Choice value={other ? "other" : String(days)} aria-label={F.recordDays} className="flex flex-wrap gap-2"
              onChange={(v) => {
                setOther(v === "other");
                if (v === "other") setText(String(days));
                else set({ days: Number(v) });
              }}>
              {[
                ...DAYS.map((d) => <ToggleButton key={d} id={d} data-testid={`radio-record-days-${d}`}>{F.recordDaysOptions[d]}</ToggleButton>),
                <ToggleButton key="other" id="other">{F.recordDaysOther}</ToggleButton>,
              ]}
            </Choice>
            <p className="text-xs text-[var(--muted)]">{fmt(F.recordSize, { kbps, days, size: humanBytes(recordedBytes(kbps, days)) })}</p>
          </div>
          <div className="grid gap-4 sm:grid-cols-2">
            {other ? (
              <Field label={F.recordDaysValue} value={text} mode="numeric" placeholder={String(RECORD_DAYS)}
                onChange={(v) => { const n = Math.min(3650, whole(v, 4)); setText(n ? String(n) : ""); set({ days: n }); }} />
            ) : null}
            <Field label={F.recordMax} value={rec.maxGB ? String(rec.maxGB) : ""} help={F.recordMaxHelp} mode="numeric" placeholder="0"
              onChange={(v) => set({ maxGB: whole(v, 5) })} />
          </div>
          <SwitchField label={F.recordHold} isSelected={Boolean(rec.hold)} onChange={(hold) => set({ hold })} />
        </>
      ) : null}
    </section>
  );
}
