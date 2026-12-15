import { useMemo, useState } from "react";
import { Button, Checkbox, FieldError, Input, Label, ListBox, Select, TextField, useOverlayState } from "@heroui/react";
import { SlidersHorizontal } from "lucide-react";
import type { AddressOption } from "../core/addressHelp";
import { addressKind, applyOptions, checkOptionValue, optionsFor, readOptions, splitAddress, type AddressSide } from "../core/addressOptions";
import { fmt, t } from "../i18n/es";
import { ResponsiveOverlay } from "./ResponsiveOverlay";

type Values = Record<string, string | null | undefined>;

/** The button next to an address field that opens its options window. */
export function AddressOptionsButton({ url, side, index, onChange }: { url: string; side: AddressSide; index: number; onChange: (url: string) => void }) {
  const state = useOverlayState();
  return (
    <>
      <Button isIconOnly size="sm" variant="ghost" aria-label={fmt(t.addressOptions.openN, { n: index + 1 })} onPress={state.open} className="shrink-0">
        <SlidersHorizontal size={14} aria-hidden />
      </Button>
      {state.isOpen ? <AddressOptionsBody state={state} url={url} side={side} onApply={onChange} /> : null}
    </>
  );
}

function AddressOptionsBody({ state, url, side, onApply }: { state: ReturnType<typeof useOverlayState>; url: string; side: AddressSide; onApply: (url: string) => void }) {
  const kind = addressKind(url, side);
  const options = useMemo(() => optionsFor(url, side), [url, side]);
  const initial = useMemo<Values>(() => {
    const found = readOptions(url);
    const v: Values = {};
    for (const o of options) v[o.name] = o.name in found ? found[o.name] : undefined;
    return v;
  }, [url, options]);
  const [values, setValues] = useState<Values>(initial);
  const known = new Set(options.map((o) => o.name));
  const others = splitAddress(url).options.filter((o) => !known.has(o.key));
  const problems = options.map((o) => checkOptionValue(o, values[o.name]));
  const changed = options.some((o) => values[o.name] !== initial[o.name]);
  // Untouched, the address stays exactly as it was written (repeated keys and all).
  const result = changed ? applyOptions(url, values) : url;
  const set = (name: string, v: string | null | undefined) => setValues((prev) => ({ ...prev, [name]: v }));

  const apply = () => {
    if (problems.some(Boolean)) return;
    if (result !== url) onApply(result);
    state.close();
  };

  const trimmed = url.trim();
  const sideText = side === "input" ? t.addressOptions.sideInput : t.addressOptions.sideOutput;

  return (
    <ResponsiveOverlay
      state={state}
      title={t.addressOptions.title}
      footer={
        <Button variant="primary" onPress={apply} isDisabled={!kind || problems.some(Boolean)}>
          {t.addressOptions.apply}
        </Button>
      }
    >
      <div className="flex flex-col gap-4">
        {!trimmed ? (
          <p className="text-sm text-[var(--muted)]">{t.addressOptions.noAddress}</p>
        ) : !kind ? (
          <p role="alert" className="text-sm text-[var(--warning)]">{fmt(t.addressOptions.unsupported, { side: sideText })}</p>
        ) : (
          <>
            <p className="text-sm text-[var(--muted)]">{t.addressOptions.intro}</p>
            <div className="flex flex-col gap-1 rounded-xl bg-[var(--surface-secondary)] px-3 py-2 text-sm">
              <span className="text-xs text-[var(--muted)]">{t.addressOptions.kind}: {kind.title}</span>
              <span className="text-xs text-[var(--muted)]">{t.addressOptions.preview}</span>
              <code className="break-all font-mono text-xs">{result}</code>
            </div>
            {options.length === 0 ? <p className="text-sm text-[var(--muted)]">{t.addressOptions.noOptions}</p> : null}
            {options.map((o, i) => (
              <OptionField key={o.name} option={o} value={values[o.name]} problem={problems[i] ?? null} onChange={(v) => set(o.name, v)} />
            ))}
          </>
        )}
        {kind && others.length > 0 ? (
          <div className="flex flex-col gap-1">
            <span className="text-sm font-medium">{t.addressOptions.otherTitle}</span>
            <p className="text-xs text-[var(--muted)]">{t.addressOptions.otherHelp}</p>
            <ul className="flex flex-wrap gap-1">
              {others.map((o, i) => (
                <li key={`${o.key}-${i}`}>
                  <code className="rounded bg-[var(--surface-secondary)] px-1.5 py-0.5 font-mono text-xs">{o.value === null ? o.key : `${o.key}=${o.value}`}</code>
                </li>
              ))}
            </ul>
          </div>
        ) : null}
      </div>
    </ResponsiveOverlay>
  );
}

