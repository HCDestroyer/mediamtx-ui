import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { SubscriberLists } from "../../components/SubscriberLists";
import { RowMenu } from "../../components/RowMenu";
import { StickyBar } from "../../components/StickyBar";
import { Button, Chip, SearchField, toast, useOverlayState } from "@heroui/react";
import { ArrowRightLeft, ArrowDown, Users, ArrowUp, Download, KeyRound, Link2, Pencil, Plus, Trash2, Wallet } from "lucide-react";
import { playerUrls, statusOf, type IptvApi, type IptvConfig, type IptvSubscriber } from "../../core/agent/iptv";
import { EmptyView, ErrorView, LoadingView, problemOf } from "../../components/StateViews";
import { fmt } from "../../i18n/es";
import { useAccount } from "../../store/account";
import { Confirm, Danger, PAGE_SIZES, Pager, Pick, STATUS_COLOR, T, copy, day, type Catalog, when } from "./shared";
import { AccessCard, HandOverForm, LinkForm, PasswordForm, SubscriberForm } from "./subscriberForms";
import { SubscriberSheet } from "./subscriberSheet";
import { BillingDialog } from "./subscriberBilling";

/** The most subscribers the list asks the server for (its own ceiling); search narrows the rest. */
export const SUB_FETCH = 5000;

export type SubColumn = "username" | "state" | "plan" | "expires" | "zone" | "seen";

export const SUB_COLUMNS: Array<{ id: SubColumn; className: string }> = [
  { id: "username", className: "" },
  { id: "state", className: "w-32" },
  { id: "plan", className: "" },
  { id: "expires", className: "w-28" },
  { id: "zone", className: "hidden w-32 xl:table-cell" },
  { id: "seen", className: "hidden w-40 xl:table-cell" },
];

export const STATUS_ORDER = Object.keys(STATUS_COLOR) as Array<keyof typeof STATUS_COLOR>;

