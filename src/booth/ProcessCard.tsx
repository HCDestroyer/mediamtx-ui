import { Card, ToggleButton, toast } from "@heroui/react";
import { Gauge } from "lucide-react";
import { api, type Air, type Process, type Settings } from "./api";
import { B, errorText, num } from "./common";
import { Meters } from "./Meters";
import { Choice } from "../components/Choice";
import { SwitchField } from "../components/SwitchField";

const P = B.process;

const TARGETS = { soft: -19, normal: -16, loud: -14 } as const;
type Target = keyof typeof TARGETS;
const NAMES = Object.keys(TARGETS) as Target[];

type Props = { air: Air; running: boolean; settings: Settings; onSaved: () => void };

/** What is done to the sound on its way to the air, and what comes out. */
export function ProcessCard({ air, running, settings, onSaved }: Props) {
  const set = settings.process ?? {};
  const change = async (p: Partial<Process>) => {
    try {
      await api.save({ ...settings, process: { ...set, ...p } });
      onSaved();
    } catch (e) {
      toast.danger(B.failed, { description: errorText(e) });
    }
  };
  const target = NAMES.find((n) => TARGETS[n] === (set.target || TARGETS.normal)) ?? null;
  return (
    <Card data-testid="booth-process">
      <Card.Header className="flex flex-row items-center gap-2">
        <Gauge size={16} aria-hidden className="text-[var(--muted)]" />
        <Card.Title>{P.title}</Card.Title>
      </Card.Header>
      <Card.Content className="flex flex-col gap-4">
        <p className="text-sm text-[var(--muted)]">{P.help}</p>
        <SwitchField label={P.level} help={P.levelHelp} isSelected={!!set.level} onChange={(v) => void change({ level: v })} />
        {set.level ? (
          <div className="flex flex-col gap-2">
            <Choice value={target ?? "normal"} onChange={(t: Target) => void change({ target: TARGETS[t] })} aria-label={P.target} className="flex flex-wrap gap-2">
              {NAMES.map((t) => <ToggleButton key={t} id={t} data-testid={`booth-target-${t}`}>{P.targets[t]}</ToggleButton>)}
            </Choice>
            <p className="text-xs text-[var(--muted)]">{target ? P.targetHelp[target] : `${num(set.target ?? 0, 1)} LUFS`}</p>
          </div>
        ) : null}
        <SwitchField label={P.limit} help={set.noLimit ? P.noLimit : P.limitHelp} isSelected={!set.noLimit} onChange={(v) => void change({ noLimit: !v })} />
        {running ? (
          <div className="flex flex-col gap-3 border-t border-[var(--border)] pt-4">
            <Meters levels={air.levels ?? []} clip={false} />
            <dl className="flex flex-wrap gap-x-8 gap-y-2 text-sm">
              <Figure name={P.now} value={air.lufs <= -70 ? P.silence : `${num(air.lufs, 1)} LUFS`} testId="booth-air-lufs" />
              {set.level ? <Figure name={P.gain} value={signed(air.gain)} testId="booth-air-gain" /> : null}
              {!set.noLimit ? <Figure name={P.limited} value={signed(-air.limited)} testId="booth-air-limited" /> : null}
            </dl>
          </div>
        ) : null}
      </Card.Content>
    </Card>
  );
}

function signed(db: number): string {
  return Math.abs(db) < 0.05 ? P.idle : `${db > 0 ? "+" : ""}${num(db, 1)} dB`;
}

function Figure({ name, value, testId }: { name: string; value: string; testId: string }) {
  return (
    <div className="flex min-w-32 flex-col">
      <dt className="text-xs text-[var(--muted)]">{name}</dt>
      <dd className="font-semibold tabular-nums" data-testid={testId}>{value}</dd>
    </div>
  );
}
