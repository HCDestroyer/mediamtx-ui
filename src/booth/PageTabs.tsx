import { useState, type ReactNode } from "react";
import { Tabs } from "@heroui/react";
import { boothAuto } from "../i18n/es/boothAuto";

export interface PageTab<Id extends string> {
  id: Id;
  label: string;
  content: ReactNode;
  /** Shows a mark on the tab: something inside is waiting for the person. */
  mark?: boolean;
}

/** The tab each page was left on, while the program is open. */
const left = new Map<string, string>();

/** Which tab a page shows next time it opens. */
export function openTab(page: string, id: string) { left.set(page, id); }

/** The chosen tab of a page ("" until one is chosen), kept when the person goes to another page and comes back. */
export function usePageTab<Id extends string>(page: string): [Id | "", (id: Id) => void] {
  const [tab, setTab] = useState(() => (left.get(page) ?? "") as Id | "");
  return [tab, (id) => { left.set(page, id); setTab(id); }];
}

type Props<Id extends string> = { page: string; label: string; tabs: PageTab<Id>[]; tab: Id | ""; onTab: (id: Id) => void };

/** A page in parts, one on screen at a time. The tabs wrap where they do not fit: nothing scrolls sideways. */
export function PageTabs<Id extends string>({ page, label, tabs, tab, onTab }: Props<Id>) {
  const shown = tabs.find((t) => t.id === tab) ?? tabs[0]!;
  if (tabs.length === 1) return <div className="flex flex-col gap-4">{shown.content}</div>;
  return (
    <Tabs selectedKey={shown.id} onSelectionChange={(k) => onTab(String(k) as Id)}>
      <Tabs.ListContainer className="w-full max-w-full md:w-fit">
        <Tabs.List aria-label={label} className="flex w-full flex-wrap">
          {tabs.map((t) => (
            <Tabs.Tab key={t.id} id={t.id} className="booth-tab w-auto flex-auto whitespace-nowrap px-4" data-testid={`booth-${page}-tab-${t.id}`}>
              {t.label}
              {t.mark ? <span role="img" aria-label={boothAuto.tabs.mark} className="ml-1.5 inline-block size-2 rounded-full bg-[var(--danger)]" /> : null}
              <Tabs.Indicator />
            </Tabs.Tab>
          ))}
        </Tabs.List>
      </Tabs.ListContainer>
      <Tabs.Panel id={shown.id} className="flex flex-col gap-4 px-0 pt-4">{shown.content}</Tabs.Panel>
    </Tabs>
  );
}