export function SubscribersSection({ api, catalog, config, host, onChange }: { api: IptvApi; catalog: Catalog; config: IptvConfig | null; host: string; onChange: () => void }) {
  const [list, setList] = useState<IptvSubscriber[] | null>(null);
  const [query, setQuery] = useState("");
  const [stateFilter, setStateFilter] = useState("all");
  // #/iptv/subscribers?owner=<reseller> opens the list already filtered (from Revendedores → «Ver sus líneas»).
  const [ownerFilter, setOwnerFilter] = useState(() => new URLSearchParams(window.location.hash.split("?")[1] ?? "").get("owner") ?? "");
  // The resellers, for the owner filter; support and tech cannot list them, and then the filter stays hidden.
  const [resellers, setResellers] = useState<Array<{ username: string; name?: string }>>([]);
  useEffect(() => {
    api.resellerChoices().then(setResellers, () => setResellers([]));
  }, [api]);
  const [failed, setFailed] = useState<ReturnType<typeof problemOf> | null>(null);
  const [editing, setEditing] = useState<IptvSubscriber | null>(null);
  const [target, setTarget] = useState<IptvSubscriber | null>(null);
  const [access, setAccess] = useState("");
  const formState = useOverlayState();
  const passState = useOverlayState();
  const askState = useOverlayState();
  const linkState = useOverlayState();
  const removeState = useOverlayState();
  const accessState = useOverlayState();
  const billState = useOverlayState();
  const sheetState = useOverlayState();
  const listsState = useOverlayState();
  const ownerState = useOverlayState();
  // Handing lines to resellers is the operator's (the agent refuses the others anyway).
  const subAccount = useAccount();
  const canHandOver = subAccount.status !== "ready" || subAccount.user?.role === "admin" || subAccount.user?.role === "operator";

  const load = useCallback(async () => {
    try {
      setList(await api.subscribers(query.trim(), stateFilter === "all" ? "" : stateFilter, SUB_FETCH, ownerFilter));
      setFailed(null);
    } catch (e) {
      setFailed(problemOf(e));
    }
  }, [api, query, stateFilter, ownerFilter]);

  useEffect(() => {
    const timer = window.setTimeout(() => void load(), 250);
    return () => window.clearTimeout(timer);
  }, [load]);

  const pkgName = (id?: number) => catalog.packages.find((p) => p.id === id)?.name;
  const accessText = (username: string, password: string) => {
    const u = playerUrls(config?.listen ?? "", host, username, password);
    return fmt(T.sub.accessText, { server: u.server, user: username, pass: password, m3u: u.m3u, epg: u.epg });
  };
  const names = useMemo(() => new Set((list ?? []).map((s) => s.username)), [list]);
  const [sort, setSort] = useState<{ by: SubColumn; desc: boolean }>({ by: "username", desc: false });
  const [page, setPage] = useState(0);
  const [size, setSize] = useState<number>(PAGE_SIZES[0]);
  const listTop = useRef<HTMLDivElement>(null);
  const goPage = (p: number) => {
    setPage(p);
    // A new page starts at its first row, under the sticky search bar.
    requestAnimationFrame(() => listTop.current?.scrollIntoView({ block: "start", behavior: "smooth" }));
  };
  useEffect(() => setPage(0), [query, stateFilter, size, sort]);
  const sorted = useMemo(() => {
    const key = (s: IptvSubscriber): string | number => {
      switch (sort.by) {
        case "state": return STATUS_ORDER.indexOf(statusOf(s));
        case "plan": return (pkgName(s.packageId) ?? "").toLowerCase();
        case "expires": return s.expiresAt || Number.MAX_SAFE_INTEGER;
        case "zone": return (s.zone ?? "").toLowerCase();
        case "seen": return s.lastSeen || 0;
        default: return s.username.toLowerCase();
      }
    };
    const out = [...(list ?? [])].sort((a, b) => {
      const x = key(a), y = key(b);
      const c = typeof x === "number" && typeof y === "number" ? x - y : String(x).localeCompare(String(y), "es", { numeric: true });
      return c || a.username.localeCompare(b.username, "es", { numeric: true });
    });
    return sort.desc ? out.reverse() : out;
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [list, sort, catalog.packages]);
  const pages = Math.max(1, Math.ceil(sorted.length / size));
  const at = Math.min(page, pages - 1);
  const rows = sorted.slice(at * size, at * size + size);
  const rowActions = (s: IptvSubscriber) => (
    <div className="flex shrink-0 items-center gap-1">
      {!s.argosServiceId ? (
        <Button size="sm" variant="secondary" aria-label={`${T.bill.open}: ${s.username}`} onPress={() => { setTarget(s); billState.open(); }}><Wallet size={14} aria-hidden /><span className="max-2xl:sr-only">{T.bill.open}</span></Button>
      ) : null}
      <Button isIconOnly size="sm" variant="ghost" aria-label={`${T.edit}: ${s.username}`} onPress={() => { setEditing(s); formState.open(); }}><Pencil size={14} /></Button>
      <RowMenu label={fmt(T.moreFor, { name: s.username })} actions={[
        { id: "sheet", label: T.sheet.title, icon: Users, onAction: () => { setTarget(s); sheetState.open(); } },
        { id: "lists", label: T.lists.open, icon: Download, onAction: () => { setTarget(s); listsState.open(); } },
        !s.argosServiceId
          ? { id: "pass", label: T.sub.changePassword, icon: KeyRound, onAction: () => { setTarget(s); passState.open(); } }
          : { id: "ask", label: T.sub.askArgos, icon: KeyRound, onAction: () => { setTarget(s); askState.open(); } },
        !s.argosServiceId && s.kind !== "sitio" && { id: "link", label: T.sub.link, icon: Link2, onAction: () => { setTarget(s); linkState.open(); } },
        canHandOver && !s.argosServiceId && { id: "owner", label: T.sub.handOver, icon: ArrowRightLeft, onAction: () => { setTarget(s); ownerState.open(); } },
        !s.argosServiceId && { id: "remove", label: T.remove, icon: Trash2, danger: true, onAction: () => { setTarget(s); removeState.open(); } },
      ]} />
    </div>
  );

  return (
    <div className="flex flex-col gap-3">
      <StickyBar label={T.sub.search}>
      <div className="flex flex-wrap items-end gap-2">
        <SearchField value={query} onChange={setQuery} aria-label={T.sub.search} className="min-w-0 flex-1 basis-56">
          <SearchField.Group>
            <SearchField.SearchIcon />
            <SearchField.Input placeholder={T.sub.search} />
            <SearchField.ClearButton />
          </SearchField.Group>
        </SearchField>
        <div className="w-44">
          <Pick label={T.sub.state} value={stateFilter} onChange={setStateFilter}
            options={[["all", T.sub.allStates], ...(["activo", "pendiente", "corte", "baja"] as const).map((s): [string, string] => [s, T.state[s]])]} />
        </div>
        {resellers.length > 0 ? (
          <div className="w-52">
            <Pick label={T.sub.holder} value={ownerFilter} onChange={setOwnerFilter}
              options={[["", T.sub.holderAll], ["@operador", T.sub.holderOwn], ["@revendedores", T.sub.holderResellers],
                ...resellers.map((r): [string, string] => [r.username, r.name ? `${r.name} (${r.username})` : r.username])]} />
          </div>
        ) : null}
        <Button variant="primary" onPress={() => { setEditing(null); formState.open(); }}><Plus size={16} aria-hidden /> {T.sub.add}</Button>
      </div>
      </StickyBar>

      {failed && list === null ? <ErrorView title={T.sub.loadFailed} problem={failed} onRetry={load} autoRetry={15} /> : null}
      {failed && list !== null ? <Danger>{T.sub.stale}</Danger> : null}
      {list === null && !failed ? <LoadingView label={T.sub.loading} rows={4} /> : null}
      {list && list.length === 0 ? (
        query || stateFilter !== "all"
          ? <EmptyView title={T.sub.emptySearch} text={T.sub.emptySearchHint} />
          : <EmptyView title={T.sub.empty} text={T.sub.emptyHint} action={<Button variant="primary" onPress={() => { setEditing(null); formState.open(); }}><Plus size={16} aria-hidden /> {T.sub.add}</Button>} />
      ) : null}

      {list && list.length > 0 ? (
        <>
          <div ref={listTop} className="scroll-mt-40" aria-hidden />
          {/* Wide screens: a table with sortable columns. */}
          <div className="hidden overflow-hidden rounded-2xl border border-[var(--border)] md:block">
            <table className="w-full table-fixed text-sm" data-testid="iptv-subscribers">
              <thead className="bg-[var(--surface-secondary)] text-left text-xs text-[var(--muted)]">
                <tr>
                  {SUB_COLUMNS.map((c) => (
                    <th key={c.id} scope="col" className={`px-3 py-2 font-semibold ${c.className}`}
                      aria-sort={sort.by === c.id ? (sort.desc ? "descending" : "ascending") : undefined}>
                      <Button size="sm" variant="ghost" className="h-auto min-w-0 max-w-full justify-start gap-1 px-0 py-0 text-xs font-semibold text-[var(--muted)] hover:bg-transparent hover:text-[var(--foreground)]"
                        onPress={() => setSort((v) => ({ by: c.id, desc: v.by === c.id ? !v.desc : false }))}>
                        <span className="truncate">{T.sub.cols[c.id]}</span>
                        {sort.by === c.id ? (sort.desc ? <ArrowDown size={12} aria-hidden /> : <ArrowUp size={12} aria-hidden />) : null}
                      </Button>
                    </th>
                  ))}
                  <th scope="col" className="w-32 px-3 py-2 2xl:w-40"><span className="sr-only">{T.sub.cols.actions}</span></th>
                </tr>
              </thead>
              <tbody>
                {rows.map((s) => {
                  const status = statusOf(s);
                  return (
                    <tr key={s.id} className="border-t border-[var(--border)] align-middle hover:bg-[var(--surface-secondary)]/50" data-testid={`iptv-sub-${s.username}`}>
                      <td className="px-3 py-2">
                        <Button size="sm" variant="ghost" className="block h-auto min-w-0 max-w-full truncate p-0 text-left font-semibold hover:bg-transparent hover:underline" data-testid={`iptv-sub-open-${s.username}`}
                          aria-label={fmt(T.sheet.open, { name: s.name || s.username })} onPress={() => { setTarget(s); sheetState.open(); }}>{s.username}</Button>
                        {s.name ? <span className="block truncate text-xs text-[var(--muted)]" title={s.name}>{s.name}</span> : null}
                      </td>
                      <td className="px-3 py-2">
                        <div className="flex flex-wrap gap-1">
                          <Chip size="sm" variant="soft" color={STATUS_COLOR[status]}>{T.status[status]}</Chip>
                          {s.argosServiceId ? <Chip size="sm" variant="soft">{T.argos}</Chip> : null}
                          {s.owner ? <Chip size="sm" variant="soft" color="accent">{fmt(T.sub.ownerChip, { name: s.owner })}</Chip> : null}
                          {s.trial ? <Chip size="sm" variant="soft">{T.sub.trialChip}</Chip> : null}
                          {s.access === "inalambrico" ? <Chip size="sm" variant="soft" color="warning">{T.sub.accessWireless}</Chip> : null}
                        </div>
                      </td>
                      <td className="truncate px-3 py-2" title={pkgName(s.packageId)}>{pkgName(s.packageId) ?? <span className="text-[var(--muted)]">—</span>}</td>
                      <td className="whitespace-nowrap px-3 py-2">{s.expiresAt ? day(s.expiresAt) : <span className="text-[var(--muted)]">{T.sheet.never}</span>}</td>
                      <td className="hidden truncate px-3 py-2 xl:table-cell" title={s.zone}>{s.zone || <span className="text-[var(--muted)]">—</span>}</td>
                      <td className="hidden px-3 py-2 text-xs text-[var(--muted)] xl:table-cell">
                        <span className="block truncate">{s.lastSeen ? when(s.lastSeen) : T.sub.firstLogin}</span>
                        {s.lastIp ? <span className="block truncate">{s.lastIp}</span> : null}
                      </td>
                      <td className="px-3 py-2"><div className="flex justify-end">{rowActions(s)}</div></td>
                    </tr>
                  );
                })}
              </tbody>
            </table>
          </div>

          {/* Phones: the same rows, stacked, so nothing scrolls sideways. */}
          <ul className="flex flex-col divide-y divide-[var(--border)] rounded-2xl border border-[var(--border)] md:hidden" data-testid="iptv-subscribers-compact">
            {rows.map((s) => {
              const status = statusOf(s);
              return (
                <li key={s.id} className="flex items-start gap-2 px-3 py-2.5">
                  <div className="min-w-0 flex-1">
                    <div className="flex flex-wrap items-center gap-x-2 gap-y-1">
                      <Button size="sm" variant="ghost" className="block h-auto min-w-0 truncate p-0 text-left font-semibold hover:bg-transparent hover:underline"
                        aria-label={fmt(T.sheet.open, { name: s.name || s.username })} onPress={() => { setTarget(s); sheetState.open(); }}>{s.username}</Button>
                      <Chip size="sm" variant="soft" color={STATUS_COLOR[status]}>{T.status[status]}</Chip>
                      {s.owner ? <Chip size="sm" variant="soft" color="accent">{fmt(T.sub.ownerChip, { name: s.owner })}</Chip> : null}
                    </div>
                    <p className="break-words text-xs text-[var(--muted)]">
                      {[s.name, pkgName(s.packageId), s.expiresAt ? `${T.sub.expires} ${day(s.expiresAt)}` : "", s.zone].filter(Boolean).join(" · ")}
                    </p>
                    <p className="text-xs text-[var(--muted)]">{s.lastSeen ? fmt(T.sub.lastSeen, { when: when(s.lastSeen) }) : T.sub.firstLogin}</p>
                  </div>
                  {rowActions(s)}
                </li>
              );
            })}
          </ul>

          <Pager page={at} pages={pages} total={sorted.length} size={size} onPage={goPage} onSize={setSize} />
          {list.length >= SUB_FETCH ? <p className="text-xs text-[var(--muted)]">{fmt(T.sub.truncated, { n: SUB_FETCH })}</p> : null}
        </>
      ) : null}

      {listsState.isOpen && target ? <SubscriberLists state={listsState} api={api} id={target.id} name={target.username} /> : null}
      {formState.isOpen ? (
        <SubscriberForm key={editing?.id ?? "new"} state={formState} api={api} catalog={catalog} editing={editing} taken={(u) => names.has(u)}
          onDone={(created) => {
            void load();
            onChange();
            if (created) {
              setAccess(accessText(created.username, created.password));
              accessState.open();
            }
          }} />
      ) : null}
      {ownerState.isOpen && target ? <HandOverForm key={target.id} state={ownerState} api={api} sub={target} onDone={() => void load()} /> : null}
      {passState.isOpen && target ? (
        <PasswordForm key={target.id} state={passState} api={api} sub={target} onDone={(password) => {
          setAccess(accessText(target.username, password));
          accessState.open();
        }} />
      ) : null}
      {accessState.isOpen ? <AccessCard state={accessState} text={access} /> : null}
      {billState.isOpen && target ? (
        <BillingDialog key={`bill-${target.id}`} state={billState} api={api} sub={target} pkg={catalog.packages.find((p) => p.id === target.packageId)}
          currency={config?.payment?.currency || "GTQ"} onChange={() => { void load(); onChange(); }} />
      ) : null}
      {sheetState.isOpen && target ? (
        <SubscriberSheet key={`sheet-${target.id}`} state={sheetState} api={api} sub={target} pkg={catalog.packages.find((p) => p.id === target.packageId)}
          currency={config?.payment?.currency || "GTQ"}
          channelName={(id) => catalog.channels.find((c) => c.serviceId === id)?.name ?? id}
          onAction={(a) => {
            if (a === "bill") billState.open();
            else if (a === "edit") { setEditing(target); formState.open(); }
            else if (a === "password") passState.open();
            else if (a === "askArgos") askState.open();
            else if (a === "link") linkState.open();
            else if (a === "remove") removeState.open();
            else void copy(playerUrls(config?.listen ?? "", host, target.username, "CONTRASEÑA").m3u);
          }} />
      ) : null}
      {target && linkState.isOpen ? <LinkForm key={`link-${target.id}`} state={linkState} api={api} sub={target} onDone={() => { void load(); onChange(); }} /> : null}
      <Confirm state={askState} title={T.sub.askArgosTitle} body={fmt(T.sub.askArgosBody, { name: target?.name || target?.username || "" })} action={T.sub.askArgosAction} danger={false}
        onConfirm={async () => {
          if (!target) return;
          await api.askArgosPassword(target.id);
          toast.success(T.sub.askArgosSent);
        }} />
      <Confirm state={removeState} title={T.sub.removeTitle} body={fmt(T.sub.removeBody, { name: target?.name || target?.username || "" })} action={T.remove}
        onConfirm={async () => {
          if (!target) return;
          await api.deleteSubscriber(target.id);
          toast.success(T.removed);
          void load();
          onChange();
        }} />
    </div>
  );
}
