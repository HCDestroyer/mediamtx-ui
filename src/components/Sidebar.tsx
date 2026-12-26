import type { ReactNode } from "react";
import { Button } from "@heroui/react";
import { hashWithSection, useSubnav, type SubnavItem } from "../store/subnav";
import {
  ChevronDown, Cpu, PlayCircle, FileCog, Package, Radio, Link2, Server, Waypoints, ScrollText, Users, SlidersHorizontal, Satellite, KeyRound, Tv,
  Network, House, MonitorSmartphone, ListVideo, UserCog, PanelLeftClose, PanelLeftOpen, Wallet, Megaphone, ChartColumn, Gauge, Upload, HardDrive, Settings2,
  type LucideIcon,
  Antenna, Store, Podcast, Send, RadioTower, Globe, Tags, Inbox, Receipt, Download,
} from "lucide-react";
import { PRODUCT_NAME, withoutTv } from "../core/product";
import { t } from "../i18n/es";
import { useAccount } from "../store/account";
import { hasModule, useAgentInfo, useProduct } from "../store/agentInfo";
import { usePrefs } from "../store/prefs";
import { hrefFor, useRoute, type Route } from "../router";
import { NavLink } from "./NavLink";
import { ProductMark, ProductName } from "./ProductBrand";
import { ServerSelector } from "./ServerSelector";

/**
 * day: what the office does every day; restream: channels sent to video platforms; radio: Nodo Radio beside the TV (alone it is the day's work); signal: where the channels come from and where they go out; watch: what is
 * playing and how the server is; admin: people and servers; advanced: files few people should touch.
 */
export type NavGroup = "day" | "restream" | "radio" | "signal" | "watch" | "admin" | "advanced";

export interface NavItem {
  /** Unique: IPTV has several entries on the same route, one per tab. */
  key: string;
  route: Exclude<Route["name"], "channel" | "not-found" | "profile">;
  /** IPTV (or Servicio, or Radio) tab the entry opens. */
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
  /** Reads MediaMTX through the agent: hidden when this Nodo has none. */
  mediamtx?: boolean;
  /** About TV signals or viewers: hidden in the «Servicio» and «Radio» editions, which have neither. */
  media?: boolean;
  /** Never one of the phone's four bottom tabs, even when it comes early in the menu: it waits behind "Más". */
  secondary?: boolean;
  /** IPTV tabs listed under the entry while it is open: a submenu. */
  sub?: ReadonlyArray<{ tab: string; label: string }>;
  /** The page that turns its module on: the only one shown while the module is off. */
  switches?: boolean;
  /** The page publishes its own parts (Ajustes, Sistema…): listed under the entry while it is open. */
  parts?: boolean;
}

