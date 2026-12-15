import { Drawer, useOverlayState } from "@heroui/react";
import { Ellipsis } from "lucide-react";
import { t } from "../i18n/es";
import { hrefFor, useRoute } from "../router";
import { NavLink } from "./NavLink";
import { GROUPS, isActive, useNavItems, type NavItem } from "./Sidebar";

/** The entries that do not fit in the bottom tabs, grouped like the sidebar. Empty groups are left out. */
export function moreGroups(items: readonly NavItem[]): Array<{ title: string; items: NavItem[] }> {
  const hidden = items.filter((item) => item.mobile === false);
  return GROUPS.map((g) => ({ title: g.title, items: hidden.filter((item) => g.items.includes(item.route)) })).filter((g) => g.items.length > 0);
}

const tabClass = (active: boolean) =>
  `flex flex-col items-center gap-0.5 pb-2 text-[11px] font-medium ${active ? "text-[var(--accent)]" : "text-[var(--muted)]"}`;

/** Mobile navigation: four tabs fixed to the bottom edge and "Más", which opens every other page. */
export function BottomTabs() {
  const route = useRoute();
  const items = useNavItems();
  const more = useOverlayState();
  const groups = moreGroups(items);
  const moreActive = groups.some((g) => g.items.some((item) => isActive(item, route)));
  return (
    <>
      <nav
        aria-label="Principal"
        className="fixed inset-x-0 bottom-0 z-20 grid grid-cols-5 border-t border-[var(--border)] bg-[var(--surface)] px-1 pt-2 pb-safe lg:hidden"
      >
        {items.filter((item) => item.mobile !== false).map((item) => (
          <NavLink key={item.route} href={hrefFor({ name: item.route })} active={isActive(item, route)} className={tabClass(isActive(item, route))}>
            <item.icon size={22} aria-hidden />
            {item.label}
          </NavLink>
        ))}
        <button type="button" onClick={more.open} aria-haspopup="dialog" aria-current={moreActive ? "page" : undefined} className={tabClass(moreActive)} data-testid="nav-more">
          <Ellipsis size={22} aria-hidden />
          {t.nav.more}
        </button>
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
                              key={item.route}
                              href={hrefFor({ name: item.route })}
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
