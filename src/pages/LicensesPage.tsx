import { useCallback, useMemo } from "react";
import { Card, Chip } from "@heroui/react";
import { ArrowRight, RadioTower } from "lucide-react";
import { iptvApi } from "../core/agent/iptv";
import { radioApi } from "../core/agent/radio";
import { restreamApi } from "../core/agent/restream";
import { ErrorView, LoadingView, problemOf } from "../components/StateViews";
import { useActiveAgent } from "../hooks/useAgentClient";
import { t } from "../i18n/es";
import { hrefFor } from "../router";
import { useAccount } from "../store/account";
import { moduleOn, useAgentInfo } from "../store/agentInfo";
import { BondingLicense } from "./licenses/BondingLicense";
import { TvLicense } from "./licenses/TvLicense";
import { useLoad } from "./radio/common";
import { LicenseCard } from "./radio/LicenseCard";

const T = t.licenses;

/** Every license of this server in one place: whichever products it has. */
export default function LicensesPage() {
  const { client } = useActiveAgent();
  const account = useAccount();
  const canEdit = account.status !== "ready" || account.user?.role === "admin";
  const modules = useAgentInfo((s) => s.modules);
  const off = useAgentInfo((s) => s.off);
  const hasTv = moduleOn(modules, off, "iptv");
  const hasRadio = Boolean(modules?.includes("radio"));
  const radioOn = moduleOn(modules, off, "radio");
  const tv = useMemo(() => (client && hasTv ? iptvApi(client) : null), [client, hasTv]);
  const radio = useMemo(() => (client && radioOn ? radioApi(client) : null), [client, radioOn]);
  const canReceive = moduleOn(modules, off, "restream");
  const restream = useMemo(() => (client && canReceive ? restreamApi(client) : null), [client, canReceive]);
  const config = useLoad(useMemo(() => (tv ? () => tv.config() : null), [tv]));
  const plan = useLoad(useMemo(() => (radio ? () => radio.license() : null), [radio]));
  // The rest of the settings goes back as it is on the server now, not as it was when the page opened.
  const saveTv = useCallback(async (license: string) => {
    if (tv) await tv.saveConfig({ ...(await tv.config()), license });
  }, [tv]);
  if (!client || !modules) return <LoadingView label={T.loading} variant="page" />;
  const tvHas = config.data?.license === "set";
  const reload = () => { config.reload(); plan.reload(); };
  return (
    <div className="flex flex-col gap-6" data-testid="licenses">
      <header>
        <h1 className="page-title">{T.title}</h1>
        <p className="mt-0.5 max-w-2xl text-sm text-[var(--muted)]">{T.subtitle}</p>
        {canEdit ? null : <p className="mt-1 text-sm text-[var(--muted)]">{T.readOnly}</p>}
      </header>
      <div className="grid items-start gap-4 xl:grid-cols-2">
        {!tv ? null : config.error && !config.data ? <ErrorView title={T.failed} problem={problemOf(config.error)} onRetry={config.reload} />
          : !config.data ? <LoadingView label={T.loading} rows={3} /> : (
            <TvLicense api={tv} has={tvHas} canEdit={canEdit} onSave={saveTv} onDone={reload}
              also={radio && plan.data && plan.data.canCheck && !plan.data.hint ? { name: T.radio.name, save: (key) => radio.setLicense(key) } : undefined} />
          )}
        {radio ? (
          <LicenseCard api={radio} canEdit={canEdit} onDone={reload} version={plan.data?.hint ?? ""}
            also={tv && config.data && !tvHas ? { name: T.tv.name, save: saveTv } : undefined} />
        ) : hasRadio ? <RadioOff /> : null}
        {restream ? <BondingLicense api={restream} canEdit={canEdit} /> : null}
      </div>
    </div>
  );
}

function RadioOff() {
  return (
    <Card data-testid="radio-license-off">
      <Card.Header className="flex flex-row flex-wrap items-center gap-3">
        <RadioTower size={18} aria-hidden className="shrink-0 text-[var(--muted)]" />
        <Card.Title className="min-w-0 flex-1">{T.radio.name}</Card.Title>
        <Chip size="sm" variant="soft">{T.radio.off}</Chip>
      </Card.Header>
      <Card.Content className="flex flex-col gap-4">
        <p className="text-sm">{T.radio.offText}</p>
        <a href={hrefFor({ name: "radio", tab: "settings" })} className="inline-flex items-center gap-1 self-start text-sm font-semibold underline">{T.radio.turnOn} <ArrowRight size={14} aria-hidden /></a>
      </Card.Content>
    </Card>
  );
}
