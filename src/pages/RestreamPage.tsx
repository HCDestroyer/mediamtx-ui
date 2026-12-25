import { useMemo } from "react";
import { ChevronRight } from "lucide-react";
import { ErrorView, LoadingView, problemOf } from "../components/StateViews";
import { restreamApi } from "../core/agent/restream";
import { useActiveAgent } from "../hooks/useAgentClient";
import { hrefFor, useRoute } from "../router";
import { useAccount } from "../store/account";
import { useLoad } from "./radio/common";
import { ControlRoom } from "./restream/ControlRoom";
import { DestinationsView } from "./restream/DestinationsView";
import { LiveView } from "./restream/LiveView";
import { StatsView } from "./restream/StatsView";
import { X } from "./restream/common";

type Tab = "live" | "destinations" | "stats";
const TABS: Tab[] = ["live", "destinations", "stats"];

function Head({ tab }: { tab: Tab }) {
  const h = X.heads[tab];
  return (
    <header>
      <nav aria-label={X.trail} className="flex flex-wrap items-center gap-1 text-xs font-medium text-[var(--muted)]">
        <span>{X.title}</span>
        <ChevronRight size={12} aria-hidden />
        <a href={hrefFor({ name: "restream", tab })} className="rounded hover:text-[var(--foreground)] hover:underline">{h.title}</a>
      </nav>
      <h1 className="page-title">{h.title}</h1>
      <p className="mt-0.5 max-w-2xl text-sm text-[var(--muted)]">{h.subtitle}</p>
    </header>
  );
}

/** «Retransmisión»: channels sent to video platforms and other servers, each part on its own page. */
export default function RestreamPage() {
  const route = useRoute();
  const tab: Tab = route.name === "restream" && TABS.includes(route.tab as Tab) ? (route.tab as Tab) : "live";
  const id = route.name === "restream" && tab === "live" ? route.id : undefined;
  const { client } = useActiveAgent();
  const account = useAccount();
  const isAdmin = account.status !== "ready" || account.user?.role === "admin";
  const api = useMemo(() => (client ? restreamApi(client) : null), [client]);
  const { data, error, reload } = useLoad(useMemo(() => (api ? () => api.overview() : null), [api]), 3000);
  if (!api || !client) return <LoadingView label={X.loading} variant="page" />;
  const wait = error && !data ? <ErrorView title={X.failed} problem={problemOf(error)} onRetry={reload} /> : !data ? <LoadingView label={X.loading} variant="cards" /> : null;
  if (id) return wait ?? <ControlRoom key={id} api={api} client={client} overview={data!} id={id} reload={reload} />;
  return (
    <div className="flex flex-col gap-6" data-testid={`restream-${tab}`}>
      <Head tab={tab} />
      {tab === "stats" ? <StatsView api={api} /> : wait}
      {data && tab === "live" ? <LiveView api={api} client={client} overview={data} reload={reload} /> : null}
      {data && tab === "destinations" ? <DestinationsView api={api} overview={data} reload={reload} isAdmin={isAdmin} /> : null}
    </div>
  );
}
