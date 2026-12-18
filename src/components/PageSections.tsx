import { useState, type ReactNode } from "react";
import { Tabs } from "@heroui/react";
import { t } from "../i18n/es";

export interface PageSection {
  id: string;
  label: string;
  content: ReactNode;
  /** Shows a mark on the tab: something inside needs attention. */
  invalid?: boolean;
}

const storageKey = (page: string) => `nodo:section:${page}`;

/**
 * The section of a page that is on screen, remembered for the session so coming back to the page (or reloading it)
 * opens where the person left. Falls back to the first section when the remembered one is not offered.
 */
export function useSection(page: string, ids: string[]): [string, (id: string) => void] {
  const [chosen, setChosen] = useState(() => {
    try {
      return sessionStorage.getItem(storageKey(page)) ?? "";
    } catch {
      return "";
    }
  });
  const select = (id: string) => {
    setChosen(id);
    try {
      sessionStorage.setItem(storageKey(page), id);
    } catch {
      /* private mode: the choice just isn't remembered */
    }
  };
  return [ids.includes(chosen) ? chosen : (ids[0] ?? ""), select];
}

interface Props {
  sections: PageSection[];
  selected: string;
  onSelect: (id: string) => void;
  label: string;
}

/**
 * A page with several cards shows one section at a time behind tabs, instead of a long column to scroll through.
 * Only the selected section is rendered. A single section is shown as is, without tabs.
 */
export function PageSections({ sections, selected, onSelect, label }: Props) {
  if (sections.length === 1) return <>{sections[0]!.content}</>;
  return (
    <Tabs selectedKey={selected} onSelectionChange={(key) => onSelect(String(key))}>
      <Tabs.ListContainer className="scroll-area fade-x overflow-x-auto">
        <Tabs.List aria-label={label}>
          {sections.map((s) => (
            <Tabs.Tab key={s.id} id={s.id} className="whitespace-nowrap px-3">
              {s.label}
              {s.invalid ? (
                <span role="img" aria-label={t.common.needsAttention} className="ml-1.5 inline-block size-2 rounded-full bg-[var(--danger)]" />
              ) : null}
              <Tabs.Indicator />
            </Tabs.Tab>
          ))}
        </Tabs.List>
      </Tabs.ListContainer>
      {sections.map((s) => (
        <Tabs.Panel key={s.id} id={s.id} className="flex flex-col gap-5 pt-4">
          {s.content}
        </Tabs.Panel>
      ))}
    </Tabs>
  );
}
