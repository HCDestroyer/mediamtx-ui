import type { ReactNode } from "react";
import { Tabs } from "@heroui/react";
import { t } from "../i18n/es";

export interface FormTab {
  id: string;
  label: string;
  /** Shows a mark on the tab: something inside needs attention. */
  invalid?: boolean;
  /** How many things the section holds, shown beside its name. */
  count?: number;
  content: ReactNode;
}

interface Props {
  tabs: FormTab[];
  selected: string;
  onSelect: (id: string) => void;
  label: string;
}

/**
 * Splits a long form into sections so the dialog keeps one size and the person sees only what they are working on.
 * Only the selected section is rendered, so every field must live in the form's own state, not in the DOM.
 */
export function FormTabs({ tabs, selected, onSelect, label }: Props) {
  return (
    <Tabs selectedKey={selected} onSelectionChange={(key) => onSelect(String(key))}>
      <Tabs.ListContainer className="scroll-area fade-x overflow-x-auto">
        <Tabs.List aria-label={label}>
          {tabs.map((tab) => (
            <Tabs.Tab key={tab.id} id={tab.id} className="whitespace-nowrap px-2.5">
              {tab.label}
              {tab.count !== undefined ? (
                <span className="ml-1.5 rounded-full bg-[var(--surface-secondary)] px-1.5 py-px text-xs font-medium tabular-nums text-[var(--muted)]">{tab.count}</span>
              ) : null}
              {tab.invalid ? (
                <span role="img" aria-label={t.common.needsAttention} className="ml-1.5 inline-block size-2 rounded-full bg-[var(--danger)]" />
              ) : null}
              <Tabs.Indicator />
            </Tabs.Tab>
          ))}
        </Tabs.List>
      </Tabs.ListContainer>
      {tabs.map((tab) => (
        <Tabs.Panel key={tab.id} id={tab.id} className="flex min-h-[22rem] flex-col gap-5 pt-4">
          {tab.content}
        </Tabs.Panel>
      ))}
    </Tabs>
  );
}
