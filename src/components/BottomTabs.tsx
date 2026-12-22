import { Button, Drawer, useOverlayState } from "@heroui/react";
import { Ellipsis } from "lucide-react";
import { t } from "../i18n/es";
import { useRoute } from "../router";
import { NavLink } from "./NavLink";
import { GROUPS, hrefOf, isActive, useNavItems, type NavItem } from "./Sidebar";

/** The four tabs: the first entries the person can open, in menu order (the day's work first), secondary ones apart. */
export function tabItems(items: readonly NavItem[]): NavItem[] {
  return items.filter((item) => !item.secondary).slice(0, 4);
}

/** The entries that do not fit in the bottom tabs, grouped like the sidebar. Empty groups are left out. */
export function moreGroups(items: readonly NavItem[]): Array<{ title: string; items: NavItem[] }> {
  const tabs = tabItems(items);
  const hidden = items.filter((item) => !tabs.includes(item));
  return GROUPS.map((g) => ({ title: g.title, items: hidden.filter((item) => item.group === g.id) })).filter((g) => g.items.length > 0);
}

const tabClass = (active: boolean) =>
  `flex min-w-0 flex-col items-center gap-1 pb-2 text-[11px] font-semibold ${active ? "text-[var(--accent-soft-foreground)]" : "text-[var(--muted)]"}`;

/** Mobile navigation: four tabs fixed to the bottom edge and "Más", which opens every other page. */
export function BottomTabs() {
  const route = useRoute();
  const items = useNavItems();
  const more = useOverlayState();
  const groups = moreGroups(items);
  const moreActive = groups.some((g) => g.items.some((item) => isActive(item, route)));
  const tabs = tabItems(items);
  // One page and nothing more (a reseller): no bar to move between pages.
  if (tabs.length <= 1 && groups.length === 0) return null;
  return (
    <>
      <nav
        aria-label="Principal"
        className="fixed inset-x-0 bottom-0 z-20 grid grid-cols-5 border-t border-[var(--border)] bg-[var(--surface)] px-1 pt-2 pb-safe lg:hidden"
      >
        {tabs.map((item) => (
          <NavLink key={item.key} href={hrefOf(item)} active={isActive(item, route)} className={tabClass(isActive(item, route))}>
            <span className={`grid h-7 w-12 place-items-center rounded-full ${isActive(item, route) ? "bg-[var(--accent-soft)]" : ""}`}>
              <item.icon size={21} aria-hidden />
            </span>
            <span className="max-w-full truncate">{item.short ?? item.label}</span>
          </NavLink>
        ))}
        {groups.length > 0 ? <Button onPress={more.open} aria-haspopup="dialog" aria-current={moreActive ? "page" : undefined} className={`plain ${tabClass(moreActive)}`} data-testid="nav-more">
          <Ellipsis size={22} aria-hidden />
          {t.nav.more}
        </Button> : null}
      </nav>
      <Drawer state={more}>
        <Drawer.Backdrop>
          <Drawer.Content placement="bottom">
            <Drawer.Dialog>
              <Drawer.Handle />
              <Drawer.Header className="mx-auto w-full max-w-2xl">
                <Drawer.Heading>{t.nav.more}</Drawer.Heading>
              </Drawer.Header>
              <Drawer.Body className="mx-auto w-full max-w-2xl pb-safe">
                <nav aria-label={t.nav.more} className="flex flex-col gap-4 pb-4">
                  {groups.map((group) => (
                    <div key={group.title} className="flex flex-col gap-1">
                      <div className="px-2 text-[11px] font-semibold uppercase tracking-wider text-[var(--muted)]">{group.title}</div>
                      <div className="grid grid-cols-2 gap-1">
                        {group.items.map((item) => {
                          const active = isActive(item, route);
                          return (
                            <NavLink
                              key={item.key}
                              href={hrefOf(item)}
                              active={active}
                              onClick={more.close}
                              className={`flex items-center gap-2.5 rounded-xl px-3 py-3 text-sm font-medium ${
                                active ? "bg-[var(--accent-soft)] text-[var(--accent-soft-foreground)]" : "bg-[var(--surface-secondary)]"
                              }`}
                            >
                              <item.icon size={18} aria-hidden />
                              {item.label}
                            </NavLink>
                          );
                        })}
                      </div>
                    </div>
                  ))}
                </nav>
              </Drawer.Body>
            </Drawer.Dialog>
          </Drawer.Content>
        </Drawer.Backdrop>
      </Drawer>
    </>
  );
}
