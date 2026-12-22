import { ToggleButtonGroup, type ToggleButtonGroupProps } from "@heroui/react";

interface ChoiceProps<K extends string> extends Omit<ToggleButtonGroupProps, "selectionMode" | "selectedKeys" | "defaultSelectedKeys" | "onSelectionChange" | "disallowEmptySelection"> {
  /** The chosen key; null when nothing is chosen. */
  value: K | null;
  onChange: (value: K) => void;
  /** Called when the chosen one is pressed again. Without it a choice is always set and pressing it again does nothing. */
  onClear?: () => void;
}

/**
 * Choice is a single choice among HeroUI ToggleButtons with string keys: segmented rows, filter chips and option cards.
 * It renders a radio group (each ToggleButton is a radio), so arrow keys move between the options.
 */
export function Choice<K extends string>({ value, onChange, onClear, ...rest }: ChoiceProps<K>) {
  return (
    <ToggleButtonGroup
      selectionMode="single"
      disallowEmptySelection={!onClear}
      selectedKeys={value === null ? [] : [value]}
      onSelectionChange={(keys) => {
        const key = [...keys][0];
        if (key === undefined) onClear?.();
        else onChange(String(key) as K);
      }}
      {...rest}
    />
  );
}
