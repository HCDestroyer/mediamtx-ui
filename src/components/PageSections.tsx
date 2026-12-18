import { useEffect, useState, type ReactNode } from "react";
import { Tabs } from "@heroui/react";
import { t } from "../i18n/es";
import { usePrefs } from "../store/prefs";
import { hashWithSection, useHashSection, useSubnav, type SubnavItem } from "../store/subnav";

export interface PageSection {
  id: string;
  label: string;
  content: ReactNode;
  /** Shows a mark on the tab: something inside needs attention. */
  invalid?: boolean;
}

const storageKey = (page: string) => `nodo:section:${page}`;

/**
 * The section of a page that is on screen. It lives in the address (`?s=part`), so the sidebar's submenu, the browser's
 * Back and a shared link all open it; without one, the section last opened this session, or the first.
 */
export function useSection(page: string, ids: string[]): [string, (id: string) => void] {
  const fromHash = useHashSection();
  const [chosen, setChosen] = useState(() => {
    try {
      return sessionStorage.getItem(storageKey(page)) ?? "";
    } catch {
      return "";
    }
  });
  const current = ids.includes(fromHash) ? fromHash : ids.includes(chosen) ? chosen : (ids[0] ?? "");
  useEffect(() => {
    try {
      sessionStorage.setItem(storageKey(page), current);
    } catch {
      /* private mode: the choice just isn't remembered */
    }
  }, [page, current]);
  const select = (id: string) => {
    setChosen(id);
    if (id !== current) window.location.hash = hashWithSection(window.location.hash, id);
  };
  return [current, select];
}

/** Publishes a page's parts to the sidebar's submenu while the page is on screen. */
export function usePublishSections(items: SubnavItem[], selected: string) {
  const set = useSubnav((s) => s.set);
  const clear = useSubnav((s) => s.clear);
  const key = JSON.stringify(items);
  // eslint-disable-next-line react-hooks/exhaustive-deps
  useEffect(() => { set(items, selected); }, [key, selected, set]);
  useEffect(() => clear, [clear]);
}

interface Props {
  sections: PageSection[];
  selected: string;
  onSelect: (id: string) => void;
  label: string;
}

/**
 * A page with several cards shows one section at a time, instead of a long column to scroll through. The sections are
 * the page's submenu in the sidebar; where the sidebar is not open beside the page (phones, tablets, the menu folded to
 * icons) they are tabs above it. Only the selected section is rendered. A single section is shown as is.
 */
export function PageSections({ sections, selected, onSelect, label }: Props) {
  const rail = usePrefs((s) => s.navRail);
  usePublishSections(sections.length > 1 ? sections.map((s) => ({ id: s.id, label: s.label, mark: s.invalid ? "danger" as const : undefined })) : [], selected);
  if (sections.length === 1) return <>{sections[0]!.content}</>;
  const shown = sections.find((s) => s.id === selected) ?? sections[0]!;
  return (
    <Tabs selectedKey={shown.id} onSelectionChange={(key) => onSelect(String(key))}>
      <Tabs.ListContainer className={`scroll-area fade-x overflow-x-auto ${rail ? "" : "lg:hidden"}`}>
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
      {/* With the submenu doing the switching, the part's name heads it, as a view of its own. */}
      <h2 className={`text-xl font-bold tracking-tight ${rail ? "hidden" : "hidden lg:block"}`}>{shown.label}</h2>
      {sections.map((s) => (
        <Tabs.Panel key={s.id} id={s.id} className="flex flex-col gap-5 pt-4 lg:pt-3">
          {s.content}
        </Tabs.Panel>
      ))}
    </Tabs>
  );
}