export const NAV_ITEMS: NavItem[] = [
  { key: "home", route: "home", label: t.nav.home, icon: House, group: "day" },
  { key: "subscribers", route: "iptv", tab: "subscribers", label: t.nav.subscribers, icon: Users, group: "day", module: "iptv" },
  // Right after Abonados: the operator tops up and checks its resellers as part of the day's work.
  { key: "resellers", route: "iptv", tab: "resellers", label: t.nav.resellers, icon: Store, group: "day", module: "iptv", secondary: true },
  { key: "collections", route: "iptv", tab: "collections", label: t.nav.collections, icon: Wallet, group: "day", module: "iptv", secondary: true },
  { key: "devices", route: "iptv", tab: "devices", label: t.nav.devices, short: t.nav.devicesShort, icon: MonitorSmartphone, group: "day", module: "iptv" },
  { key: "messages", route: "iptv", tab: "messages", label: t.nav.messages, icon: Megaphone, group: "day", module: "iptv", secondary: true },
  { key: "lineup", route: "iptv", tab: "channels", label: t.nav.lineup, short: t.nav.lineupShort, icon: ListVideo, group: "day", module: "iptv",
    sub: [
      { tab: "channels", label: t.nav.subChannels }, { tab: "categories", label: t.nav.subCategories },
      { tab: "bouquets", label: t.nav.subBouquets }, { tab: "packages", label: t.nav.subPackages },
      { tab: "radios", label: t.nav.subRadios }, { tab: "logos", label: t.nav.subLogos },
    ] },
  { key: "svcCatalog", route: "service", tab: "catalog", label: t.nav.svcCatalog, icon: Server, group: "day", module: "service", adminOnly: true },
  { key: "svcLicenses", route: "service", tab: "licenses", label: t.nav.svcLicenses, icon: KeyRound, group: "day", module: "service", adminOnly: true },
  { key: "svcNodos", route: "service", tab: "nodos", label: t.nav.svcNodos, short: t.nav.svcNodos, icon: HardDrive, group: "day", module: "service", adminOnly: true },
  { key: "svcUsage", route: "service", tab: "usage", label: t.nav.svcUsage, icon: ChartColumn, group: "day", module: "service", adminOnly: true },
  // The public website of the service (Servicio edition): what it says, its prices, and what it brings in.
  { key: "siteContent", route: "landing", tab: "content", label: t.nav.siteContent, icon: Globe, group: "day", module: "landing", adminOnly: true, secondary: true },
  { key: "sitePlans", route: "landing", tab: "plans", label: t.nav.sitePlans, icon: Tags, group: "day", module: "landing", adminOnly: true, secondary: true },
  { key: "siteDownloads", route: "landing", tab: "downloads", label: t.nav.siteDownloads, icon: Download, group: "day", module: "landing", adminOnly: true, secondary: true },
  { key: "siteLeads", route: "landing", tab: "leads", label: t.nav.siteLeads, icon: Inbox, group: "day", module: "landing", adminOnly: true, secondary: true },
  { key: "siteOrders", route: "landing", tab: "orders", label: t.nav.siteOrders, icon: Receipt, group: "day", module: "landing", adminOnly: true, secondary: true },
  { key: "radioStations", route: "radio", tab: "stations", label: t.nav.radioStations, icon: RadioTower, group: "day", module: "radio" },
  { key: "radioAudience", route: "radio", tab: "audience", label: t.nav.radioAudience, icon: ChartColumn, group: "day", module: "radio" },
  { key: "restream", route: "restream", tab: "live", label: t.nav.restream, icon: Podcast, group: "restream", module: "restream", secondary: true },
  { key: "restreamReceive", route: "restream", tab: "receive", label: t.nav.restreamReceive, icon: Antenna, group: "restream", module: "restream", secondary: true },
  { key: "restreamDestinations", route: "restream", tab: "destinations", label: t.nav.restreamDestinations, icon: Send, group: "restream", module: "restream", secondary: true },
  { key: "restreamStats", route: "restream", tab: "stats", label: t.nav.restreamStats, icon: ChartColumn, group: "restream", module: "restream", secondary: true },
  { key: "services", route: "services", label: t.nav.services, icon: Waypoints, group: "signal", media: true },
  { key: "channels", route: "channels", label: t.nav.channels, icon: Radio, group: "signal", mediamtx: true, media: true },
  { key: "satellite", route: "satellite", label: t.nav.satellite, icon: Satellite, group: "signal", module: "dvb" },
  { key: "softcam", route: "softcam", label: t.nav.softcam, icon: KeyRound, group: "signal", module: "descramble", adminOnly: true },
  { key: "multicast", route: "multicast", label: t.nav.multicast, icon: Network, group: "signal", module: "multicast" },
  { key: "play", route: "play", label: t.nav.play, icon: PlayCircle, group: "watch", parts: true, media: true },
  // Who is connected now (subscribers watching, the agent's own clients and MediaMTX's): always on, whatever this Nodo runs.
  { key: "connections", route: "connections", label: t.nav.connections, icon: Link2, group: "watch", media: true },
  { key: "audience", route: "iptv", tab: "audience", label: t.nav.audience, icon: ChartColumn, group: "watch", module: "iptv" },
  { key: "quality", route: "iptv", tab: "quality", label: t.nav.quality, icon: Gauge, group: "watch", module: "iptv" },
  { key: "system", route: "system", label: t.nav.system, icon: Cpu, group: "watch", parts: true },
  { key: "audit", route: "audit", label: t.nav.audit, icon: ScrollText, group: "watch" },
  { key: "iptvSettings", route: "iptv", tab: "settings", label: t.nav.iptvSettings, icon: Tv, group: "admin", module: "iptv", parts: true },
  { key: "import", route: "iptv", tab: "import", label: t.nav.import, icon: Upload, group: "admin", module: "iptv" },
  { key: "svcSettings", route: "service", tab: "settings", label: t.nav.svcSettings, icon: Settings2, group: "admin", module: "service", adminOnly: true },
  { key: "siteSettings", route: "landing", tab: "settings", label: t.nav.siteSettings, icon: Settings2, group: "admin", module: "landing", adminOnly: true },
  { key: "radioSettings", route: "radio", tab: "settings", label: t.nav.radioSettings, icon: Settings2, group: "admin", module: "radio", adminOnly: true, switches: true },
  // Every license of this server in one page, whichever products it has.
  { key: "licenses", route: "licenses", label: t.nav.licenses, icon: KeyRound, group: "admin", adminOnly: true },
  { key: "users", route: "users", label: t.nav.users, icon: UserCog, group: "admin", adminOnly: true },
  { key: "servers", route: "servers", label: t.nav.servers, icon: Server, group: "admin" },
  { key: "settings", route: "settings", label: t.nav.settings, icon: SlidersHorizontal, group: "admin", parts: true },
  { key: "config", route: "config", label: t.nav.config, icon: FileCog, group: "advanced", media: true },
  { key: "binaries", route: "binaries", label: t.nav.binaries, icon: Package, group: "advanced", parts: true, media: true },
];