function OptionHelp({ option }: { option: AddressOption }) {
  return (
    <p className="text-xs text-[var(--muted)]">
      <code className="font-mono">#{option.name}</code> · {option.text}
      {option.control.type === "number" || option.control.type === "text" ? ` ${t.addressOptions.accepts}: ${option.values}.` : ""}
      {option.fallback ? ` ${t.addressOptions.fallback}: ${option.fallback}.` : ""}
    </p>
  );
}

function OptionField({ option, value, problem, onChange }: { option: AddressOption; value: string | null | undefined; problem: string | null; onChange: (v: string | null | undefined) => void }) {
  const c = option.control;
  const message =
    problem === "range" && c.type === "number"
      ? fmt(t.addressOptions.problems.range, { min: c.min, max: c.max })
      : problem
        ? t.addressOptions.problems[problem as keyof typeof t.addressOptions.problems]
        : undefined;

  if (c.type === "flag" || c.type === "toggle") {
    const checked = c.type === "flag" ? value !== undefined : value === c.on || (value === undefined && !!c.defaultOn);
    const toggle = (on: boolean) => {
      if (c.type === "flag") onChange(on ? (value === undefined ? null : value) : undefined);
      else onChange(on ? c.on : c.off);
    };
    return (
      <div className="flex flex-col gap-1">
        <Checkbox isSelected={checked} onChange={toggle}>
          <Checkbox.Content className="flex items-center gap-2">
            <Checkbox.Control>
              <Checkbox.Indicator />
            </Checkbox.Control>
            <Label className="text-sm font-medium">{option.label}</Label>
          </Checkbox.Content>
        </Checkbox>
        <OptionHelp option={option} />
      </div>
    );
  }

  if (c.type === "choice") {
    // A value outside the list stays selectable, so opening and applying never changes it.
    const choices = value && !c.choices.includes(value) ? [...c.choices, value] : c.choices;
    const empty = option.fallback ? fmt(t.addressOptions.defaultChoiceN, { v: option.fallback }) : t.addressOptions.defaultChoice;
    return (
      <div className="flex flex-col gap-1">
        <Select
          selectedKey={value ?? "__default"}
          onSelectionChange={(key) => onChange(key === "__default" || key === null ? undefined : String(key))}
          aria-label={option.label}
        >
          <Label className="text-sm font-medium">{option.label}</Label>
          <Select.Trigger>
            <Select.Value />
            <Select.Indicator />
          </Select.Trigger>
          <Select.Popover>
            <ListBox>
              <ListBox.Item id="__default" textValue={empty}>{empty}</ListBox.Item>
              {choices.map((choice) => (
                <ListBox.Item key={choice} id={choice} textValue={choice}>{choice}</ListBox.Item>
              ))}
            </ListBox>
          </Select.Popover>
        </Select>
        <OptionHelp option={option} />
      </div>
    );
  }

  return (
    <div className="flex flex-col gap-1">
      <TextField value={value ?? ""} onChange={(v) => onChange(v === "" ? undefined : v)} isInvalid={!!message}>
        <Label className="text-sm font-medium">{option.label}</Label>
        <Input
          autoCapitalize="none" autoCorrect="off" spellCheck={false} autoComplete="off"
          inputMode={c.type === "number" ? "numeric" : undefined}
          placeholder={option.fallback ? fmt(t.addressOptions.defaultChoiceN, { v: option.fallback }) : ""}
          className="font-mono"
        />
        <FieldError>{message}</FieldError>
      </TextField>
      <OptionHelp option={option} />
    </div>
  );
}
