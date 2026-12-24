import { useMemo } from "react";
import { ChevronRight, Download, Globe, Inbox, Receipt, Settings2, Tags, type LucideIcon } from "lucide-react";
import { landingApi } from "../core/agent/landing";
import { LoadingView } from "../components/StateViews";
import { useActiveAgent } from "../hooks/useAgentClient";
import { hrefFor, useRoute } from "../router";
import { T } from "./landing/common";
import { ContentView } from "./landing/ContentView";
import { DownloadsView } from "./landing/DownloadsView";
import { PlansView } from "./landing/PlansView";
import { LeadsView } from "./landing/LeadsView";
import { OrdersView } from "./landing/OrdersView";
import { SettingsView } from "./landing/SettingsView";

export type LandingTab = "content" | "plans" | "downloads" | "leads" | "orders" | "settings";
const TABS: LandingTab[] = ["content", "plans", "downloads", "leads", "orders", "settings"];
const ICONS: Record<LandingTab, LucideIcon> = { content: Globe, plans: Tags, downloads: Download, leads: Inbox, orders: Receipt, settings: Settings2 };

function Head({ tab }: { tab: LandingTab }) {
  const Icon = ICONS[tab];
  const h = T.heads[tab];
  return (
    <header className="flex items-start gap-4">
      <span className="hidden size-12 shrink-0 place-items-center rounded-2xl bg-[linear-gradient(135deg,var(--accent),color-mix(in_oklab,var(--accent)_55%,#22d3ee))] text-[var(--accent-foreground)] sm:grid">
        <Icon size={22} aria-hidden />
      </span>
      <div className="min-w-0 flex-1">
        <nav aria-label={T.trail} className="flex flex-wrap items-center gap-1 text-xs font-medium text-[var(--muted)]">
          <a href={hrefFor({ name: "landing", tab: "content" })} className="rounded hover:text-[var(--foreground)] hover:underline">{T.title}</a>
          {tab === "content" ? null : (
            <>
              <ChevronRight size={12} aria-hidden />
              <a href={hrefFor({ name: "landing", tab })} className="rounded hover:text-[var(--foreground)] hover:underline">{h.title}</a>
            </>
          )}
        </nav>
        <h1 className="page-title">{h.title}</h1>
        <p className="mt-0.5 max-w-2xl text-sm text-[var(--muted)]">{h.subtitle}</p>
      </div>
    </header>
  );
}

/** «Sitio web»: the public page of the service, edited from the panel (module "landing", Servicio edition). */
export default function LandingPage() {
  const route = useRoute();
  const tab: LandingTab = route.name === "landing" && TABS.includes(route.tab as LandingTab) ? (route.tab as LandingTab) : "content";
  const { client } = useActiveAgent();
  const api = useMemo(() => (client ? landingApi(client) : null), [client]);
  if (!api) return <LoadingView label={T.loading} variant="page" />;
  return (
    <div className="flex min-w-0 flex-col gap-6" data-testid={`landing-page-${tab}`}>
      <Head tab={tab} />
      {tab === "content" ? <ContentView api={api} /> : null}
      {tab === "plans" ? <PlansView api={api} /> : null}
      {tab === "downloads" ? <DownloadsView api={api} /> : null}
      {tab === "leads" ? <LeadsView api={api} /> : null}
      {tab === "orders" ? <OrdersView api={api} /> : null}
      {tab === "settings" ? <SettingsView api={api} /> : null}
    </div>
  );
}
