import {
  ChevronDown, Cpu, PlayCircle, FileCog, Package, Radio, Link2, Server, Waypoints, ScrollText, Users, SlidersHorizontal, Satellite, KeyRound, Tv,
  Network, House, MonitorSmartphone, ListVideo, UserCog, type LucideIcon,
} from "lucide-react";
import { t } from "../i18n/es";
import { useAccount } from "../store/account";
import { hasModule, useAgentInfo } from "../store/agentInfo";
import { usePrefs } from "../store/prefs";
import { hrefFor, useRoute, type Route } from "../router";
import { NavLink } from "./NavLink";
import { ServerSelector } from "./ServerSelector";

/** day: what the office does every day; tech: signals, delivery and the server; admin: people and the installation. */
export type NavGroup = "day" | "tech" | "admin";

export interface NavItem {
  /** Unique: IPTV has several entries on the same route, one per tab. */
  key: string;
  route: Exclude<Route["name"], "channel" | "not-found" | "profile">;
  /** IPTV tab the entry opens. */
  tab?: string;
  label: string;
  /** Shorter label for the phone's bottom tabs. */
  short?: string;
  icon: LucideIcon;
  group: NavGroup;
  /** Module of the agent the page belongs to; hidden when the agent's edition does not have it. */
  module?: string;
  /** Only administrators see it (the API token counts as one). */
  adminOnly?: boolean;
}

export const NAV_ITEMS: NavItem[] = [
  { key: "home", route: "home", label: t.nav.home, icon: House, group: "day" },
  { key: "subscribers", route: "iptv", tab: "subscribers", label: t.nav.subscribers, icon: Users, group: "day", module: "iptv" },
  { key: "devices", route: "iptv", tab: "devices", label: t.nav.devices, short: t.nav.devicesShort, icon: MonitorSmartphone, group: "day", module: "iptv" },
  { key: "lineup", route: "iptv", tab: "channels", label: t.nav.lineup, short: t.nav.lineupShort, icon: ListVideo, group: "day", module: "iptv" },
  { key: "services", route: "services", label: t.nav.services, icon: Waypoints, group: "tech" },
  { key: "channels", route: "channels", label: t.nav.channels, icon: Radio, group: "tech" },
  { key: "play", route: "play", label: t.nav.play, icon: PlayCircle, group: "tech" },
  { key: "connections", route: "connections", label: t.nav.connections, icon: Link2, group: "tech" },
  { key: "multicast", route: "multicast", label: t.nav.multicast, icon: Network, group: "tech", module: "multicast" },
  { key: "satellite", route: "satellite", label: t.nav.satellite, icon: Satellite, group: "tech", module: "dvb" },
  { key: "softcam", route: "softcam", label: t.nav.softcam, icon: KeyRound, group: "tech", module: "descramble", adminOnly: true },
  { key: "system", route: "system", label: t.nav.system, icon: Cpu, group: "tech" },
  { key: "audit", route: "audit", label: t.nav.audit, icon: ScrollText, group: "tech" },
  { key: "users", route: "users", label: t.nav.users, icon: UserCog, group: "admin", adminOnly: true },
  { key: "servers", route: "servers", label: t.nav.servers, icon: Server, group: "admin" },
  { key: "config", route: "config", label: t.nav.config, icon: FileCog, group: "admin" },
  { key: "binaries", route: "binaries", label: t.nav.binaries, icon: Package, group: "admin" },
  { key: "settings", route: "settings", label: t.nav.settings, icon: SlidersHorizontal, group: "admin" },
];

export const GROUPS: Array<{ id: NavGroup; title: string }> = [
  { id: "day", title: t.nav.groupDay },
  { id: "tech", title: t.nav.groupTech },
  { id: "admin", title: t.nav.groupAdmin },
];

/** Which menu entry owns each IPTV tab: the IPTV page's other tabs light up the closest entry. */
const IPTV_TAB_OWNER: Record<string, string> = {
  subscribers: "subscribers", sessions: "subscribers", import: "subscribers",
  devices: "devices",
  channels: "lineup", packages: "lineup", bouquets: "lineup", categories: "lineup", settings: "lineup",
};

export function hrefOf(item: NavItem): string {
  return item.route === "iptv" ? hrefFor({ name: "iptv", tab: item.tab }) : hrefFor({ name: item.route } as Exclude<Route, { name: "not-found" | "channel" | "iptv" }>);
}

