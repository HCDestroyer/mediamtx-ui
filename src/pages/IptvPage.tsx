import { useCallback, useEffect, useMemo, useState } from "react";
import { LogosSection } from "../components/LogoGallery";
import { CatalogTransfer } from "../components/CatalogTransfer";
import { Alert } from "@heroui/react";
import { Users, CircleCheck, Clock, Ban, Radio, MonitorSmartphone, Link2 } from "lucide-react";
import { iptvApi, playerUrls, type IptvConfig, type IptvSummary, setLogoBase } from "../core/agent/iptv";
import { areaOf } from "../components/Sidebar";
import { ErrorView, LoadingView, problemOf } from "../components/StateViews";
import { useActiveAgent } from "../hooks/useAgentClient";
import { fmt, t } from "../i18n/es";
import { hrefFor, useRoute } from "../router";
import { useAccount } from "../store/account";
import { ResellersSection } from "./resellers/OperatorResellers";
import { CategoriesSection, ChannelsSection } from "./iptv/channels";
import { CollectionsSection } from "./iptv/collections";
import { DevicesSection } from "./iptv/devices";
import { ImportSection } from "./iptv/importer";
import { MessagesSection } from "./iptv/messages";
import { RadiosSection } from "./iptv/radios";
import { BouquetsSection, PackagesSection } from "./iptv/packages";
import { AudienceSection, QualitySection } from "./iptv/quality";
import { SettingsSection } from "./iptv/settings";
import { AREA_ICON, Danger, Kpi, LineupSwitch, PageHead, SUPPORT_TABS, T, TECH_TABS, type Catalog } from "./iptv/shared";
import { SubscribersSection } from "./iptv/subscribers";

