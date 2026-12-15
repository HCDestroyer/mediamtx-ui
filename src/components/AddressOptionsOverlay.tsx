import { useMemo, useState, type ReactNode } from "react";
import { Button, FieldError, Input, Label, ListBox, Select, TextField, useOverlayState } from "@heroui/react";
import { Settings } from "lucide-react";
import type { AddressOption } from "../core/addressHelp";
import {
  addressKind, applyOptions, checkOptionValue, groupOptions, optionsFor, readOptions, splitAddress, unusedBecause, type AddressSide, type OptionProblem,
} from "../core/addressOptions";
import { fmt, t } from "../i18n/es";
import { ResponsiveOverlay } from "./ResponsiveOverlay";
import { SwitchField } from "./SwitchField";
import { FormTabs, type FormTab } from "./FormTabs";

type Values = Record<string, string | null | undefined>;

/** The gear next to an address field that opens its options window. */
export function AddressOptionsButton({ url, side, index, onChange }: { url: string; side: AddressSide; index: number; onChange: (url: string) => void }) {
  const state = useOverlayState();
  return (
    <>
      <Button isIconOnly size="sm" variant="ghost" aria-label={fmt(t.addressOptions.openN, { n: index + 1 })} onPress={state.open} className="shrink-0">
        <Settings size={16} aria-hidden />
      </Button>
      {state.isOpen ? <AddressOptionsBody state={state} url={url} side={side} onApply={onChange} /> : null}
    </>
  );
}

const isSwitch = (o: AddressOption) => o.control.type === "flag" || o.control.type === "toggle";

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
  const problems = Object.fromEntries(options.map((o) => [o.name, checkOptionValue(o, values[o.name])]));
  const invalid = Object.values(problems).some(Boolean);
  const changed = options.some((o) => values[o.name] !== initial[o.name]);
  // Untouched, the address stays exactly as it was written (repeated keys and all).
  const result = changed ? applyOptions(url, values) : url;
  const set = (name: string, v: string | null | undefined) => setValues((prev) => ({ ...prev, [name]: v }));

  const apply = () => {
    if (invalid) return;
    if (result !== url) onApply(result);
    state.close();
  };

  const field = (o: AddressOption) => (
    <OptionField key={o.name} option={o} value={values[o.name]} problem={problems[o.name] ?? null} unused={unusedBecause(o, values)} onChange={(v) => set(o.name, v)} />
  );
  // One tab per subject (Conexión, Cifrado…) so a type with many options never becomes a long scroll.
  const tabs: FormTab[] = groupOptions(options).map(({ group, options: list }) => ({
    id: group,
    label: t.addressOptions.groups[group],
    invalid: list.some((o) => problems[o.name]),
    content: <OptionList options={list} field={field} />,
  }));
  if (others.length > 0) tabs.push({ id: "others", label: t.addressOptions.otherTab, content: <OtherOptions others={others} /> });
  const [tab, setTab] = useState(tabs[0]?.id ?? "");
  const sideText = side === "input" ? t.addressOptions.sideInput : t.addressOptions.sideOutput;

  return (
    <ResponsiveOverlay
      state={state}
      title={t.addressOptions.title}
      size="lg"
      footer={
        <Button variant="primary" onPress={apply} isDisabled={!kind || invalid}>
          {t.addressOptions.apply}
        </Button>
      }
    >
      <div className="mx-auto flex w-full max-w-xl flex-col gap-5">
        {!url.trim() ? (
          <p className="py-6 text-center text-sm text-[var(--muted)]">{t.addressOptions.noAddress}</p>
        ) : !kind ? (
          <p role="alert" className="py-6 text-center text-sm text-[var(--warning)]">{fmt(t.addressOptions.unsupported, { side: sideText })}</p>
        ) : (
          <>
            <div className="flex flex-col gap-2 rounded-xl border border-[var(--border)] bg-[var(--surface-secondary)] p-3">
              <div className="flex flex-wrap items-center justify-between gap-2">
                <span className="text-sm font-medium">{kind.title}</span>
                <span className="text-xs text-[var(--muted)]">{side === "input" ? t.addressOptions.inputBadge : t.addressOptions.outputBadge}</span>
              </div>
              <div className="flex flex-col gap-0.5">
                <span className="text-xs text-[var(--muted)]">{t.addressOptions.preview}</span>
                <code aria-live="polite" className="break-all rounded-lg bg-[var(--background)] px-2 py-1.5 font-mono text-xs">{result}</code>
              </div>
            </div>

            {options.length === 0 ? <p className="text-center text-sm text-[var(--muted)]">{t.addressOptions.noOptions}</p> : null}

            {tabs.length > 1 ? (
              <FormTabs tabs={tabs} selected={tab} onSelect={setTab} label={t.addressOptions.title} />
            ) : (
              tabs[0]?.content
            )}
          </>
        )}
      </div>
    </ResponsiveOverlay>
  );
}