/** A channel detail page keeps "Rutas" highlighted; an IPTV tab, the entry that owns it. */
export function isActive(item: NavItem, route: Route): boolean {
  if (item.route === "iptv") return route.name === "iptv" && IPTV_TAB_OWNER[route.tab ?? "subscribers"] === item.key;
  return route.name === item.route || (item.route === "channels" && route.name === "channel");
}

/** What the front desk ("Atención") sees: the day's work with subscribers and their TVs, nothing technical. */
const SUPPORT_KEYS = new Set(["home", "subscribers", "devices"]);

/** The entries this person may open, on this agent's edition. */
export function filterNav(items: readonly NavItem[], modules: string[] | null, isAdmin: boolean, isSupport = false): NavItem[] {
  return items
    .filter((item) => hasModule(modules, item.module))
    .filter((item) => !item.adminOnly || isAdmin)
    .filter((item) => !isSupport || SUPPORT_KEYS.has(item.key));
}

export function useNavItems(): NavItem[] {
  const account = useAccount();
  const modules = useAgentInfo((s) => s.modules);
  // The API token has no account to ask: it counts as an administrator.
  return filterNav(NAV_ITEMS, modules, account.status !== "ready" || account.user?.role === "admin", account.status === "ready" && account.user?.role === "support");
}

function Entry({ item, active, small }: { item: NavItem; active: boolean; small?: boolean }) {
  return (
    <NavLink
      href={hrefOf(item)}
      active={active}
      className={`flex items-center gap-3 rounded-xl px-3 font-medium transition-colors ${small ? "min-h-10 text-sm" : "min-h-11 text-[15px]"} ${
        active
          ? "bg-[var(--accent-soft)] font-semibold text-[var(--accent-soft-foreground)]"
          : "text-[var(--foreground)]/80 hover:bg-[var(--surface-secondary)] hover:text-[var(--foreground)]"
      }`}
    >
      <item.icon size={small ? 18 : 20} aria-hidden className={active ? "" : "text-[var(--muted)]"} />
      {item.label}
    </NavLink>
  );
}

/** A group that folds: open by preference, and always open while one of its pages is shown. */
function Folding({ group, items, route }: { group: (typeof GROUPS)[number]; items: NavItem[]; route: Route }) {
  const stored = usePrefs((s) => s.navOpen[group.id]);
  const setNavOpen = usePrefs((s) => s.setNavOpen);
  const holdsActive = items.some((item) => isActive(item, route));
  const open = stored ?? group.id === "tech";
  const shown = open || holdsActive;
  const id = `nav-${group.id}`;
  return (
    <div className="flex flex-col gap-0.5">
      <button
        type="button"
        aria-expanded={shown}
        aria-controls={id}
        onClick={() => setNavOpen(group.id, !shown)}
        className="flex min-h-9 items-center justify-between rounded-lg px-3 text-xs font-semibold uppercase tracking-wider text-[var(--muted)] hover:text-[var(--foreground)]"
      >
        {group.title}
        <ChevronDown size={16} aria-hidden className={`transition-transform ${shown ? "" : "-rotate-90"}`} />
      </button>
      {shown ? (
        <div id={id} className="flex flex-col gap-0.5">
          {items.map((item) => <Entry key={item.key} item={item} active={isActive(item, route)} small />)}
        </div>
      ) : null}
    </div>
  );
}

/** Desktop navigation: the day's work first, then the technical pages and the administration, each folding. */
export function Sidebar() {
  const route = useRoute();
  const items = useNavItems();
  const day = items.filter((item) => item.group === "day");
  return (
    <aside className="sticky top-0 hidden h-dvh w-64 shrink-0 flex-col gap-6 overflow-y-auto overscroll-contain border-r border-[var(--border)] bg-[var(--surface)] p-4 pt-[calc(env(safe-area-inset-top,0px)+1.25rem)] lg:flex">
      <a href={hrefFor({ name: "home" })} className="flex items-center gap-2.5 px-2">
        <span className="grid size-8 place-items-center rounded-[10px] bg-[var(--accent)] text-[var(--accent-foreground)]">
          <Tv size={17} aria-hidden />
        </span>
        <span className="font-heading text-xl font-black">{t.app.name}</span>
      </a>
      <ServerSelector />
      <nav aria-label="Principal" className="flex flex-col gap-5">
        <div className="flex flex-col gap-0.5">
          {day.map((item) => <Entry key={item.key} item={item} active={isActive(item, route)} />)}
        </div>
        {GROUPS.filter((g) => g.id !== "day").map((group) => {
          const groupItems = items.filter((item) => item.group === group.id);
          return groupItems.length ? <Folding key={group.id} group={group} items={groupItems} route={route} /> : null;
        })}
      </nav>
    </aside>
  );
}
