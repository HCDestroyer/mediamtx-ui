import { useState } from "react";
import { FieldError, Input, Label, ListBox, Select, TextField } from "@heroui/react";
import { COMMON_LANGUAGES, isLanguageCode, LANG_NONE, languageLabel } from "../core/agent/languages";
import { fmt, t } from "../i18n/es";

const FOLLOW = "__follow";
const OTHER = "__other";

interface Props {
  /** "" follows (the source, or what `followLabel` says), "none" announces none (output only), or a 3-letter code. */
  value: string;
  onChange: (value: string) => void;
  /** output: the language the output announces ("Sale como"); match: the language a stream is looked for by ("Busca"). */
  mode: "output" | "match";
  /** What the source brings, to name the "follow" choice: a code, null when it brings none, undefined when unknown. */
  source?: string | null;
  /** Language announced when the source brings none and nothing is chosen (the stream's "Busca" language). */
  fallback?: string;
  /** Label of the "follow" choice when it is not the source (a per-input list follows the structure). */
  followLabel?: string;
  label: string;
  ariaLabel: string;
  isDisabled?: boolean;
  error?: string;
  className?: string;
  testId?: string;
}

/**
 * Picks an ISO 639-2 language from a list of the usual ones, with "Otro código…" for any other. In output mode the
 * first choice follows the source and says what the source brings; "Sin idioma" removes the language.
 */
export function LanguageSelect({ value, onChange, mode, source, fallback, followLabel, label, ariaLabel, isDisabled, error, className, testId }: Props) {
  const code = value.trim().toLowerCase();
  const known = code === "" || code === LANG_NONE || (COMMON_LANGUAGES as readonly string[]).includes(code);
  // "Otro código…" stays open while its code is being typed, even before it is a valid code.
  const [typing, setTyping] = useState(!known);
  const followText = mode === "match"
    ? t.services.form.langAny
    : followLabel ?? (source === undefined ? t.services.form.langFollow : source ? fmt(t.services.form.langFollowIs, { lang: languageLabel(source) })
      : fallback ? fmt(t.services.form.langFollowFallback, { lang: languageLabel(fallback) }) : t.services.form.langFollowNone);
  const selected = typing ? OTHER : code === "" ? FOLLOW : code;
  return (
    <div className={`flex flex-wrap items-start gap-2 ${className ?? ""}`} data-testid={testId}>
      <Select
        className="w-52"
        selectedKey={selected}
        isDisabled={isDisabled}
        isInvalid={!!error && !typing}
        aria-label={ariaLabel}
        onSelectionChange={(key) => {
          const k = String(key);
          if (k === OTHER) {
            setTyping(true);
            return;
          }
          setTyping(false);
          onChange(k === FOLLOW ? "" : k);
        }}
      >
        <Label className="text-xs text-[var(--muted)]">{label}</Label>
        <Select.Trigger>
          <Select.Value />
          <Select.Indicator />
        </Select.Trigger>
        <Select.Popover>
          <ListBox>
            <ListBox.Item id={FOLLOW} textValue={followText}>{followText}</ListBox.Item>
            {mode === "output" ? <ListBox.Item id={LANG_NONE} textValue={t.services.form.langNone}>{t.services.form.langNone}</ListBox.Item> : null}
            {COMMON_LANGUAGES.map((c) => (
              <ListBox.Item key={c} id={c} textValue={languageLabel(c)}>{languageLabel(c)}</ListBox.Item>
            ))}
            <ListBox.Item id={OTHER} textValue={t.services.form.langOther}>{t.services.form.langOther}</ListBox.Item>
          </ListBox>
        </Select.Popover>
      </Select>
      {typing ? (
        <TextField
          className="w-28"
          value={code === LANG_NONE ? "" : code}
          onChange={(v) => onChange(v.trim().toLowerCase())}
          isDisabled={isDisabled}
          isInvalid={!!error || (code !== "" && !isLanguageCode(code))}
          aria-label={`${ariaLabel}: ${t.services.form.langOtherLabel}`}
        >
          <Label className="text-xs text-[var(--muted)]">{t.services.form.langOtherLabel}</Label>
          <Input autoCapitalize="none" spellCheck={false} maxLength={3} placeholder={t.services.form.langPlaceholder} />
          <FieldError>{error ?? t.services.errors["lang-invalid"]}</FieldError>
        </TextField>
      ) : null}
    </div>
  );
}
