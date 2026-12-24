import { useEffect, useMemo, useState } from "react";
import { ChevronRight, ListVideo, MonitorSmartphone, Radio, RadioTower, Users, Waypoints, type LucideIcon } from "lucide-react";
import { iptvApi, type IptvSummary } from "../core/agent/iptv";
import { radioApi } from "../core/agent/radio";
import { withoutTv } from "../core/product";
import { useActiveAgent } from "../hooks/useAgentClient";
import { fmt, t } from "../i18n/es";
import { hrefFor } from "../router";
import { useAccount } from "../store/account";
import { moduleOn, useAgentInfo, useHasModule } from "../store/agentInfo";
import { ServiceHome } from "./ServicePage";
import { RadioHome } from "./RadioPage";
import { useChannelsFeed } from "../store/channels";
import { useLoad } from "./radio/common";

const T = t.home;

/** A big, plain shortcut to the day's main jobs. */
function Action({ href, icon: Icon, title, text }: { href: string; icon: LucideIcon; title: string; text: string }) {
  return (
    <a href={href} className="group flex min-h-24 items-start gap-4 rounded-2xl border border-[var(--border)] bg-[var(--surface)] p-5 transition-colors hover:border-[var(--accent)]">
      <span className="grid size-11 shrink-0 place-items-center rounded-xl bg-[var(--accent-soft)] text-[var(--accent-soft-foreground)]">
        <Icon size={22} aria-hidden />
      </span>
      <span className="flex min-w-0 flex-col gap-1">
        <span className="font-heading text-lg font-extrabold">{title}</span>
        <span className="text-sm text-[var(--muted)]">{text}</span>
      </span>
    </a>
  );
}

type Tone = "danger" | "warning" | "accent" | "success";
const DOT: Record<Tone, string> = {
  danger: "bg-[var(--danger)]", warning: "bg-[var(--warning)]", accent: "bg-[var(--accent)]", success: "bg-[var(--success)]",
};

/** One line of "Para hoy": what needs someone, with how many and where to go. */
function Todo({ tone, count, text, href }: { tone: Tone; count: number; text: string; href: string }) {
  return (
    <li>
      <a href={href} className="flex min-h-14 items-center gap-4 rounded-xl px-4 hover:bg-[var(--surface-secondary)]">
        <span className={`size-2.5 shrink-0 rounded-full ${DOT[tone]}`} aria-hidden />
        <span className="min-w-10 text-xl font-bold tabular-nums">{count}</span>
        <span className="flex-1 text-[15px]">{text}</span>
        <ChevronRight size={18} aria-hidden className="text-[var(--muted)]" />
      </a>
    </li>
  );
}

function greeting(now: Date): string {
  const h = now.getHours();
  return h < 12 ? T.morning : h < 19 ? T.afternoon : T.evening;
}

/**
 * HomePage is the panel's first screen: a few big shortcuts and the short list of what needs someone today.
 * It shows only what this edition has: an installation without IPTV sees its channels and services.
 */
export default function HomePage() {
  const modules = useAgentInfo((s) => s.modules);
  // The «Servicio» edition has no subscribers or signals: its start page is the service's own.
  if (modules?.includes("service")) return <ServiceHome />;
  // Nodo Radio on its own: its start page is the stations at a glance. Beside the TV it is one more shortcut.
  if (modules?.includes("radio") && withoutTv(modules)) return <RadioHome />;
  return <NodoHome />;
}

