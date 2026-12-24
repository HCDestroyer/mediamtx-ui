import { useMemo } from "react";
import { Inbox, Receipt } from "lucide-react";
import { landingApi } from "../../core/agent/landing";
import { KpiCard } from "../../components/KpiCard";
import { useActiveAgent } from "../../hooks/useAgentClient";
import { fmt } from "../../i18n/es";
import { hrefFor } from "../../router";
import { useHasModule } from "../../store/agentInfo";
import { T, useLoad } from "./common";

const H = T.home;

/** On the service's start page: what the website brought in and still needs an answer. */
export function LandingHomeCards() {
  const has = useHasModule("landing");
  const { client } = useActiveAgent();
  const api = useMemo(() => (client && has ? landingApi(client) : null), [client, has]);
  const summary = useLoad(useMemo(() => (api ? () => api.summary() : null), [api]));
  const s = summary.data;
  if (!s) return null;
  return (
    <div className="grid gap-3 sm:grid-cols-2" data-testid="landing-home">
      <a href={hrefFor({ name: "landing", tab: "leads" })}>
        <KpiCard icon={<Inbox size={16} aria-hidden />} label={H.leads} value={String(s.newLeads)} hint={H.leadsHint} tone={s.newLeads ? "warning" : undefined} />
      </a>
      <a href={hrefFor({ name: "landing", tab: "orders" })}>
        <KpiCard icon={<Receipt size={16} aria-hidden />} label={H.orders} value={String(s.pendingOrders)} hint={fmt(H.ordersHint, { n: s.reviewOrders })}
          tone={s.reviewOrders ? "warning" : undefined} />
      </a>
    </div>
  );
}