/** The menu's groups, in order; open says whether a folding group starts open. */
export const GROUPS: Array<{ id: NavGroup; title: string; hint?: string; open?: boolean }> = [
  { id: "day", title: t.nav.groupDay },
  { id: "restream", title: t.nav.groupRestream, hint: t.nav.groupRestreamHint, open: true },
  { id: "radio", title: t.nav.groupRadio, hint: t.nav.groupRadioHint, open: true },
  { id: "signal", title: t.nav.groupSignal, hint: t.nav.groupSignalHint, open: true },
  { id: "watch", title: t.nav.groupWatch, hint: t.nav.groupWatchHint, open: true },
  { id: "admin", title: t.nav.groupAdmin, hint: t.nav.groupAdminHint },
  { id: "advanced", title: t.nav.groupAdvanced, hint: t.nav.groupAdvancedHint },
];

/** Which menu entry owns each IPTV tab: the IPTV page's other tabs light up the closest entry. */
export const IPTV_TAB_OWNER: Record<string, IptvArea> = {
  subscribers: "subscribers", collections: "collections", import: "import", resellers: "resellers",
  devices: "devices", messages: "messages", quality: "quality",
  channels: "lineup", packages: "lineup", bouquets: "lineup", categories: "lineup", radios: "lineup", logos: "lineup",
  audience: "audience", settings: "iptvSettings",
};

/**
 * The parts of IPTV the menu opens, each a screen of its own: only "Canales y paquetes" keeps tabs (the catalog is
 * built across them). Whoever opens "Equipos" sees only the TVs.
 */
export type IptvArea = "subscribers" | "collections" | "import" | "devices" | "messages" | "quality" | "lineup" | "audience" | "iptvSettings" | "resellers";

/** Which area an IPTV tab belongs to: the same map that lights the menu entry; an unknown tab is the subscribers'. */
export function areaOf(tab: string): IptvArea {
  return IPTV_TAB_OWNER[tab] ?? "subscribers";
}

export function hrefOf(item: NavItem): string {
  if (item.route === "iptv") return hrefFor({ name: "iptv", tab: item.tab });
  if (item.route === "service") return hrefFor({ name: "service", tab: item.tab });
  if (item.route === "radio") return hrefFor({ name: "radio", tab: item.tab });
  if (item.route === "restream") return hrefFor({ name: "restream", tab: item.tab });
  if (item.route === "landing") return hrefFor({ name: "landing", tab: item.tab });
  return hrefFor({ name: item.route } as Exclude<Route, { name: "not-found" | "channel" | "iptv" | "service" | "radio" | "restream" | "landing" }>);
}

/** A channel detail page keeps "Rutas" highlighted; an IPTV tab, the entry that owns it. */
export function isActive(item: NavItem, route: Route): boolean {
  if (item.route === "iptv") return route.name === "iptv" && IPTV_TAB_OWNER[route.tab ?? "subscribers"] === item.key;
  if (item.route === "service") return route.name === "service" && (route.tab ?? "catalog") === item.tab;
  if (item.route === "radio") return route.name === "radio" && (route.tab ?? "stations") === item.tab;
  if (item.route === "restream") return route.name === "restream" && (route.tab ?? "live") === item.tab;
  if (item.route === "landing") return route.name === "landing" && (route.tab ?? "content") === item.tab;
  return route.name === item.route || (item.route === "channels" && route.name === "channel");
}

/** What the front desk ("Atención") sees: the day's work with subscribers and their TVs, nothing technical. */
export const SUPPORT_KEYS: ReadonlySet<string> = new Set(["home", "subscribers", "collections", "devices", "connections", "quality"]);
/** What the field technician ("Técnico") sees: the TVs, and the signal side to check (read only). */
export const TECH_KEYS: ReadonlySet<string> = new Set(["home", "devices", "quality", "services", "channels", "multicast", "connections"]);

