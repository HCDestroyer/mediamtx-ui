import { useCallback, useEffect, useMemo, useState } from "react";
import { StickyBar } from "../components/StickyBar";
import { AlertDialog, Alert, Button, Chip, EmptyState, ListBox, SearchField, Select, Spinner, Tabs, ToggleButton, toast, useOverlayState } from "@heroui/react";
import { ArrowDown, ArrowUp, ChevronsDownUp, ChevronsUpDown, Link2, TriangleAlert } from "lucide-react";
import { Choice } from "../components/Choice";
import { ConnectionsTable, protoLabel } from "../components/ConnectionsTable";
import { KpiCard } from "../components/KpiCard";
import RejectedAttempts from "../components/RejectedAttempts";
import { SwitchField } from "../components/SwitchField";
import { iptvApi, type IptvChannel, type IptvSession } from "../core/agent/iptv";
import { hasModule, useAgentInfo } from "../store/agentInfo";
import {
  emptyKind, filterRows, groupRows, iptvRows, LOSS_WARN_PCT, mediaRows, nodoRows, NO_FILTERS, protosPresent, RTT_WARN_MS, sortRows, summarize,
  type ConnFilters, type ConnOrigin, type ConnRow, type ConnView, type ProtoKey, type Sort,
} from "../core/connectionsView";
import { formatMbps } from "../core/format";
import { kickConnection, PROTOCOLS, type Connection, type Proto } from "../core/mediamtx/connections";
import { useActiveAgent } from "../hooks/useAgentClient";
import { useMediaMtxConnections, useNodoConnections } from "../hooks/useConnectionsData";
import { apiErrorMessage, usePathApi } from "../hooks/usePathApi";
import { fmt, t } from "../i18n/es";
import { usePrefs } from "../store/prefs";
import { useServers, selectActiveServer } from "../store/servers";

const PROTO_ORDER: readonly ProtoKey[] = ["iptv-hls", "iptv-ts", ...PROTOCOLS.map((p) => p.proto), "srt-in", "srt-out", "play"];

/** Subscribers watching now, from the IPTV module: polled like the rest, with the channel names to group them. */
function useIptvSessions(client: ReturnType<typeof useActiveAgent>["client"], enabled: boolean, pollMs: number) {
  const api = useMemo(() => (client && enabled ? iptvApi(client) : null), [client, enabled]);
  const [list, setList] = useState<IptvSession[] | null>(null);
  const [channels, setChannels] = useState<IptvChannel[]>([]);
  const [now, setNow] = useState(() => Date.now());
  const load = useCallback(async () => {
    if (!api) return;
    try {
      setList(await api.sessions());
      setNow(Date.now());
    } catch {
      setList((l) => l ?? []);
    }
  }, [api]);
  useEffect(() => {
    setList(null);
    if (!api) return;
    void api.channels().then(setChannels).catch(() => undefined);
    void load();
    const id = setInterval(() => void load(), Math.max(pollMs, 3000));
    return () => clearInterval(id);
  }, [api, load, pollMs]);
  return { api, list, channels, now, reload: load };
}
/** Above this many connections the list opens grouped by channel, unless the person chose otherwise. */
const GROUP_AUTO_ABOVE = 8;
const GROUP_KEY = "nodo:connections-group";

function readGroupPref(): boolean | null {
  try {
    const v = localStorage.getItem(GROUP_KEY);
    return v === "1" ? true : v === "0" ? false : null;
  } catch {
    return null;
  }
}