export default function IptvPage() {
  const { client, agent } = useActiveAgent();
  const account = useAccount();
  const isAdmin = account.status !== "ready" || account.user?.role === "admin";
  const isSupport = account.status === "ready" && account.user?.role === "support";
  const isTech = account.status === "ready" && account.user?.role === "tech";
  const api = useMemo(() => (client ? iptvApi(client) : null), [client]);
  if (client) setLogoBase(client.baseUrl);
  const [catalog, setCatalog] = useState<Catalog | null>(null);
  const [summary, setSummary] = useState<IptvSummary | null>(null);
  const [config, setConfig] = useState<IptvConfig | null>(null);
  const [failed, setFailed] = useState<ReturnType<typeof problemOf> | null>(null);
  // The tab lives in the address (#/iptv/devices), so the menu can open one and Back returns to the last.
  const route = useRoute();
  const tab = (route.name === "iptv" && route.tab) || "subscribers";
  const setTab = (id: string) => { window.location.hash = hrefFor({ name: "iptv", tab: id }); };
  const host = useMemo(() => {
    try {
      return new URL(agent?.url ?? window.location.href).host;
    } catch {
      return window.location.host;
    }
  }, [agent?.url]);

  const load = useCallback(async () => {
    if (!api) return;
    try {
      const [channels, categories, bouquets, packages, sum, cfg] = await Promise.all([api.channels(), api.categories(), api.bouquets(), api.packages(), api.summary(), api.config()]);
      setCatalog({ channels, categories, bouquets, packages });
      setSummary(sum);
      setConfig(cfg);
      setFailed(null);
    } catch (e) {
      setFailed(problemOf(e));
    }
  }, [api]);

  useEffect(() => {
    void load();
    const timer = window.setInterval(() => { if (api) void api.summary().then(setSummary).catch(() => undefined); }, 10_000);
    return () => window.clearInterval(timer);
  }, [load, api]);

  if (!client || !api) {
    return <p className="text-sm text-[var(--muted)]">{T.noServer} <a className="underline" href={hrefFor({ name: "servers" })}>{t.play.noAgentAction}</a></p>;
  }

  const allTabs = catalog ? [
    { id: "subscribers", label: T.tabs.subscribers, content: <SubscribersSection api={api} catalog={catalog} config={config} host={host} onChange={() => void load()} /> },
    { id: "collections", label: T.tabs.collections, content: <CollectionsSection api={api} /> },
    { id: "import", label: T.tabs.import, content: <ImportSection api={api} catalog={catalog} isAdmin={isAdmin} onChange={() => void load()} /> },
    { id: "resellers", label: t.nav.resellers, content: <ResellersSection client={client} packages={catalog.packages} publicUrls={config ? config.publicUrls ?? [] : undefined} /> },
    { id: "devices", label: T.tabs.devices, invalid: Boolean(summary?.devicesPending), content: <DevicesSection api={api} catalog={catalog} onChange={() => void load()} /> },
    { id: "quality", label: T.tabs.quality, content: <QualitySection api={api} /> },
    { id: "messages", label: T.tabs.messages, content: <MessagesSection api={api} catalog={catalog} /> },
    // In the order the offer is built: channels, the categories that order them on the TV, the bouquets that group
    // them and the packages made of bouquets that subscribers buy.
    { id: "channels", label: T.tabs.channels, count: catalog.channels.length, content: <ChannelsSection api={api} catalog={catalog} onChange={() => void load()} /> },
    { id: "categories", label: T.tabs.categories, count: catalog.categories.length, content: <CategoriesSection api={api} catalog={catalog} onChange={() => void load()} /> },
    { id: "bouquets", label: T.tabs.bouquets, count: catalog.bouquets.length, content: <BouquetsSection api={api} catalog={catalog} onChange={() => void load()} /> },
    { id: "packages", label: T.tabs.packages, count: catalog.packages.length, content: <PackagesSection api={api} catalog={catalog} onChange={() => void load()} /> },
    { id: "radios", label: T.tabs.radios, content: <RadiosSection api={api} catalog={catalog} /> },
    { id: "logos", label: T.tabs.logos, content: <LogosSection api={api} channels={catalog.channels} onChange={() => void load()} /> },
    { id: "audience", label: T.tabs.audience, content: <AudienceSection api={api} /> },
    ...(config ? [{ id: "settings", label: T.tabs.settings, invalid: !summary?.listening, content: <SettingsSection api={api} client={client} channels={catalog.channels} config={config} isAdmin={isAdmin} host={host} onSaved={(c) => { setConfig(c); void load(); }} onCatalog={() => void load()} /> }] : []),
  ] : [];
  // The front desk ("Atención") works with subscribers, their TVs and who is watching; the catalog stays with operators.
  const area = areaOf(tab);
  const limit = isSupport ? SUPPORT_TABS : isTech ? TECH_TABS : null;
  const tabs = (limit ? allTabs.filter((tab) => limit.has(tab.id)) : allTabs).filter((x) => areaOf(x.id) === area);
  const head = T.areas[area];
  // Canales y paquetes is split in the menu (a submenu), so each part is a view of its own with its own header.
  const part = area === "lineup" ? T.lineupParts[tab as keyof typeof T.lineupParts] ?? T.lineupParts.channels : null;
  const shownTab = tabs.find((x) => x.id === tab) ?? tabs[0];
  const toConnections = () => { window.location.hash = hrefFor({ name: "connections" }); };

  return (
    <div className="mx-auto flex w-full max-w-5xl flex-col gap-6">
      <PageHead icon={AREA_ICON[area]} trail={part ? [{ label: head.title, href: hrefFor({ name: "iptv", tab: "channels" }) }] : []}
        title={part?.title ?? head.title} subtitle={part?.subtitle ?? head.subtitle} />
      {area === "lineup" && catalog ? <LineupSwitch catalog={catalog} tab={shownTab?.id ?? "channels"} onSelect={setTab} /> : null}
      {area === "lineup" && tab !== "radios" && catalog && isAdmin ? <CatalogTransfer api={api} onDone={() => void load()} /> : null}
      {failed && catalog === null ? <ErrorView title={T.loadFailed} problem={failed} onRetry={load} autoRetry={15} /> : null}
      {failed && catalog !== null ? <Danger>{T.stale}</Danger> : null}
      {summary && catalog && (area === "subscribers" || area === "devices") ? (
        <div className="grid gap-3 [grid-template-columns:repeat(auto-fill,minmax(9.5rem,1fr))] sm:[grid-template-columns:repeat(auto-fill,minmax(11rem,1fr))]" data-testid="iptv-summary">
          {area === "subscribers" ? (
            <>
              <Kpi icon={Users} label={T.kpi.subscribers} value={summary.subscribers} />
              <Kpi icon={CircleCheck} label={T.kpi.active} value={summary.active} tone="success" />
              <Kpi icon={Clock} label={T.kpi.overdue} value={summary.overdue} tone="warning" />
              <Kpi icon={Ban} label={T.kpi.cut} value={summary.cut} tone="danger" />
              <Kpi icon={Radio} label={T.kpi.streams} value={summary.streams} tone="accent" onPress={toConnections} />
              {summary.linked ? <Kpi icon={Link2} label={T.kpi.linked} value={summary.linked} /> : null}
            </>
          ) : (
            <>
              <Kpi icon={MonitorSmartphone} label={T.kpi.devicesPending} value={summary.devicesPending ?? 0} tone="warning" testId="iptv-dev-pending" />
              <Kpi icon={Radio} label={T.kpi.streams} value={summary.streams} tone="accent" onPress={toConnections} />
            </>
          )}
        </div>
      ) : null}
      {summary && config && !summary.listening ? (
        <Alert status="warning"><Alert.Indicator /><Alert.Content><Alert.Description>{T.off}</Alert.Description></Alert.Content></Alert>
      ) : null}
      {summary?.listening && config && area === "iptvSettings" ? (
        <p className="flex items-center gap-2 rounded-xl border border-[var(--border)] bg-[var(--surface)] px-3.5 py-2.5 text-xs text-[var(--muted)]">
          <span className="size-2 shrink-0 rounded-full bg-[var(--success)]" aria-hidden />{fmt(T.on, { address: playerUrls(config.listen, host, "", "").server })}
        </p>
      ) : null}
      {catalog === null && !failed ? <LoadingView variant="page" rows={4} /> : null}
      {catalog && shownTab ? <div className="flex flex-col gap-5" key={shownTab.id}>{shownTab.content}</div> : null}
    </div>
  );
}
