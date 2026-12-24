import { useCallback, useMemo, type ReactNode } from "react";
import { Button, Card } from "@heroui/react";
import { NodoRadioMark } from "../components/NodoRadioMark";
import { BadgeCheck, ChevronRight, Headphones, Mic, Plus, RadioTower, TriangleAlert } from "lucide-react";
import { radioApi, recordError, silentSources, since } from "../core/agent/radio";
import { KpiCard } from "../components/KpiCard";
import { LoadingView } from "../components/StateViews";
import { useActiveAgent } from "../hooks/useAgentClient";
import { fmt } from "../i18n/es";
import { hrefFor, useRoute } from "../router";
import { useAgentInfo } from "../store/agentInfo";
import { AudienceView } from "./radio/AudienceView";
import { R, useLoad } from "./radio/common";
import { RadioSettingsView } from "./radio/RadioSettings";
import { StationsView } from "./radio/StationsView";

export type RadioTab = "stations" | "audience" | "settings";
const TABS: RadioTab[] = ["stations", "audience", "settings"];

function Head({ tab }: { tab: RadioTab }) {
  const h = R.heads[tab];
  return (
    <header className="flex items-start gap-4">
      <NodoRadioMark size={48} className="hidden sm:block" />
      <div className="min-w-0 flex-1">
        <nav aria-label={R.trail} className="flex flex-wrap items-center gap-1 text-xs font-medium text-[var(--muted)]">
          <span>{R.title}</span>
          <ChevronRight size={12} aria-hidden />
          <a href={hrefFor({ name: "radio", tab })} className="rounded hover:text-[var(--foreground)] hover:underline">{h.title}</a>
        </nav>
        <h1 className="page-title">{h.title}</h1>
        <p className="mt-0.5 max-w-2xl text-sm text-[var(--muted)]">{h.subtitle}</p>
      </div>
    </header>
  );
}

/** Nodo Radio's pages: the stations with their booths and listeners, and the radio port's settings. */
export default function RadioPage() {
  const route = useRoute();
  const tab: RadioTab = route.name === "radio" && TABS.includes(route.tab as RadioTab) ? (route.tab as RadioTab) : "stations";
  const { client } = useActiveAgent();
  const api = useMemo(() => (client ? radioApi(client) : null), [client]);
  const off = useAgentInfo((s) => s.off.includes("radio"));
  if (!api || !client) return <LoadingView label={R.loading} variant="page" />;
  if (off && tab !== "settings") {
    return (
      <div className="flex flex-col gap-6" data-testid="radio-off">
        <Head tab={tab} />
        <Card className="max-w-2xl">
          <Card.Content className="flex flex-wrap items-center gap-3">
            <p className="min-w-0 flex-1 text-sm text-[var(--muted)]">{R.settings.powerOff}</p>
            <Button variant="primary" onPress={() => { window.location.hash = hrefFor({ name: "radio", tab: "settings" }); }}>{R.heads.settings.title}</Button>
          </Card.Content>
        </Card>
      </div>
    );
  }
  return (
    <div className="flex flex-col gap-6" data-testid={`radio-${tab}`}>
      <Head tab={tab} />
      {tab === "stations" ? <StationsView api={api} panelUrl={client.baseUrl} /> : null}
      {tab === "audience" ? <AudienceView api={api} /> : null}
      {tab === "settings" ? <RadioSettingsView api={api} /> : null}
    </div>
  );
}

const H = R.home;

function Attention({ href, children }: { href: string; children: ReactNode }) {
  return (
    <a href={href} className="flex items-start gap-2 rounded-xl px-3 py-2 hover:bg-[var(--surface-secondary)]">
      <TriangleAlert size={16} aria-hidden className="mt-0.5 shrink-0 text-[var(--warning)]" />
      <span className="min-w-0 break-words text-sm">{children}</span>
    </a>
  );
}