export default function ConnectionsPage() {
  const server = useServers(selectActiveServer);
  const api = usePathApi();
  const agent = useActiveAgent().client;
  const pollMs = usePrefs((s) => s.pollIntervalMs);
  const mtx = useMediaMtxConnections(api.client, pollMs);
  const nodo = useNodoConnections(agent, pollMs);
  const modules = useAgentInfo((s) => s.modules);
  const iptv = useIptvSessions(agent, hasModule(modules, "iptv"), pollMs);
  const [kickingSub, setKickingSub] = useState<{ id: number; name: string } | null>(null);
  const [filters, setFilters] = useState<ConnFilters>(NO_FILTERS);
  const [sort, setSort] = useState<Sort | null>(null);
  const [groupPref, setGroupPref] = useState<boolean | null>(readGroupPref);
  const [collapsed, setCollapsed] = useState<ReadonlySet<string>>(new Set());
  const [tab, setTab] = useState<"all" | "rejected">("all");
  const [kicking, setKicking] = useState<Connection | null>(null);
  const confirm = useOverlayState();
  const client = api.client;

  const all = useMemo(() => {
    const name = (id: string) => {
      const c = iptv.channels.find((x) => x.serviceId === id);
      return { name: c?.name ?? id, number: c?.number };
    };
    const subs = iptvRows(iptv.list ?? [], name);
    // A subscriber's M3U stream is also one of the agent's Play viewers: shown once, as the subscriber.
    const host = (a: string) => (a.startsWith("[") ? a.slice(1, a.indexOf("]")) : a.split(":").length === 2 ? a.split(":")[0]! : a);
    const watching = new Set(subs.map((r) => `${host(r.address)}|${r.group}`));
    const own = nodoRows(nodo.list ?? []).filter((r) => r.proto !== "play" || !watching.has(`${host(r.address)}|${r.group}`));
    return [...subs, ...mediaRows(mtx.list ?? [], mtx.rates), ...own];
  }, [mtx.list, mtx.rates, nodo.list, iptv.list, iptv.channels]);
  const shown = useMemo(() => sortRows(filterRows(all, filters), sort), [all, filters, sort]);
  // The automatic choice is made once, from the first list that has rows, so rows coming and going never flip the layout.
  const [autoGroup, setAutoGroup] = useState<boolean | null>(null);
  useEffect(() => {
    if (autoGroup === null && all.length > 0) setAutoGroup(all.length > GROUP_AUTO_ABOVE);
  }, [all.length, autoGroup]);
  const grouped = groupPref ?? autoGroup ?? false;
  const groups = useMemo(() => (grouped ? groupRows(shown, sort) : null), [grouped, shown, sort]);
  const present = useMemo(() => protosPresent(all, PROTO_ORDER), [all]);
  const summary = useMemo(() => summarize(all), [all]);

  const setFilter = useCallback(<K extends keyof ConnFilters>(key: K, value: ConnFilters[K]) => setFilters((f) => ({ ...f, [key]: value })), []);
  const toggleGroup = useCallback((id: string) => setCollapsed((cur) => {
    const next = new Set(cur);
    if (!next.delete(id)) next.add(id);
    return next;
  }), []);
  const askKick = useCallback((row: ConnRow) => {
    if (row.kickSubscriber) {
      setKicking(null);
      setKickingSub(row.kickSubscriber);
      confirm.open();
      return;
    }
    if (!row.kick) return;
    setKickingSub(null);
    setKicking(row.kick);
    confirm.open();
  }, [confirm]);

  const frame = (children: React.ReactNode) => (
    <div className="flex flex-col gap-5">
      <div>
        <h1 className="page-title">{t.connections.title}</h1>
        <p className="text-sm text-[var(--muted)]">{t.connections.subtitle}</p>
      </div>
      {children}
    </div>
  );

  if (!server) {
    return frame(<EmptyState className="py-16 text-center text-sm text-[var(--muted)]">{t.connections.noServer}</EmptyState>);
  }
  // A source that cannot be asked (no MediaMTX connected, no agent) counts as settled: it must not hold the page back.
  const mtxSettled = !client || mtx.list !== null || mtx.problem !== null;
  const nodoSettled = !agent || nodo.list !== null || nodo.failed;
  const iptvSettled = !iptv.api || iptv.list !== null;
  if (!client && !agent) {
    return frame(
      <div className="grid place-items-center py-16" role="status" aria-label={t.connections.connecting}>
        <Spinner />
      </div>,
    );
  }
  const kind = emptyKind({ settled: mtxSettled && nodoSettled && iptvSettled, total: all.length, shown: shown.length });
  const origins = (["iptv", "mediamtx", "nodo"] as const).filter((o) => summary.byOrigin[o] > 0);
  const bothOrigins = origins.length > 1 || filters.origin !== "all";
  const anyCollapsed = groups ? groups.some((g) => collapsed.has(g.id)) : false;
  const now = Math.max(mtx.now, nodo.now, iptv.now);
  const showTabs = nodo.rejected.length > 0;
  const activeTab = showTabs ? tab : "all";

  const doKickSub = async (s: { id: number; name: string }) => {
    if (!iptv.api) return;
    try {
      await iptv.api.kick(s.id);
      toast.success(t.connections.iptv.kicked);
      void iptv.reload();
    } catch (error) {
      toast.danger(t.connections.kickFailed, { description: apiErrorMessage(error, "") || undefined });
    }
  };

  const doKick = async (conn: Connection) => {
    if (!client) return;
    try {
      await kickConnection(client, conn);
      toast.success(t.connections.kicked);
      mtx.remove(conn.key);
    } catch (error) {
      toast.danger(t.connections.kickFailed, { description: apiErrorMessage(error, "") || undefined });
    }
  };

  return frame(
    <>
      {mtx.problem ? (
        <Alert status="warning">
          <Alert.Content>
            <Alert.Description>{mtx.problem === "unauthorized" ? t.connections.unauthorized : t.connections.unreachable}</Alert.Description>
          </Alert.Content>
        </Alert>
      ) : null}
      {nodo.failed ? (
        <Alert status="warning">
          <Alert.Content>
            <Alert.Description>{t.connections.channels.unreachable}</Alert.Description>
          </Alert.Content>
        </Alert>
      ) : null}
      {!client && !iptv.api ? <p className="text-xs text-[var(--muted)]" data-testid="no-mediamtx">{t.connections.view.noMediamtx}</p> : null}

      {/* The two pages of this screen come first: everything under them belongs to the one chosen. */}
      {showTabs ? (
        <Tabs selectedKey={activeTab} onSelectionChange={(k) => setTab(String(k) === "rejected" ? "rejected" : "all")} className="w-full sm:w-fit">
          <Tabs.ListContainer>
            <Tabs.List aria-label={t.connections.title}>
              <Tabs.Tab id="all" className="whitespace-nowrap">
                {t.connections.view.tabAll}
                <Tabs.Indicator />
              </Tabs.Tab>
              <Tabs.Tab id="rejected" className="whitespace-nowrap">
                {t.connections.view.tabRejected}
                <Chip size="sm" variant="soft" color="warning" className="ml-1.5">{nodo.rejected.length}</Chip>
                <Tabs.Indicator />
              </Tabs.Tab>
            </Tabs.List>
          </Tabs.ListContainer>
        </Tabs>
      ) : null}

      {activeTab === "rejected" ? (
        <RejectedAttempts list={nodo.rejected} now={now} />
      ) : (
        <>
          <div className="grid grid-cols-2 gap-3 lg:grid-cols-4 lg:gap-4" data-testid="summary">
            <KpiCard
              icon={<Link2 size={15} aria-hidden />} label={t.connections.view.kpiTotal} value={String(summary.total)}
              hint={fmt(t.connections.view.kpiTotalHint, { pub: summary.publishers, read: summary.readers })}
            />
            <KpiCard
              icon={<TriangleAlert size={15} aria-hidden />} label={t.connections.view.kpiIssues} value={String(summary.issues)}
              tone={summary.issues > 0 ? "warning" : undefined}
              hint={fmt(t.connections.view.kpiIssuesHint, { loss: LOSS_WARN_PCT, rtt: RTT_WARN_MS })}
            />
            <KpiCard icon={<ArrowDown size={15} aria-hidden />} label={t.connections.view.kpiIn} value={formatMbps(summary.inMbps)} unit={t.connections.view.mbps} />
            <KpiCard icon={<ArrowUp size={15} aria-hidden />} label={t.connections.view.kpiOut} value={formatMbps(summary.outMbps)} unit={t.connections.view.mbps} />
          </div>

          {/* Same order as Rutas: search, then the quick views with their counts; they stay in place while the list scrolls. */}
          <StickyBar label={t.connections.search}>
          <div className="flex flex-col gap-3 sm:flex-row sm:flex-wrap sm:items-center">
            <SearchField value={filters.query} onChange={(v) => setFilter("query", v)} aria-label={t.connections.search} className="w-full min-w-0 sm:w-80">
              <SearchField.Group>
                <SearchField.SearchIcon />
                <SearchField.Input placeholder={t.connections.search} />
                <SearchField.ClearButton />
              </SearchField.Group>
            </SearchField>
            {/* The quick views as one segmented row: it wraps on a phone, never stacks or scrolls sideways. */}
            <Choice<ConnView> aria-label={t.connections.view.showLabel} value={filters.view} onChange={(v) => setFilter("view", v)} isDetached
              className="flex flex-wrap gap-1 rounded-xl bg-[var(--surface-secondary)] p-1">
              {([
                ["all", t.connections.view.showAll, summary.total],
                ["publisher", t.connections.view.showPublishers, summary.publishers],
                ["reader", t.connections.view.showReaders, summary.readers],
                ["issues", t.connections.view.showIssues, summary.issues],
              ] as const).map(([id, label, n]) => {
                const on = filters.view === id;
                return (
                  <ToggleButton key={id} id={id}
                    className={`plain flex items-center gap-1.5 whitespace-nowrap rounded-lg px-3 py-1.5 text-sm font-medium transition-colors ${on
                      ? "bg-[var(--surface)] text-[var(--foreground)] shadow-sm" : "text-[var(--muted)] hover:text-[var(--foreground)]"}`}>
                    {label}
                    <span className={`rounded-full px-1.5 text-xs tabular-nums ${id === "issues" && n > 0 ? "bg-[color-mix(in_oklab,var(--warning)_20%,transparent)] text-[var(--warning)]" : ""}`}>{n}</span>
                  </ToggleButton>
                );
              })}
            </Choice>
          </div>

          {/* Protocol chips are both the breakdown and the filter; origin and grouping sit at the end of the same line. */}
          <div className="flex flex-wrap items-center gap-x-3 gap-y-2">
            <div role="group" aria-label={t.connections.view.protoFilter} className="flex flex-wrap gap-1.5">
              <ProtoButton label={t.connections.allProtocols} n={summary.total} active={filters.proto === "all"} onPress={() => setFilter("proto", "all")} />
              {present.map((p) => (
                <ProtoButton key={p} label={protoLabel(p)} n={summary.byProto.get(p) ?? 0} active={filters.proto === p}
                  onPress={() => setFilter("proto", filters.proto === p ? "all" : p)} />
              ))}
            </div>
            <div className="flex w-full flex-wrap items-center gap-3 sm:w-auto lg:ml-auto">
              {bothOrigins ? (
                <FilterSelect label={t.connections.view.colOrigin} value={filters.origin} onChange={(v) => setFilter("origin", v as "all" | ConnOrigin)} className="w-full sm:w-56"
                  options={[
                    ["all", t.connections.view.allOrigins],
                    ...(iptv.api ? [["iptv", `${t.connections.iptv.origin} (${summary.byOrigin.iptv})`] as [string, string]] : []),
                    ["mediamtx", `${t.connections.view.originMediamtx} (${summary.byOrigin.mediamtx})`],
                    ["nodo", `${t.connections.view.originNodo} (${summary.byOrigin.nodo})`],
                  ]} />
              ) : null}
              {groups && groups.length > 1 ? (
                // Icon only on phones, so it shares the line with the switch; the name stays for screen readers.
                <Button size="sm" variant="ghost" onPress={() => setCollapsed(anyCollapsed ? new Set() : new Set(groups.map((g) => g.id)))} {...{ title: anyCollapsed ? t.connections.view.expandAll : t.connections.view.collapseAll }}>
                  {anyCollapsed ? <ChevronsUpDown size={14} aria-hidden /> : <ChevronsDownUp size={14} aria-hidden />}
                  <span className="max-sm:sr-only">{anyCollapsed ? t.connections.view.expandAll : t.connections.view.collapseAll}</span>
                </Button>
              ) : null}
              <SwitchField
                label={t.connections.view.group}
                isSelected={grouped}
                onChange={(v) => {
                  setGroupPref(v);
                  try {
                    localStorage.setItem(GROUP_KEY, v ? "1" : "0");
                  } catch {
                    /* remembering the choice is a convenience */
                  }
                }}
                className="min-w-0 flex-1 sm:w-60 sm:flex-none"
              />
            </div>
          </div>
          </StickyBar>

          {mtx.unavailable.length > 0 && mtx.unavailable.length < PROTOCOLS.length ? (
            <p className="text-xs text-[var(--muted)]">{fmt(t.connections.unavailable, { list: mtx.unavailable.map((p: Proto) => t.connections.protocols[p]).join(", ") })}</p>
          ) : null}

          {kind === "loading" ? (
            <div className="grid place-items-center py-16" role="status" aria-label={t.connections.connecting}>
              <Spinner />
            </div>
          ) : kind ? (
            <EmptyState className="flex flex-col items-center gap-2 py-14 text-center" data-testid={`empty-${kind}`}>
              <Link2 size={32} aria-hidden className="text-[var(--muted)]" />
              <p className="font-semibold">
                {kind === "none" ? t.connections.emptyTitle : filters.view === "issues" && summary.issues === 0 ? t.connections.view.noIssues : t.connections.noMatch}
              </p>
              {kind === "none" ? <p className="max-w-sm text-sm text-[var(--muted)]">{t.connections.emptyBody}</p> : null}
            </EmptyState>
          ) : (
            <>
              {shown.length !== all.length ? <p className="-mb-2 text-xs text-[var(--muted)]">{fmt(t.connections.view.filtered, { shown: shown.length, total: all.length })}</p> : null}
              {/* A framed table on wide screens, like Rutas; plain cards on narrow ones. */}
              <div className="xl:rounded-2xl xl:border xl:border-[var(--border)] xl:bg-[var(--surface)] xl:px-3 xl:pt-3 xl:pb-2">
                <ConnectionsTable groups={groups} rows={shown} now={now} sort={sort} onSort={setSort} collapsed={collapsed} onToggle={toggleGroup} onKick={askKick} />
              </div>
            </>
          )}
        </>
      )}

      <AlertDialog isOpen={confirm.isOpen} onOpenChange={confirm.setOpen}>
        <AlertDialog.Backdrop>
          <AlertDialog.Container>
            <AlertDialog.Dialog>
              <AlertDialog.Header>
                <AlertDialog.Heading>{kickingSub ? t.connections.iptv.kickTitle : t.connections.kickTitle}</AlertDialog.Heading>
              </AlertDialog.Header>
              <AlertDialog.Body className="flex flex-col gap-2">
                {kickingSub ? <p>{fmt(t.connections.iptv.kickBody, { name: kickingSub.name })}</p> : (
                  <p>{fmt(t.connections.kickBody, { proto: kicking ? t.connections.protocols[kicking.proto] : "", addr: kicking?.remoteAddr ?? "" })}</p>
                )}
                {kicking?.role === "publisher" ? <p className="text-[var(--warning)]">{fmt(t.connections.kickPublisher, { path: kicking.path })}</p> : null}
              </AlertDialog.Body>
              <AlertDialog.Footer>
                <Button variant="tertiary" onPress={confirm.close}>
                  {t.connections.cancel}
                </Button>
                <Button
                  variant="danger"
                  onPress={() => {
                    const target = kicking;
                    const sub = kickingSub;
                    confirm.close();
                    if (sub) void doKickSub(sub);
                    else if (target) void doKick(target);
                  }}
                >
                  {t.connections.kickConfirm}
                </Button>
              </AlertDialog.Footer>
            </AlertDialog.Dialog>
          </AlertDialog.Container>
        </AlertDialog.Backdrop>
      </AlertDialog>
    </>,
  );
}

/** One protocol of the filter: the name and how many connections use it; pressed when it is the one shown. */
function ProtoButton({ label, n, active, onPress }: { label: string; n: number; active: boolean; onPress: () => void }) {
  return (
    <Button size="sm" variant={active ? "primary" : "secondary"} aria-pressed={active} onPress={onPress} className="gap-1.5">
      {label}
      <span className={`tabular-nums ${active ? "" : "text-[var(--muted)]"}`}>{n}</span>
    </Button>
  );
}

function FilterSelect({ label, value, onChange, options, className }: { label: string; value: string; onChange: (v: string) => void; options: [string, string][]; className: string }) {
  return (
    <Select selectedKey={value} onSelectionChange={(key) => onChange(String(key))} aria-label={label} className={className}>
      <Select.Trigger>
        <Select.Value />
        <Select.Indicator />
      </Select.Trigger>
      <Select.Popover>
        <ListBox>
          {options.map(([id, text]) => (
            <ListBox.Item key={id} id={id} textValue={text}>
              {text}
            </ListBox.Item>
          ))}
        </ListBox>
      </Select.Popover>
    </Select>
  );
}
