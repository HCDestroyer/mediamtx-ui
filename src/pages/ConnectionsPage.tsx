import { useCallback, useEffect, useMemo, useState } from "react";
import { AlertDialog, Alert, Button, Chip, EmptyState, ListBox, SearchField, Select, Spinner, Switch, Tabs, toast, useOverlayState } from "@heroui/react";
import { Link2 } from "lucide-react";
import { ConnectionsTable, protoLabel } from "../components/ConnectionsTable";
import RejectedAttempts from "../components/RejectedAttempts";
import {
  emptyKind, filterRows, groupRows, mediaRows, nodoRows, NO_FILTERS, protosPresent, sortRows,
  type ConnFilters, type ConnOrigin, type ConnRow, type ProtoKey, type Sort,
} from "../core/connectionsView";
import { kickConnection, PROTOCOLS, type Connection, type Proto, type Role } from "../core/mediamtx/connections";
import { useActiveAgent } from "../hooks/useAgentClient";
import { useMediaMtxConnections, useNodoConnections } from "../hooks/useConnectionsData";
import { apiErrorMessage, usePathApi } from "../hooks/usePathApi";
import { fmt, t } from "../i18n/es";
import { usePrefs } from "../store/prefs";
import { useServers, selectActiveServer } from "../store/servers";

