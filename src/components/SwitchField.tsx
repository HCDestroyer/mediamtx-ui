import { useId, type ReactNode } from "react";
import { Spinner, Switch } from "@heroui/react";
import { Lock } from "lucide-react";
import { t } from "../i18n/es";

interface Props {
  label: ReactNode;
  /** Text under the label that explains what the switch does. */
  help?: ReactNode;
  isSelected: boolean;
  onChange: (value: boolean) => void;
  isDisabled?: boolean;
  /** Why it is locked. Shown whenever the switch is disabled, so a locked switch is never a mystery. */
  disabledReason?: string;
  /** A change is being applied: the switch is held and shows a spinner. */
  isPending?: boolean;
  ariaLabel?: string;
  className?: string;
}

/**
 * A switch that always says what state it is in and, when it cannot be used, why. It shows "Activado" or
 * "Desactivado" next to the label, dims and locks while a change is being applied, and prints the reason under it.
 */
export function SwitchField({ label, help, isSelected, onChange, isDisabled, disabledReason, isPending, ariaLabel, className }: Props) {
  const id = useId();
  const locked = Boolean(isDisabled) || Boolean(isPending);
  const reason = isDisabled ? disabledReason : undefined;
  const described = [help ? `${id}-help` : "", reason ? `${id}-why` : ""].filter(Boolean).join(" ") || undefined;
  return (
    <div className={`flex flex-col gap-1 ${className ?? ""}`}>
      <Switch
        isSelected={isSelected}
        onChange={onChange}
        isDisabled={locked}
        aria-label={ariaLabel ?? (typeof label === "string" ? label : undefined)}
        aria-describedby={described}
        className={`w-full flex-row items-center gap-3 ${locked ? "opacity-60" : ""}`}
      >
        {/* Everything lives inside the content label so a click anywhere on the row (track, thumb, text, state) toggles. */}
        <Switch.Content className="flex w-full flex-row items-center gap-3">
          <Switch.Control>
            <Switch.Thumb />
          </Switch.Control>
          <span className="flex items-center gap-2 text-sm font-medium">
            {label}
            {isPending ? <Spinner size="sm" aria-label={t.common.applying} /> : null}
          </span>
          <span className={`ml-auto text-xs ${isSelected ? "text-[var(--success)]" : "text-[var(--muted)]"}`} aria-hidden>
            {isSelected ? t.common.on : t.common.off}
          </span>
        </Switch.Content>
      </Switch>
      {help ? (
        <p id={`${id}-help`} className="text-xs text-[var(--muted)]">
          {help}
        </p>
      ) : null}
      {reason ? (
        <p id={`${id}-why`} role="note" className="flex items-start gap-1.5 text-xs text-[var(--warning)]">
          <Lock size={12} aria-hidden className="mt-0.5 shrink-0" />
          {reason}
        </p>
      ) : null}
    </div>
  );
}

/** The reason a button is disabled, in plain sight under or next to it. Renders nothing when there is none. */
export function WhyDisabled({ reason, className }: { reason?: string | null; className?: string }) {
  if (!reason) return null;
  return (
    <p role="note" className={`flex items-start gap-1.5 text-xs text-[var(--warning)] ${className ?? ""}`}>
      <Lock size={12} aria-hidden className="mt-0.5 shrink-0" />
      {reason}
    </p>
  );
}
