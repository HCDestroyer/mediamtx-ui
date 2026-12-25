import type { ReactNode } from "react";
import { Chip, Label, ListBox, Select, toast } from "@heroui/react";
import { Server } from "lucide-react";
import { AgentError } from "../../core/agent/api";
import { faultOf, platformOf, type RestreamStatus, type RestreamTargetState } from "../../core/agent/restream";
import { t } from "../../i18n/es";

export const X = t.restream;

/** What failed, in words: the server's codes have a text of their own, and the technical reason goes after it. */
export function errorText(e: unknown): string {
  const f = faultOf(e);
  if (f && X.errors[f.code]) return f.detail ? `${X.errors[f.code]} (${f.detail})` : X.errors[f.code]!;
  return e instanceof AgentError && e.detail ? e.detail : X.failed;
}

export function sayError(e: unknown) {
  toast.danger(X.failed, { description: errorText(e) });
}

/** A platform's tile: its letter on its colour. The name is always beside it. */
export function PlatformTile({ platform, size = 32 }: { platform: string; size?: number }) {
  const p = platformOf(platform);
  return (
    <span aria-hidden className="grid shrink-0 place-items-center rounded-lg font-bold text-white" style={{ background: p.color, width: size, height: size, fontSize: size * 0.45 }}>
      {p.id === "custom" ? <Server size={size * 0.55} /> : p.mark}
    </span>
  );
}

const STATE_COLOR = { off: "default", starting: "accent", live: "success", backup: "warning", failing: "danger" } as const;

export function StateChip({ status }: { status: RestreamStatus }) {
  return (
    <Chip size="sm" variant="soft" color={STATE_COLOR[status.state]} data-testid="restream-state">
      <span className={`size-1.5 rounded-full bg-current ${status.state === "live" ? "motion-safe:animate-pulse" : ""}`} aria-hidden />
      {X.states[status.state]}
    </Chip>
  );
}

const TARGET_COLOR = { off: "default", busy: "warning", waiting: "default", connecting: "accent", live: "success", retrying: "danger" } as const;

export function TargetChip({ state }: { state: RestreamTargetState["state"] }) {
  return <Chip size="sm" variant="soft" color={TARGET_COLOR[state]}>{X.targetStates[state]}</Chip>;
}

export function Pick({ label, value, onChange, options, help, placeholder, isDisabled, testId, hideLabel, className = "" }: {
  label: string; value: string; onChange: (v: string) => void; options: ReadonlyArray<readonly [string, string]>; help?: ReactNode;
  placeholder?: string; isDisabled?: boolean; testId?: string; hideLabel?: boolean; className?: string;
}) {
  return (
    <div className={`flex min-w-0 flex-col gap-1 ${className}`}>
      <Select fullWidth selectedKey={value || null} onSelectionChange={(k) => { if (k !== null) onChange(String(k)); }} isDisabled={isDisabled} placeholder={placeholder}
        aria-label={hideLabel ? label : undefined}>
        {hideLabel ? null : <Label>{label}</Label>}
        <Select.Trigger data-testid={testId}>
          <Select.Value className="truncate" />
          <Select.Indicator />
        </Select.Trigger>
        <Select.Popover>
          <ListBox>
            {options.map(([id, text]) => <ListBox.Item key={id} id={id} textValue={text}>{text}</ListBox.Item>)}
          </ListBox>
        </Select.Popover>
      </Select>
      {help ? <p className="text-xs text-[var(--muted)]">{help}</p> : null}
    </div>
  );
}

/** "18:30" today; with the day when it is another. */
export function whenText(iso: string, now = new Date()): string {
  const d = new Date(iso);
  const time = d.toLocaleTimeString("es", { hour: "2-digit", minute: "2-digit", hour12: false });
  if (d.toDateString() === now.toDateString()) return time;
  return `${d.toLocaleDateString("es", { weekday: "short", day: "numeric", month: "short" })} ${time}`;
}