const PROTO_ORDER: readonly ProtoKey[] = [...PROTOCOLS.map((p) => p.proto), "srt-in", "srt-out", "play"];
const PROTO_COLOR: Partial<Record<ProtoKey, "accent" | "success" | "warning" | "default">> = {
  rtsp: "accent", rtsps: "accent", rtmp: "warning", rtmps: "warning", srt: "success", "srt-in": "success", "srt-out": "success",
};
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
  const [filters, setFilters] = useState<ConnFilters>(NO_FILTERS);
  const [sort, setSort] = useState<Sort | null>(null);
  const [groupPref, setGroupPref] = useState<boolean | null>(readGroupPref);
  const [collapsed, setCollapsed] = useState<ReadonlySet<string>>(new Set());
  const [tab, setTab] = useState<"all" | "rejected">("all");
  const [kicking, setKicking] = useState<Connection | null>(null);
  const confirm = useOverlayState();
  const client = api.client;

  const all = useMemo(() => [...mediaRows(mtx.list ?? [], mtx.rates), ...nodoRows(nodo.list ?? [])], [mtx.list, mtx.rates, nodo.list]);
  const shown = useMemo(() => sortRows(filterRows(all, filters), sort), [all, filters, sort]);
  // The automatic choice is made once, from the first list that has rows, so rows coming and going never flip the layout.
  const [autoGroup, setAutoGroup] = useState<boolean | null>(null);
  useEffect(() => {
    if (autoGroup === null && all.length > 0) setAutoGroup(all.length > GROUP_AUTO_ABOVE);
  }, [all.length, autoGroup]);
  const grouped = groupPref ?? autoGroup ?? false;
  const groups = useMemo(() => (grouped ? groupRows(shown, sort) : null), [grouped, shown, sort]);
  const present = useMemo(() => protosPresent(all, PROTO_ORDER), [all]);
  const counts = useMemo(() => {
    const m = new Map<ProtoKey, number>();
    for (const r of all) m.set(r.proto, (m.get(r.proto) ?? 0) + 1);
    return m;
  }, [all]);

  const setFilter = useCallback(<K extends keyof ConnFilters>(key: K, value: ConnFilters[K]) => setFilters((f) => ({ ...f, [key]: value })), []);
  const toggleGroup = useCallback((id: string) => setCollapsed((cur) => {
    const next = new Set(cur);
    if (!next.delete(id)) next.add(id);
    return next;
  }), []);
  const askKick = useCallback((row: ConnRow) => {
    if (!row.kick) return;
    setKicking(row.kick);
    confirm.open();
  }, [confirm]);

  const frame = (children: React.ReactNode) => (
    <div className="flex flex-col gap-5">
      <div>
        <h1 className="text-2xl font-bold tracking-tight">{t.connections.title}</h1>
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
  if (!client && !agent) {
    return frame(
      <div className="grid place-items-center py-16" role="status" aria-label={t.connections.connecting}>
        <Spinner />
      </div>,
    );
  }
  const kind = emptyKind({ settled: mtxSettled && nodoSettled, total: all.length, shown: shown.length });
  const publishers = all.filter((r) => r.role === "publisher").length;
  const originCount = (o: ConnOrigin) => all.filter((r) => r.origin === o).length;
  const now = Math.max(mtx.now, nodo.now);
  const showTabs = nodo.rejected.length > 0;
  const activeTab = showTabs ? tab : "all";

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
      {!client ? <p className="text-xs text-[var(--muted)]" data-testid="no-mediamtx">{t.connections.view.noMediamtx}</p> : null}

      <div className="flex flex-wrap items-center gap-3">
        <p className="text-sm text-[var(--muted)]" data-testid="summary">
          {fmt(t.connections.summary, { n: all.length, pub: publishers, read: all.length - publishers })}
        </p>
        <div className="flex flex-wrap gap-1.5">
          {[...counts].map(([p, n]) => (
            <Chip key={p} size="sm" variant="soft" color={PROTO_COLOR[p] ?? "default"}>
              {protoLabel(p)} {n}
            </Chip>
          ))}
        </div>
        {originCount("mediamtx") > 0 && originCount("nodo") > 0 ? (
          <p className="text-xs text-[var(--muted)]">
            {fmt(t.connections.view.mtxOnly, { n: originCount("mediamtx") })} · {fmt(t.connections.view.nodoOnly, { n: originCount("nodo") })}
          </p>
        ) : null}
      </div>

      {showTabs ? (
        <Tabs selectedKey={activeTab} onSelectionChange={(k) => setTab(String(k) === "rejected" ? "rejected" : "all")}>
          <Tabs.ListContainer>
            <Tabs.List aria-label={t.connections.title}>
              <Tabs.Tab id="all">
                {t.connections.view.tabAll}
                <Tabs.Indicator />
              </Tabs.Tab>
              <Tabs.Tab id="rejected">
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
          <div className="flex flex-wrap items-end gap-3">
            <SearchField value={filters.query} onChange={(v) => setFilter("query", v)} aria-label={t.connections.search} className="min-w-56 flex-1">
              <SearchField.Group>
                <SearchField.SearchIcon />
                <SearchField.Input placeholder={t.connections.search} />
                <SearchField.ClearButton />
              </SearchField.Group>
            </SearchField>
            <FilterSelect label={t.connections.colProtocol} value={filters.proto} onChange={(v) => setFilter("proto", v as ConnFilters["proto"])} className="w-52"
              options={[["all", t.connections.view.allProtocols], ...present.map((p) => [p, protoLabel(p)] as [string, string])]} />
            <FilterSelect label={t.connections.view.colRole} value={filters.role} onChange={(v) => setFilter("role", v as "all" | Role)} className="w-36"
              options={[["all", t.connections.view.allRoles], ["publisher", t.connections.publisher], ["reader", t.connections.reader]]} />
            <FilterSelect label={t.connections.view.colOrigin} value={filters.origin} onChange={(v) => setFilter("origin", v as "all" | ConnOrigin)} className="w-44"
              options={[["all", t.connections.view.allOrigins], ["mediamtx", t.connections.view.originMediamtx], ["nodo", t.connections.view.originNodo]]} />
            <Switch
              isSelected={grouped}
              onChange={(v) => {
                setGroupPref(v);
                try {
                  localStorage.setItem(GROUP_KEY, v ? "1" : "0");
                } catch {
                  /* remembering the choice is a convenience */
                }
              }}
              aria-label={t.connections.view.group}
              className="h-10 flex-row items-center gap-2"
            >
              <Switch.Control>
                <Switch.Thumb />
              </Switch.Control>
              <Switch.Content>
                <span className="text-sm">{t.connections.view.group}</span>
              </Switch.Content>
            </Switch>
          </div>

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
              <p className="font-semibold">{kind === "none" ? t.connections.emptyTitle : t.connections.noMatch}</p>
              {kind === "none" ? <p className="max-w-sm text-sm text-[var(--muted)]">{t.connections.emptyBody}</p> : null}
            </EmptyState>
          ) : (
            <>
              {shown.length !== all.length ? <p className="text-xs text-[var(--muted)]">{fmt(t.connections.view.filtered, { shown: shown.length, total: all.length })}</p> : null}
              <ConnectionsTable groups={groups} rows={shown} now={now} sort={sort} onSort={setSort} collapsed={collapsed} onToggle={toggleGroup} onKick={askKick} />
            </>
          )}
        </>
      )}

      <AlertDialog isOpen={confirm.isOpen} onOpenChange={confirm.setOpen}>
        <AlertDialog.Backdrop>
          <AlertDialog.Container>
            <AlertDialog.Dialog>
              <AlertDialog.Header>
                <AlertDialog.Heading>{t.connections.kickTitle}</AlertDialog.Heading>
              </AlertDialog.Header>
              <AlertDialog.Body className="flex flex-col gap-2">
                <p>{fmt(t.connections.kickBody, { proto: kicking ? t.connections.protocols[kicking.proto] : "", addr: kicking?.remoteAddr ?? "" })}</p>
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
                    confirm.close();
                    if (target) void doKick(target);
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