/** The options of one tab: switches in one card, then the values in two columns. */
function OptionList({ options, field }: { options: AddressOption[]; field: (o: AddressOption) => ReactNode }) {
  const switches = options.filter(isSwitch);
  const inputs = options.filter((o) => !isSwitch(o));
  return (
    <div className="flex flex-col gap-5">
      {switches.length > 0 ? (
        <div className="flex flex-col divide-y divide-[var(--border)] rounded-xl border border-[var(--border)]">
          {switches.map((o) => (
            <div key={o.name} className="px-3 py-3">{field(o)}</div>
          ))}
        </div>
      ) : null}
      {inputs.length > 0 ? (
        <div className="grid grid-cols-1 gap-x-4 gap-y-4 sm:grid-cols-2">
          {inputs.map((o) => (
            <div key={o.name} className={o.control.type === "text" || inputs.length === 1 ? "sm:col-span-2" : ""}>{field(o)}</div>
          ))}
        </div>
      ) : null}
    </div>
  );
}

function OtherOptions({ others }: { others: Array<{ key: string; value: string | null }> }) {
  return (
    <div className="flex flex-col gap-2">
      <p className="text-sm text-[var(--muted)]">{t.addressOptions.otherHelp}</p>
      <ul className="flex flex-wrap gap-1.5">
        {others.map((o, i) => (
          <li key={`${o.key}-${i}`}>
            <code className="rounded-md border border-[var(--border)] px-1.5 py-0.5 font-mono text-xs">{o.value === null ? o.key : `${o.key}=${o.value}`}</code>
          </li>
        ))}
      </ul>
    </div>
  );
}

/** `#key` and what it does, with what it accepts and its default. */
function optionHelp(option: AddressOption): ReactNode {
  const accepts = option.control.type === "number" || option.control.type === "text" ? ` ${t.addressOptions.accepts}: ${option.values}.` : "";
  const fallback = option.fallback ? ` ${t.addressOptions.fallback}: ${option.fallback}.` : "";
  return (
    <>
      <code className="font-mono text-[var(--foreground)]">#{option.name}</code> · {option.text}
      {accepts}
      {fallback}
    </>
  );
}

function OptionField({ option, value, problem, unused, onChange }: {
  option: AddressOption; value: string | null | undefined; problem: OptionProblem | null; unused: string[]; onChange: (v: string | null | undefined) => void;
}) {
  const c = option.control;
  const unusedReason = unused.length > 0 ? fmt(t.addressOptions.unused, { opts: unused.map((u) => `#${u}`).join(" / ") }) : undefined;
  const message =
    problem === "range" && c.type === "number"
      ? fmt(t.addressOptions.problems.range, { min: c.min, max: c.max })
      : problem === "length" && c.type === "text"
        ? fmt(t.addressOptions.problems.length, { min: c.minLength ?? 0, max: c.maxLength ?? "∞" })
        : problem
        ? t.addressOptions.problems[problem]
        : undefined;

  if (c.type === "flag" || c.type === "toggle") {
    const on = c.type === "flag" ? value !== undefined : value === c.on || (value === undefined && !!c.defaultOn);
    const toggle = (next: boolean) => {
      if (c.type === "flag") onChange(next ? (value === undefined ? null : value) : undefined);
      else onChange(next ? c.on : c.off);
    };
    // Ignored by the agent (pace with #no_sync): shown off and locked, with the reason; its value is left as written.
    return (
      <SwitchField
        label={option.label} help={optionHelp(option)} isSelected={on && !unusedReason} onChange={toggle}
        isDisabled={!!unusedReason} disabledReason={unusedReason}
      />
    );
  }

  const label = (
    <Label className="text-sm font-medium">{option.label}</Label>
  );
  const help = <p className="text-xs text-[var(--muted)]">{optionHelp(option)}</p>;
  const why = unusedReason ? <p role="note" className="text-xs text-[var(--warning)]">{unusedReason}</p> : null;

  if (c.type === "choice") {
    // A value outside the list stays selectable, so opening and applying never changes it.
    const choices = value && !c.choices.includes(value) ? [...c.choices, value] : c.choices;
    const empty = option.fallback ? fmt(t.addressOptions.defaultChoiceN, { v: option.fallback }) : t.addressOptions.defaultChoice;
    return (
      <div className="flex flex-col gap-1.5">
        <Select
          selectedKey={value ?? "__default"}
          onSelectionChange={(key) => onChange(key === "__default" || key === null ? undefined : String(key))}
          aria-label={option.label}
          className="flex flex-col gap-1.5"
        >
          {label}
          <Select.Trigger>
            <Select.Value />
            <Select.Indicator />
          </Select.Trigger>
          <Select.Popover>
            <ListBox>
              <ListBox.Item id="__default" textValue={empty}>{empty}</ListBox.Item>
              {choices.filter((choice) => choice !== option.fallback || choice === value).map((choice) => (
                <ListBox.Item key={choice} id={choice} textValue={choice}>{choice}</ListBox.Item>
              ))}
            </ListBox>
          </Select.Popover>
        </Select>
        {help}
      </div>
    );
  }

  return (
    <div className="flex flex-col gap-1.5">
      <TextField value={value ?? ""} onChange={(v) => onChange(v === "" ? undefined : v)} isInvalid={!!message} isDisabled={!!unusedReason} className="flex flex-col gap-1.5">
        {label}
        <Input
          autoCapitalize="none" autoCorrect="off" spellCheck={false} autoComplete="off"
          inputMode={c.type === "number" ? "numeric" : undefined}
          placeholder={option.fallback ? fmt(t.addressOptions.defaultChoiceN, { v: option.fallback }) : ""}
          className={value ? "font-mono" : ""}
        />
        <FieldError>{message}</FieldError>
      </TextField>
      {why}
      {help}
    </div>
  );
}