/** What a reseller sees: its lines, which are its start page. */
export const RESELLER_KEYS: ReadonlySet<string> = new Set(["home"]);

/** What is left when the server refuses the saved sign-in: only where to fix it. */
export const SIGNED_OUT_KEYS: ReadonlySet<string> = new Set(["home", "servers", "settings"]);

/** The entries a role is limited to; undefined: no limit beyond admin-only entries. */
export function navLimit(role: string | undefined, areas?: Record<string, string>): ReadonlySet<string> | undefined {
  const open = (area: string) => areas?.[area] === "read" || areas?.[area] === "write";
  // A custom role sees the start page and the areas it opens, nothing else.
  if (role?.startsWith("custom:")) return new Set(["home", ...Object.entries(areas ?? {}).filter(([, v]) => v === "read" || v === "write")
    // One permission opens the stations and who listens to them.
    .flatMap(([k]) => (k === "radioStations" ? [k, "radioAudience"] : k === "restream" ? [k, "restreamDestinations", "restreamStats"] : [k])),
    // What is received is a channel of the server: it takes the permission of the channels too.
    ...(open("restream") && open("services") ? ["restreamReceive"] : [])]);
  // A reseller sees only its own lines, on the start page.
  if (role === "reseller") return RESELLER_KEYS;
  return role === "support" ? SUPPORT_KEYS : role === "tech" ? TECH_KEYS : undefined;
}

/**
 * Beside the TV, Nodo Radio has a group of its own, never takes a tab of the phone from the TV's work, and its
 * audience says whose it is: the IPTV has another «Audiencia». Its settings are there too
 * while it is on; turned off there is no such group, and its switch waits in «Administración».
 */
function besideTv(items: readonly NavItem[], modules: string[] | null, off: readonly string[]): NavItem[] {
  if (withoutTv(modules)) return [...items];
  return items.map((item) => {
    if (item.module !== "radio" || off.includes("radio")) return item;
    const label = item.key === "radioAudience" ? t.nav.radioListeners : item.key === "radioSettings" ? t.nav.radioSettingsOn : item.label;
    return { ...item, group: "radio", secondary: true, label };
  });
}

/** The entries this person may open, on this agent's edition. */
export function filterNav(
  items: readonly NavItem[], modules: string[] | null, isAdmin: boolean, only?: ReadonlySet<string>, mediamtx: boolean | null = null,
  off: readonly string[] = [],
): NavItem[] {
  return besideTv(items, modules, off)
    .filter((item) => !item.module || !off.includes(item.module) || item.switches)
    .filter((item) => hasModule(modules, item.module))
    // The service's pages need an agent that says it has it: an agent older than editions is a Nodo, never the service.
    .filter((item) => (item.module !== "service" && item.module !== "landing" && item.module !== "radio" && item.module !== "restream") || Boolean(modules?.includes(item.module)))
    .filter((item) => item.key !== "licenses" || Boolean(modules?.includes("iptv") || modules?.includes("radio") || modules?.includes("restream")))
    .filter((item) => !item.media || !withoutTv(modules))
    .filter((item) => !item.mediamtx || mediamtx !== false)
    .filter((item) => !item.adminOnly || isAdmin)
    .filter((item) => !only || only.has(item.key));
}

export function useNavItems(): NavItem[] {
  const account = useAccount();
  const modules = useAgentInfo((s) => s.modules);
  const mediamtx = useAgentInfo((s) => s.mediamtx);
  const off = useAgentInfo((s) => s.off);
  if (account.status === "rejected") return filterNav(NAV_ITEMS, modules, false, SIGNED_OUT_KEYS, mediamtx, off);
  // The API token has no account to ask: it counts as an administrator. While the account loads, nothing is hidden yet.
  const admin = account.status !== "ready" || account.user?.role === "admin";
  // A reseller's start page is its lines: the entry says so.
  if (account.status === "ready" && account.user?.role === "reseller") {
    return filterNav(NAV_ITEMS, modules, false, RESELLER_KEYS, mediamtx, off).map((item) => (item.key === "home" ? { ...item, label: t.resellers.title, icon: Users } : item));
  }
  // Restreams are for whoever may change them: their keys and accounts are not for a role that only looks.
  if (account.status === "ready" && account.user?.role === "viewer") return filterNav(NAV_ITEMS, modules, false, undefined, mediamtx, off).filter((i) => i.module !== "restream");
  return filterNav(NAV_ITEMS, modules, admin, account.status === "ready" ? navLimit(account.user?.role, account.user?.areas) : undefined, mediamtx, off);
}

