import { useRef, type ReactNode } from "react";
import { FieldError, Input, ListBox, Select, TextField } from "@heroui/react";
import { addressTypes, applyAddressType, detectAddressType, type AddressRole } from "../core/agent/addressTypes";
import { fmt, t } from "../i18n/es";

interface Props {
  role: AddressRole;
  /** Position in its list (1-based), for the labels. */
  n: number;
  value: string;
  onChange: (value: string) => void;
  placeholder: string;
  error?: string;
  /** Shown on the line of the type list (the input's timeout, say), so the address keeps the whole width. */
  aside?: ReactNode;
  onBlur?: () => void;
}

/**
 * An address of a service: the type can be picked from a list (it fills a template and selects the part to change) or
 * typed as before. The list follows what is typed, so it always shows the current type.
 */
export function AddressField({ role, n, value, onChange, placeholder, error, aside, onBlur }: Props) {
  const input = useRef<HTMLInputElement>(null);
  const detected = detectAddressType(value, role);
  const typeLabel = fmt(role === "input" ? t.services.form.typeInput : t.services.form.typeOutput, { n });
  return (
    <div className="flex min-w-0 flex-1 flex-wrap items-start gap-2">
      <Select
        className="w-60 max-w-full"
        selectedKey={detected}
        placeholder={t.services.form.typePick}
        aria-label={typeLabel}
        data-testid={`address-type-${role}-${n}`}
        onSelectionChange={(key) => {
          if (key === null) return;
          const next = applyAddressType(value, String(key), role);
          onChange(next.value);
          // Put the cursor on the part to change (the host, group or path), selected so typing replaces it.
          requestAnimationFrame(() => {
            const el = input.current;
            if (!el) return;
            el.focus();
            if (next.select) el.setSelectionRange(next.select[0], next.select[1]);
          });
        }}
      >
        <Select.Trigger>
          <Select.Value />
          <Select.Indicator />
        </Select.Trigger>
        <Select.Popover>
          <ListBox>
            {addressTypes(role).map((type) => (
              <ListBox.Item key={type.id} id={type.id} textValue={type.label}>{type.label}</ListBox.Item>
            ))}
          </ListBox>
        </Select.Popover>
      </Select>
      {aside}
      <TextField className="min-w-0 basis-full" value={value} onChange={onChange} isInvalid={!!error} aria-label={`${t.services.form.address} ${n}`}>
        <Input ref={input} autoCapitalize="none" autoCorrect="off" spellCheck={false} placeholder={placeholder} onBlur={onBlur} />
        <FieldError>{error}</FieldError>
      </TextField>
    </div>
  );
}
