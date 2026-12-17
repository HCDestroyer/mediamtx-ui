import { Cpu, PlayCircle, FileCog, Package, Radio, Link2, Server, Waypoints, ScrollText, Users, SlidersHorizontal, Satellite, KeyRound, Tv, Network, type LucideIcon } from "lucide-react";
import { t } from "../i18n/es";
import { useAccount } from "../store/account";
import { hasModule, useAgentInfo } from "../store/agentInfo";
import { hrefFor, useRoute, type Route } from "../router";
import { NavLink } from "./NavLink";
import { ServerSelector } from "./ServerSelector";

export interface NavItem {
  route: Exclude<Route["name"], "channel" | "not-found" | "profile">;
  label: string;
  icon: LucideIcon;
  /** Shown in the bottom tabs too (default); reached from the "Más" menu of the bottom tabs when false. */
  mobile?: boolean;
  /** Module of the agent the page belongs to; hidden when the agent's edition does not have it. */
  module?: string;
}

export const NAV_ITEMS: NavItem[] = [
  { route: "channels", label: t.nav.channels, icon: Radio },
  { route: "connections", label: t.nav.connections, icon: Link2 },
  { route: "services", label: t.nav.services, icon: Waypoints },
  { route: "play", label: t.nav.play, icon: PlayCircle, mobile: false },
  { route: "system", label: t.nav.system, icon: Cpu, mobile: false },
  { route: "iptv", label: t.nav.iptv, icon: Tv, mobile: false, module: "iptv" },
  { route: "multicast", label: t.nav.multicast, icon: Network, mobile: false, module: "multicast" },
  { route: "satellite", label: t.nav.satellite, icon: Satellite, mobile: false, module: "dvb" },
  { route: "softcam", label: t.nav.softcam, icon: KeyRound, mobile: false, module: "descramble" },
  { route: "audit", label: t.nav.audit, icon: ScrollText, mobile: false },
  { route: "users", label: t.nav.users, icon: Users, mobile: false },
  { route: "config", label: t.nav.config, icon: FileCog, mobile: false },
  { route: "binaries", label: t.nav.binaries, icon: Package, mobile: false },
  { route: "servers", label: t.nav.servers, icon: Server, mobile: false },
  { route: "settings", label: t.nav.settings, icon: SlidersHorizontal },
];

/** A channel detail page keeps "Channels" highlighted. */
export function isActive(item: NavItem, route: Route): boolean {
  return route.name === item.route || (item.route === "channels" && route.name === "channel");
}

export const GROUPS: Array<{ title: string; items: NavItem["route"][] }> = [
  { title: t.nav.groupOperation, items: ["channels", "services", "play", "iptv", "multicast", "connections", "satellite", "softcam", "system", "audit"] },
  { title: t.nav.groupManagement, items: ["users", "config", "binaries", "servers", "settings"] },
];

/** The entries this person may open. Only administrators manage users and the softcam; the API token counts as one. */
export function useNavItems(): NavItem[] {
  const account = useAccount();
  const modules = useAgentInfo((s) => s.modules);
  // Only administrators manage users; the API token counts as one (it has no account to ask). Pages of modules the
  // agent's edition lacks are left out.
  return NAV_ITEMS.filter((item) => hasModule(modules, item.module)).filter((item) => (item.route !== "users" && item.route !== "softcam") || account.status !== "ready" || account.user?.role === "admin");
}

/** Desktop navigation: server selector on top, then the sections. */
export function Sidebar() {
  const route = useRoute();
  const items = useNavItems();
  return (
    <aside className="sticky top-0 hidden h-dvh w-60 shrink-0 flex-col gap-5 overflow-y-auto overscroll-contain border-r border-[var(--border)] bg-[var(--surface)] p-4 pt-[calc(env(safe-area-inset-top,0px)+1rem)] lg:flex">
      <div className="flex items-center gap-2 px-1 font-bold">
        <span className="grid size-6 place-items-center rounded-md bg-[var(--accent)] text-[var(--accent-foreground)]">
          <Radio size={15} aria-hidden />
        </span>
        {t.app.name}
      </div>
      <ServerSelector />
      <nav aria-label="Principal" className="flex flex-col gap-4">
        {GROUPS.map((group) => (
          <div key={group.title} className="flex flex-col gap-1">
            <div className="px-2 text-[11px] font-semibold uppercase tracking-wider text-[var(--muted)]">
              {group.title}
            </div>
            {items.filter((item) => group.items.includes(item.route)).map((item) => {
              const active = isActive(item, route);
              return (
                <NavLink
                  key={item.route}
                  href={hrefFor({ name: item.route })}
                  active={active}
                  className={`flex items-center gap-2.5 rounded-xl px-3 py-2 text-sm font-medium transition-colors ${
                    active
                      ? "bg-[var(--accent-soft)] text-[var(--accent-soft-foreground)]"
                      : "text-[var(--muted)] hover:bg-[var(--surface-secondary)]"
                  }`}
                >
                  <item.icon size={18} aria-hidden />
                  {item.label}
                </NavLink>
              );
            })}
          </div>
        ))}
      </nav>
    </aside>
  );
}