function Entry({ item, active, small, rail, route }: { item: NavItem; active: boolean; small?: boolean; rail?: boolean; route?: Route }) {
  const link = (
    <NavLink
      href={hrefOf(item)}
      active={active}
      label={rail ? item.label : undefined}
      className={`group/entry relative flex items-center rounded-xl font-medium transition-colors ${
        rail ? "size-11 justify-center self-center" : `gap-3 px-3 ${small ? "min-h-10 text-sm" : "min-h-11 text-[15px]"}`
      } ${
        active
          ? "bg-[var(--accent-soft)] font-semibold text-[var(--accent-soft-foreground)]"
          : "text-[var(--foreground)]/80 hover:bg-[var(--surface-secondary)] hover:text-[var(--foreground)]"
      }`}
    >
      {active && !rail ? <span aria-hidden className="absolute inset-y-2 -left-4 w-1 rounded-r-full bg-[var(--accent)]" /> : null}
      <item.icon size={small || rail ? 19 : 20} aria-hidden className={active ? "" : "text-[var(--muted)] group-hover/entry:text-[var(--foreground)]"} />
      {rail ? null : <span className="truncate">{item.label}</span>}
    </NavLink>
  );
  return <EntryParts item={item} active={active} rail={rail} route={route} link={link} />;
}

/** Open, an entry shows its parts under it, on a guide line: each part is a view of its own, one click from anywhere. */
function EntryParts({ item, active, rail, route, link }: { item: NavItem; active: boolean; rail?: boolean; route?: Route; link: ReactNode }) {
  const published = useSubnav((s) => s.items);
  const selected = useSubnav((s) => s.selected);
  if (rail || !active || !route) return <>{link}</>;
  const tab = route.name === "iptv" ? route.tab : undefined;
  const parts = item.sub
    ? item.sub.map((s) => ({ id: s.tab, label: s.label, href: hrefFor({ name: "iptv", tab: s.tab }), on: tab === s.tab, mark: undefined as SubnavItem["mark"] }))
    : item.parts
      ? published.map((s) => ({ id: s.id, label: s.label, href: hashWithSection(hrefOf(item), s.id), on: selected === s.id, mark: s.mark }))
      : [];
  if (parts.length === 0) return <>{link}</>;
  return (
    <div className="flex flex-col gap-0.5">
      {link}
      <div className="ml-[1.4rem] flex flex-col gap-0.5 border-l border-[var(--border)] py-0.5 pl-3" role="group" aria-label={item.label}>
        {parts.map((s) => {
          const on = s.on;
          return (
            <NavLink key={s.id} href={s.href} active={on}
              className={`relative flex min-h-9 items-center rounded-lg px-3 text-sm transition-colors ${on
                ? "bg-[var(--surface-secondary)] font-semibold text-[var(--foreground)]"
                : "text-[var(--muted)] hover:bg-[var(--surface-secondary)] hover:text-[var(--foreground)]"}`}>
              {on ? <span aria-hidden className="absolute inset-y-2 -left-[13px] w-0.5 rounded-full bg-[var(--accent)]" /> : null}
              <span className="truncate">{s.label}</span>
              {s.mark ? (
                <span role="img" aria-label={s.mark === "danger" ? t.common.needsAttention : t.nav.unsaved}
                  className={`ml-auto size-2 shrink-0 rounded-full ${s.mark === "danger" ? "bg-[var(--danger)]" : "bg-[var(--warning)]"}`} />
              ) : null}
            </NavLink>
          );
        })}
      </div>
    </div>
  );
}