function NodoHome() {
  const account = useAccount();
  // The front desk ("Atención") sees only its own work: subscribers and their TVs.
  const role = account.status === "ready" ? account.user?.role : undefined;
  const support = role === "support";
  // The technician ("Técnico"): the TVs and the signal, never the subscribers' billing.
  const tech = role === "tech";
  const hasIptv = useHasModule("iptv");
  const { client } = useActiveAgent();
  const api = useMemo(() => (client && hasIptv ? iptvApi(client) : null), [client, hasIptv]);
  const [summary, setSummary] = useState<IptvSummary | null>(null);
  const { data } = useChannelsFeed();
  const hasRadio = useAgentInfo((s) => moduleOn(s.modules, s.off, "radio")) && !support && !tech;
  // A role that may not see the stations gets no answer, and then no shortcut either.
  const stations = useLoad(useMemo(() => (client && hasRadio ? () => radioApi(client).stations() : null), [client, hasRadio]), 30_000).data;

  useEffect(() => {
    if (!api) return;
    let alive = true;
    const read = () => void api.summary().then((s) => { if (alive) setSummary(s); }).catch(() => undefined);
    read();
    const timer = window.setInterval(read, 30_000);
    return () => { alive = false; window.clearInterval(timer); };
  }, [api]);

  const name = account.status === "ready" ? account.user?.name : undefined;
  const down = data.channels.filter((c) => c.kind === "configured" && !c.live).length;
  const todos: Array<{ tone: Tone; count: number; text: string; href: string }> = [];
  if (summary) {
    if (summary.overdue && !tech) todos.push({ tone: "warning", count: summary.overdue, text: T.todo.overdue, href: hrefFor({ name: "iptv", tab: "subscribers" }) });
    if (summary.cut && !tech) todos.push({ tone: "danger", count: summary.cut, text: T.todo.cut, href: hrefFor({ name: "iptv", tab: "subscribers" }) });
    if (summary.devicesPending) todos.push({ tone: "accent", count: summary.devicesPending, text: T.todo.devices, href: hrefFor({ name: "iptv", tab: "devices" }) });
    if (summary.zonesWorse) todos.push({ tone: "danger", count: summary.zonesWorse, text: T.todo.zonesWorse, href: hrefFor({ name: "iptv", tab: "quality" }) });
  }
  if (down) todos.push({ tone: "danger", count: down, text: T.todo.channelsDown, href: hrefFor({ name: "channels" }) });
  const stationsHref = hrefFor({ name: "radio", tab: "stations" });
  const quiet = (hasRadio ? stations ?? [] : []).filter((s) => !s.disabled && (!s.live.onAir || s.live.input === "hold")).length;
  if (quiet) todos.push({ tone: "warning", count: quiet, text: T.todo.stationsDown, href: stationsHref });

  return (
    <div className="mx-auto flex w-full max-w-5xl flex-col gap-8">
      <div className="flex flex-col gap-1">
        <h1 className="page-title">{name ? fmt(T.hello, { greeting: greeting(new Date()), name }) : greeting(new Date())}</h1>
        <p className="text-[15px] text-[var(--muted)]">{T.subtitle}</p>
      </div>

      <section aria-label={T.actions} className="grid grid-cols-1 gap-3 sm:grid-cols-2">
        {hasIptv ? (
          <>
            {!tech ? <Action href={hrefFor({ name: "iptv", tab: "subscribers" })} icon={Users} title={T.subscribers} text={T.subscribersText} /> : null}
            <Action href={hrefFor({ name: "iptv", tab: "devices" })} icon={MonitorSmartphone} title={T.devices} text={T.devicesText} />
            {!support && !tech ? <Action href={hrefFor({ name: "iptv", tab: "channels" })} icon={ListVideo} title={T.lineup} text={T.lineupText} /> : null}
          </>
        ) : null}
        {!support ? <Action href={hrefFor({ name: "services" })} icon={Waypoints} title={T.services} text={T.servicesText} /> : null}
        {!hasIptv && !support ? <Action href={hrefFor({ name: "channels" })} icon={Radio} title={T.channels} text={T.channelsText} /> : null}
        {hasRadio && stations ? <Action href={stationsHref} icon={RadioTower} title={T.radio} text={T.radioText} /> : null}
      </section>

      <section aria-labelledby="home-today" className="flex flex-col gap-3">
        <h2 id="home-today" className="text-xl">{T.today}</h2>
        <div className="rounded-2xl border border-[var(--border)] bg-[var(--surface)] p-2">
          {todos.length ? (
            <ul className="flex flex-col divide-y divide-[var(--separator)]" data-testid="home-todos">
              {todos.map((todo) => <Todo key={todo.text} {...todo} />)}
            </ul>
          ) : (
            <p className="px-4 py-5 text-[15px] text-[var(--muted)]" data-testid="home-clear">{T.clear}</p>
          )}
        </div>
      </section>

      <section aria-labelledby="home-numbers" className="flex flex-col gap-3">
        <h2 id="home-numbers" className="text-xl">{T.numbers}</h2>
        <dl className="grid grid-cols-2 gap-3 sm:grid-cols-4">
          {summary ? (
            <>
              <Number label={T.n.active} value={summary.active} />
              <Number label={T.n.subscribers} value={summary.subscribers} />
              <Number label={T.n.watching} value={summary.streams} />
            </>
          ) : null}
          {data.summary.total ? <Number label={T.n.live} value={data.summary.live} of={data.summary.total} /> : null}
        </dl>
      </section>
    </div>
  );
}

function Number({ label, value, of }: { label: string; value: number; of?: number }) {
  return (
    <div className="rounded-2xl border border-[var(--border)] bg-[var(--surface)] px-5 py-4">
      <dt className="text-sm text-[var(--muted)]">{label}</dt>
      <dd className="font-heading text-3xl font-black tabular-nums">
        {value}
        {of !== undefined ? <span className="text-lg font-bold text-[var(--muted)]"> / {of}</span> : null}
      </dd>
    </div>
  );
}