/** The start page of the «Radio» edition: what is on the air, who listens, and what needs a look. */
export function RadioHome() {
  const { client } = useActiveAgent();
  const api = useMemo(() => (client ? radioApi(client) : null), [client]);
  const stations = useLoad(useMemo(() => (api ? () => api.stations() : null), [api]), 3000);
  const settings = useLoad(useCallback(() => (api ? api.settings() : Promise.resolve(null)), [api]));
  const license = useLoad(useCallback(() => (api ? api.license() : Promise.resolve(null)), [api]));
  const list = (stations.data ?? []).filter((s) => !s.disabled);
  const onAir = list.filter((s) => s.live.onAir);
  const listeners = list.reduce((n, s) => n + s.live.listeners, 0);
  const peak = list.reduce((n, s) => n + s.live.peak, 0);
  const sources = list.flatMap((s) => s.live.sources.filter((x) => !x.hold));
  const waiting = sources.filter((x) => !x.onAir).length;
  const sessions = list.reduce((n, s) => n + s.live.sessions, 0);
  const stationsHref = hrefFor({ name: "radio", tab: "stations" });
  const attention: ReactNode[] = [
    ...(license.data?.mode === "lapsed" ? [<Attention key="license" href={hrefFor({ name: "radio", tab: "settings" })}>{H.licenseLapsed}</Attention>] : []),
    ...(settings.data?.error ? [<Attention key="port" href={hrefFor({ name: "radio", tab: "settings" })}>{fmt(H.portError, { error: settings.data.error })}</Attention>] : []),
    ...list.filter((s) => !s.live.onAir).map((s) => <Attention key={`off-${s.id}`} href={stationsHref}>{fmt(H.offAir, { name: s.name })}</Attention>),
    ...list.filter((s) => s.live.input === "hold").map((s) => <Attention key={`hold-${s.id}`} href={stationsHref}>{fmt(H.onHold, { name: s.name })}</Attention>),
    ...list.flatMap((s) => silentSources(s.live.sources).map((x) => (
      <Attention key={`quiet-${s.id}-${x.input}`} href={stationsHref}>
        {fmt(H.silent, { name: s.name, input: x.name || x.input, t: x.silentSince ? since(x.silentSince) : "—" })}
      </Attention>
    ))),
    ...list.filter((s) => s.recording?.error).map((s) => (
      <Attention key={`rec-${s.id}`} href={stationsHref}>{fmt(H.recordFailing, { name: s.name, error: recordError(s.recording?.error) })}</Attention>
    )),
  ];
  return (
    <div className="flex flex-col gap-6" data-testid="radio-home">
      <header>
        <h1 className="page-title">{R.title}</h1>
        <p className="mt-0.5 text-sm text-[var(--muted)]">{H.title}</p>
      </header>
      {!stations.data ? <LoadingView label={R.loading} variant="cards" /> : (
        <>
          <div className="grid gap-3 sm:grid-cols-2 xl:grid-cols-4">
            <a href={stationsHref}>
              <KpiCard icon={<RadioTower size={16} aria-hidden />} label={H.onAir} value={String(onAir.length)} hint={fmt(H.onAirHint, { n: list.length })} />
            </a>
            <a href={hrefFor({ name: "radio", tab: "audience" })}>
              <KpiCard icon={<Headphones size={16} aria-hidden />} label={H.listeners} value={String(listeners)} hint={fmt(H.listenersHint, { n: peak })} />
            </a>
            <a href={stationsHref}>
              <KpiCard icon={<Mic size={16} aria-hidden />} label={H.sources} value={String(sources.length)} hint={fmt(H.sourcesHint, { n: waiting })} />
            </a>
            <KpiCard icon={<Headphones size={16} aria-hidden />} label={H.sessions} value={String(sessions)} />
          </div>
          {list.length === 0 ? (
            <Card>
              <Card.Content className="flex flex-wrap items-center gap-3">
                <span className="flex-1 text-sm text-[var(--muted)]">{H.none}</span>
                <Button variant="primary" onPress={() => { window.location.hash = stationsHref; }}><Plus size={16} aria-hidden /> {H.create}</Button>
              </Card.Content>
            </Card>
          ) : (
            <Card>
              <Card.Header><Card.Title>{H.attention}</Card.Title></Card.Header>
              <Card.Content className="flex flex-col gap-1" data-testid="radio-attention">
                {attention.length ? attention : <p className="flex items-center gap-2 text-sm text-[var(--muted)]"><BadgeCheck size={16} aria-hidden className="text-[var(--success)]" /> {H.allGood}</p>}
              </Card.Content>
            </Card>
          )}
        </>
      )}
    </div>
  );
}