/** A group that folds: open by preference, and always open while one of its pages is shown. Folded, it says how many pages it holds. */
function Folding({ group, items, route }: { group: (typeof GROUPS)[number]; items: NavItem[]; route: Route }) {
  const stored = usePrefs((s) => s.navOpen[group.id]);
  const setNavOpen = usePrefs((s) => s.setNavOpen);
  const holdsActive = items.some((item) => isActive(item, route));
  const open = stored ?? group.open ?? false;
  const shown = open || holdsActive;
  const id = `nav-${group.id}`;
  return (
    <div className="flex flex-col gap-0.5 border-t border-[var(--border)] pt-3">
      {/* The hint is the wrapper's native tooltip: HeroUI's Button does not pass a title through. */}
      <div title={group.hint} className="flex flex-col">
        <Button
          aria-expanded={shown}
          aria-controls={id}
          onPress={() => setNavOpen(group.id, !shown)}
          className="plain flex min-h-9 items-center gap-2 rounded-lg px-3 text-xs font-semibold uppercase tracking-wider text-[var(--muted)] hover:text-[var(--foreground)]"
        >
          <span className="flex-1 text-left">{group.title}</span>
          {shown ? null : <span className="rounded-full bg-[var(--surface-secondary)] px-2 py-0.5 text-[11px] tabular-nums normal-case tracking-normal">{items.length}</span>}
          <ChevronDown size={16} aria-hidden className={`transition-transform ${shown ? "" : "-rotate-90"}`} />
        </Button>
      </div>
      {shown ? (
        <div id={id} className="flex flex-col gap-0.5">
          {items.map((item) => <Entry key={item.key} item={item} active={isActive(item, route)} small route={route} />)}
        </div>
      ) : null}
    </div>
  );
}

/**
 * Desktop navigation: the name and the server stay on top, the menu scrolls on its own between them and the button
 * that folds it to icons. The day's work first, then the technical groups, each folding.
 */
export function Sidebar() {
  const route = useRoute();
  const items = useNavItems();
  const name = PRODUCT_NAME[useProduct()];
  const rail = usePrefs((s) => s.navRail);
  const setRail = usePrefs((s) => s.setNavRail);
  const reseller = useAccount((s) => s.status === "ready" && s.user?.role === "reseller");
  const groups = GROUPS.map((group) => ({ group, items: items.filter((item) => item.group === group.id) })).filter((g) => g.items.length > 0);
  return (
    <aside
      className={`sticky top-0 hidden h-dvh shrink-0 flex-col border-r border-[var(--border)] bg-[var(--surface)] pt-[calc(env(safe-area-inset-top,0px)+1.25rem)] transition-[width] duration-200 lg:flex ${rail ? "w-[4.75rem]" : "w-64"}`}
      data-testid="sidebar"
    >
      <div className={`flex shrink-0 flex-col gap-5 pb-4 ${rail ? "items-center px-2" : "px-4"}`}>
        <a href={hrefFor({ name: "home" })} className={`flex items-center gap-2.5 ${rail ? "" : "px-2"}`} aria-label={name} title={rail ? name : undefined}>
          <ProductMark size={32} />
          {rail ? null : <span className="font-heading text-xl font-black"><ProductName /></span>}
        </a>
        {rail || reseller ? null : <ServerSelector />}
      </div>
      <nav aria-label="Principal" className={`scroll-area fade-y flex min-h-0 flex-1 flex-col overflow-y-auto overscroll-contain pb-4 ${rail ? "gap-2 px-2" : "gap-3 px-4"}`}>
        {groups.map(({ group, items: groupItems }) =>
          rail ? (
            <div key={group.id} className={`flex flex-col gap-1 ${group.id === "day" ? "" : "border-t border-[var(--border)] pt-2"}`} role="group" aria-label={group.title}>
              {groupItems.map((item) => <Entry key={item.key} item={item} active={isActive(item, route)} rail />)}
            </div>
          ) : group.id === "day" ? (
            <div key={group.id} className="flex flex-col gap-0.5 pb-1">
              {groupItems.map((item) => <Entry key={item.key} item={item} active={isActive(item, route)} route={route} />)}
            </div>
          ) : (
            <Folding key={group.id} group={group} items={groupItems} route={route} />
          ),
        )}
      </nav>
      <div className={`flex shrink-0 border-t border-[var(--border)] py-2 ${rail ? "justify-center px-2" : "px-4"}`} title={rail ? t.nav.expand : t.nav.collapse}>
        <Button
          onPress={() => setRail(!rail)}
          aria-label={rail ? t.nav.expand : t.nav.collapse}
          className={`plain flex min-h-10 items-center gap-3 rounded-xl text-sm text-[var(--muted)] hover:bg-[var(--surface-secondary)] hover:text-[var(--foreground)] ${rail ? "size-11 justify-center" : "w-full px-3"}`}
          data-testid="nav-rail"
        >
          {rail ? <PanelLeftOpen size={19} aria-hidden /> : <PanelLeftClose size={19} aria-hidden />}
          {rail ? null : t.nav.collapse}
        </Button>
      </div>
    </aside>
  );
}
