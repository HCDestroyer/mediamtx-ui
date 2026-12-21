import { useCallback, useEffect, useMemo, useRef, useState, type FormEvent, type ReactNode } from "react";
import { SubscriberLists } from "../../components/SubscriberLists";
import { RowMenu } from "../../components/RowMenu";
import { StickyBar } from "../../components/StickyBar";
import { Alert, Button, Chip, Form, Input, Label, SearchField, Spinner, TextArea, TextField, toast, useOverlayState } from "@heroui/react";
import { ArrowRightLeft, ArrowDown, Info, Tv, Users, Radio, ArrowUp, Copy, Download, FileSpreadsheet, KeyRound, Link2, Network, Pencil, Plus, Power, Trash2, Wallet } from "lucide-react";
import { USERNAME_RE, fromDateInput, generatePassword, playerUrls, statusOf, suggestUsername, validPassword, type IptvMovement, type IptvApi, type IptvDevice, type IptvConfig, type IptvPackage, type IptvAccess, type IptvSession, type IptvState, type IptvSubscriber, formatMoney, parseMoney, effectOf, type IptvBilling, type PayMethod, type BillingStatus, messageFor, messageLive, type IptvMessage } from "../../core/agent/iptv";
import { EmptyView, ErrorView, LoadingView, problemOf } from "../../components/StateViews";
import { ResponsiveOverlay } from "../../components/ResponsiveOverlay";
import { SwitchField } from "../../components/SwitchField";
import { fmt } from "../../i18n/es";
import { hrefFor } from "../../router";
import { useAccount } from "../../store/account";
import { deviceAlert } from "./devices";
import { parseSigned } from "./packages";
import { Checks, Confirm, Danger, Field, FormGroup, FormSteps, NetLine, PAGE_SIZES, Pager, Pick, STATUS_COLOR, T, blankSub, copy, day, errorText, subForm, type Catalog, type SubForm, when } from "./shared";

export function SubscriberForm({ state, api, catalog, editing, taken, onDone }: {
  state: ReturnType<typeof useOverlayState>; api: IptvApi; catalog: Catalog; editing: IptvSubscriber | null; taken: (u: string) => boolean;
  onDone: (created?: { username: string; password: string }) => void;
}) {
  const isNew = !editing;
  const linked = Boolean(editing?.argosServiceId);
  const [f, setF] = useState<SubForm>(() => (editing ? subForm(editing) : blankSub(catalog.packages)));
  const [touchedUser, setTouchedUser] = useState(false);
  const [error, setError] = useState("");
  const [pending, setPending] = useState(false);
  const set = <K extends keyof SubForm>(k: K) => (v: SubForm[K]) => setF((p) => ({ ...p, [k]: v }));

  const userOk = !isNew || USERNAME_RE.test(f.username);
  const passOk = !isNew || validPassword(f.password);
  const packages: Array<[string, string]> = [["0", T.none], ...catalog.packages.filter((p) => !p.argosPlanId || String(p.id) === f.packageId).map((p): [string, string] => [String(p.id), `${p.name} · ${p.screens} ${T.sub.screens.toLowerCase()}`])];

  const submit = async (event: FormEvent) => {
    event.preventDefault();
    setPending(true);
    setError("");
    const body = {
      name: f.name.trim(), contact: f.contact.trim(), zone: f.zone.trim(), note: f.note.trim(), kind: f.kind,
      packageId: Number(f.packageId) || 0, bouquets: f.bouquets, screens: Number.parseInt(f.screens, 10) || 0,
      expiresAt: fromDateInput(f.expires), state: f.state, overdue: f.overdue, access: f.access,
      deviceDefaults: { mode: (f.devMode || undefined) as "stb" | "app" | undefined, delivery: f.devDelivery || undefined, fallback: (f.devDelivery && f.devFallback) || undefined },
    };
    try {
      if (editing) {
        await api.updateSubscriber({ ...editing, ...body });
        toast.success(T.saved);
        onDone();
      } else {
        await api.createSubscriber({ ...body, username: f.username.trim().toLowerCase(), password: f.password });
        toast.success(T.sub.created);
        onDone({ username: f.username.trim().toLowerCase(), password: f.password });
      }
      state.close();
    } catch (e) {
      setError(errorText(e));
      setPending(false);
    }
  };

  return (
    <ResponsiveOverlay
      state={state}
      title={isNew ? T.sub.add : `${T.edit}: ${editing?.username}`}
      size="xl"
      footer={<Button variant="primary" type="submit" form="iptv-sub" isPending={pending} isDisabled={!userOk || !passOk}>{T.save}</Button>}
    >
      <Form id="iptv-sub" onSubmit={submit} className="flex flex-col gap-4" validationBehavior="aria">
        {error ? <Danger>{error}</Danger> : null}
        {linked ? <Alert status="accent"><Alert.Indicator /><Alert.Content><Alert.Description>{T.argosOwned}</Alert.Description></Alert.Content></Alert> : null}
        <FormSteps label={T.form.parts} steps={[
          { id: "who", title: T.form.subWho, icon: Users, content: (<>
        <FormGroup title={T.form.subWho} help={T.form.subWhoHelp} icon={Users}>
          <Field label={T.sub.name} value={f.name} disabled={linked} testId="iptv-sub-name" onChange={(v) => {
            setF((p) => ({ ...p, name: v, ...(isNew && !touchedUser ? { username: v.trim() ? suggestUsername(v, taken) : "" } : {}) }));
          }} />
          <Field label={T.sub.contact} value={f.contact} onChange={set("contact")} disabled={linked} />
          <Field label={T.sub.zone} value={f.zone} onChange={set("zone")} disabled={linked} />
          <Pick label={T.sub.kind} value={f.kind} onChange={(v) => set("kind")(v as "hogar" | "sitio")} disabled={linked}
            options={[["hogar", T.sub.kindHome], ["sitio", T.sub.kindSite]]} />
        </FormGroup>
        <TextField value={f.note} onChange={set("note")}>
          <Label>{T.sub.note}</Label>
          <TextArea rows={2} />
        </TextField>
          </>) },
          isNew && { id: "access", title: T.form.subAccess, icon: KeyRound, invalid: (f.username !== "" && !userOk) || !passOk, content: (
          <FormGroup title={T.form.subAccess} help={T.form.subAccessHelp} icon={KeyRound}>
              <TextField value={f.username} onChange={(v) => { setTouchedUser(true); set("username")(v.toLowerCase()); }} isInvalid={f.username !== "" && !userOk}>
                <Label>{T.sub.username}</Label>
                <Input fullWidth autoCapitalize="none" autoCorrect="off" spellCheck={false} data-testid="iptv-sub-user" />
                <p className="text-xs text-[var(--muted)]">{T.sub.usernameHelp}</p>
              </TextField>
              <TextField value={f.password} onChange={set("password")} isInvalid={!passOk} className="min-w-0">
                <Label>{T.sub.password}</Label>
                <div className="flex min-w-0 gap-2">
                  <Input fullWidth autoCapitalize="none" autoCorrect="off" spellCheck={false} className="min-w-0 font-mono" data-testid="iptv-sub-pass" />
                  <Button variant="secondary" className="shrink-0" onPress={() => set("password")(generatePassword())}>{T.sub.generate}</Button>
                </div>
                <p className="text-xs text-[var(--muted)]">{T.sub.passwordHelp}</p>
              </TextField>
          </FormGroup>
          ) },
          { id: "service", title: T.form.subService, icon: Tv, content: (
        <FormGroup title={T.form.subService} help={T.form.subServiceHelp} icon={Tv}>
          <Pick label={T.sub.package} value={f.packageId} onChange={set("packageId")} options={packages} disabled={linked} />
          <Pick label={T.sub.state} value={f.state} onChange={(v) => set("state")(v as IptvState)} disabled={linked}
            options={(["activo", "pendiente", "corte", "baja"] as const).map((s): [string, string] => [s, T.state[s]])} />
          <Field label={T.sub.screens} help={T.sub.screensHelp} value={f.screens} onChange={set("screens")} mode="numeric" disabled={linked} />
          <Field label={T.sub.expires} help={T.sub.expiresHelp} value={f.expires} onChange={set("expires")} type="date" disabled={linked} />
          {!linked ? <div className="sm:col-span-2"><SwitchField label={T.sub.overdue} isSelected={f.overdue} onChange={set("overdue")} /></div> : null}
          {!linked ? (
            <div className="sm:col-span-2">
              <Checks label={T.sub.extraBouquets} items={catalog.bouquets.map((b) => ({ id: b.id, text: b.name, hint: fmt(T.pkg.channels, { n: b.channels.length }) }))}
                selected={f.bouquets} onChange={set("bouquets")} />
              <p className="mt-1 text-xs text-[var(--muted)]">{T.sub.extraHelp}</p>
            </div>
          ) : null}
        </FormGroup>
          ) },
          { id: "net", title: T.form.subNet, icon: Network, content: (
        <FormGroup title={T.form.subNet} help={T.sub.defaultsHelp} icon={Network} testId="iptv-sub-defaults">
          <div className="sm:col-span-2">
            <Pick label={T.sub.access} value={f.access} onChange={(v) => set("access")(v as IptvAccess)}
              options={[["", T.sub.accessAuto], ["fibra", T.sub.accessFiber], ["inalambrico", T.sub.accessWireless]]} />
            <p className="mt-1 text-xs text-[var(--muted)]">{T.sub.accessHelp}</p>
          </div>
            <Pick label={T.dev.mode} value={f.devMode} onChange={set("devMode")}
              options={[["", T.sub.defaultAuto], ["stb", T.dev.modes.stb], ["app", T.dev.modes.app]]} />
            <Pick label={T.dev.delivery} value={f.devDelivery} onChange={set("devDelivery")}
              options={[["", T.sub.defaultAuto], ...(["multicast", "http-ts", "hls"] as const).map((d): [string, string] => [d, T.dev.deliveries[d]])]} />
            <Pick label={T.dev.fallback} value={f.devFallback} onChange={set("devFallback")} disabled={!f.devDelivery}
              options={[["", T.sub.defaultAuto], ...(["multicast", "http-ts", "hls"] as const).filter((d) => d !== f.devDelivery).map((d): [string, string] => [d, T.dev.deliveries[d]])]} />
        </FormGroup>
          ) },
        ]} />
      </Form>
    </ResponsiveOverlay>
  );
}

// HandOverForm gives a line to a reseller or back to the operator. Full and paused resellers show but cannot be picked.
export function HandOverForm({ state, api, sub, onDone }: { state: ReturnType<typeof useOverlayState>; api: IptvApi; sub: IptvSubscriber; onDone: () => void }) {
  const [choices, setChoices] = useState<Awaited<ReturnType<IptvApi["resellerChoices"]>> | null>(null);
  const [owner, setOwner] = useState(sub.owner ?? "");
  const [error, setError] = useState("");
  const [pending, setPending] = useState(false);
  useEffect(() => {
    api.resellerChoices().then(setChoices).catch((e) => setError(errorText(e)));
  }, [api]);
  const label = (r: NonNullable<typeof choices>[number]) => {
    const name = r.name ? `${r.name} (${r.username})` : r.username;
    if (r.disabled) return fmt(T.sub.handOverOff, { name });
    if (r.maxLines > 0 && r.lines >= r.maxLines && r.username !== sub.owner) return fmt(T.sub.handOverFull, { name, n: r.lines, max: r.maxLines });
    return name;
  };
  const blocked = (r: NonNullable<typeof choices>[number]) => r.username !== sub.owner && (r.disabled || (r.maxLines > 0 && r.lines >= r.maxLines));
  const picked = choices?.find((r) => r.username === owner);
  return (
    <ResponsiveOverlay state={state} title={fmt(T.sub.handOverTitle, { name: sub.username })}
      footer={<Button variant="primary" isPending={pending} isDisabled={owner === (sub.owner ?? "") || (picked ? blocked(picked) : false)} onPress={async () => {
        setPending(true);
        try {
          await api.handOver(sub.id, owner);
          toast.success(fmt(T.sub.handOverDone, { line: sub.username, who: owner || T.sub.handOverOperator }));
          onDone();
          state.close();
        } catch (e) {
          setError(errorText(e));
          setPending(false);
        }
      }}>{T.save}</Button>}>
      <div className="flex flex-col gap-3">
        <p className="text-sm text-[var(--muted)]">{T.sub.handOverHelp}</p>
        {error ? <Danger>{error}</Danger> : null}
        {choices && choices.length === 0 ? <p className="text-sm">{T.sub.handOverNone}</p> : null}
        <Pick label={T.sub.handOverWho} value={owner} onChange={setOwner} disabled={!choices}
          options={[["", T.sub.handOverOperator], ...(choices ?? []).map((r): [string, string] => [r.username, label(r)])]} />
      </div>
    </ResponsiveOverlay>
  );
}

export function PasswordForm({ state, api, sub, onDone }: { state: ReturnType<typeof useOverlayState>; api: IptvApi; sub: IptvSubscriber; onDone: (password: string) => void }) {
  const [password, setPassword] = useState(generatePassword());
  const [error, setError] = useState("");
  const [pending, setPending] = useState(false);
  return (
    <ResponsiveOverlay state={state} title={`${T.sub.changePassword}: ${sub.username}`}
      footer={<Button variant="primary" isPending={pending} isDisabled={!validPassword(password)} onPress={async () => {
        setPending(true);
        try {
          await api.setPassword(sub.id, password);
          toast.success(T.sub.passwordChanged);
          onDone(password);
          state.close();
        } catch (e) {
          setError(errorText(e));
          setPending(false);
        }
      }}>{T.save}</Button>}>
      <div className="flex flex-col gap-3">
        {error ? <Danger>{error}</Danger> : null}
        <div className="flex items-end gap-2">
          <TextField value={password} onChange={setPassword} isInvalid={!validPassword(password)} className="flex-1">
            <Label>{T.sub.password}</Label>
            <Input autoCapitalize="none" autoCorrect="off" spellCheck={false} className="font-mono" />
            <p className="text-xs text-[var(--muted)]">{T.sub.passwordHelp}</p>
          </TextField>
          <Button variant="secondary" className="mb-5" onPress={() => setPassword(generatePassword())}>{T.sub.generate}</Button>
        </div>
      </div>
    </ResponsiveOverlay>
  );
}

/** Ties a subscriber of Nodo to an Argos service; Argos answers with its data and owns it from then on. */
export function LinkForm({ state, api, sub, onDone }: { state: ReturnType<typeof useOverlayState>; api: IptvApi; sub: IptvSubscriber; onDone: () => void }) {
  const [service, setService] = useState("");
  const [error, setError] = useState("");
  const [pending, setPending] = useState(false);
  return (
    <ResponsiveOverlay state={state} title={fmt(T.sub.linkTitle, { name: sub.name || sub.username })}
      footer={<Button variant="primary" isPending={pending} isDisabled={!service.trim()} onPress={async () => {
        setPending(true);
        try {
          const v = await api.linkSubscriber(sub.id, service.trim());
          toast.success(fmt(T.sub.linked, { service: v.argosServiceId ?? service.trim() }));
          onDone();
          state.close();
        } catch (e) {
          setError(errorText(e));
          setPending(false);
        }
      }}>{T.sub.linkAction}</Button>}>
      <div className="flex flex-col gap-3">
        <p className="text-sm text-[var(--muted)]">{T.sub.linkHelp}</p>
        {error ? <Danger>{error}</Danger> : null}
        <TextField value={service} onChange={setService} autoFocus>
          <Label>{T.sub.linkService}</Label>
          <Input autoCapitalize="none" autoCorrect="off" spellCheck={false} className="font-mono" />
          <p className="text-xs text-[var(--muted)]">{T.sub.linkServiceHelp}</p>
        </TextField>
      </div>
    </ResponsiveOverlay>
  );
}

export function AccessCard({ state, text }: { state: ReturnType<typeof useOverlayState>; text: string }) {
  return (
    <ResponsiveOverlay state={state} title={T.sub.shownOnce} footer={<Button variant="primary" onPress={() => void copy(text)}><Copy size={14} aria-hidden /> {T.sub.copyData}</Button>}>
      <div className="flex flex-col gap-2">
        <pre className="whitespace-pre-wrap break-all rounded bg-[var(--surface-secondary)] p-3 font-mono text-xs" data-testid="iptv-access">{text}</pre>
        <p className="text-xs text-[var(--muted)]">{T.sub.shownOnceHelp}</p>
      </div>
    </ResponsiveOverlay>
  );
}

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
                      <button type="button" className="inline-flex max-w-full items-center gap-1 rounded hover:text-[var(--foreground)] focus-visible:outline focus-visible:outline-2 focus-visible:outline-[var(--focus)]"
                        onClick={() => setSort((v) => ({ by: c.id, desc: v.by === c.id ? !v.desc : false }))}>
                        <span className="truncate">{T.sub.cols[c.id]}</span>
                        {sort.by === c.id ? (sort.desc ? <ArrowDown size={12} aria-hidden /> : <ArrowUp size={12} aria-hidden />) : null}
                      </button>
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
                        <button type="button" className="block max-w-full truncate font-semibold hover:underline" data-testid={`iptv-sub-open-${s.username}`}
                          aria-label={fmt(T.sheet.open, { name: s.name || s.username })} onClick={() => { setTarget(s); sheetState.open(); }}>{s.username}</button>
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
                      <button type="button" className="min-w-0 truncate font-semibold hover:underline"
                        aria-label={fmt(T.sheet.open, { name: s.name || s.username })} onClick={() => { setTarget(s); sheetState.open(); }}>{s.username}</button>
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

// ---------------------------------------------------------------------------------------------------------------
// Subscriber sheet: everything about one subscriber in one place, for the desk that answers the phone.

/** One movement of a subscriber's account, with the balance it left (positive: what the subscriber owes). */
export type StatementLine = IptvMovement & { after: number };

/** The account as a bank statement: newest first, each line with the balance it left, from the balance now backwards. */
export function statementLines(bill: IptvBilling): StatementLine[] {
  let after = bill.balance;
  return [...bill.movements].sort((a, b) => b.at - a.at || b.id - a.id).map((m) => {
    const line = { ...m, after };
    after -= effectOf(m);
    return line;
  });
}

export function MovementAmount({ m, money }: { m: IptvMovement; money: (c: number) => string }) {
  const credit = m.kind === "pago" || m.amount < 0;
  return <span className={`shrink-0 whitespace-nowrap tabular-nums ${credit ? "text-[var(--success)]" : ""}`}>{credit ? "−" : "+"}{money(Math.abs(m.amount))}</span>;
}

export function SheetFact({ label, value }: { label: string; value: string }) {
  return (
    <div className="min-w-0">
      <dt className="text-xs text-[var(--muted)]">{label}</dt>
      <dd className="truncate text-sm font-medium" title={value}>{value}</dd>
    </div>
  );
}

export function SheetEmpty({ children }: { children: ReactNode }) {
  return <p className="rounded-xl bg-[var(--surface-secondary)] px-3 py-3 text-sm text-[var(--muted)]">{children}</p>;
}

/**
 * A subscriber's file: a summary, then one view per subject (statement, payments, TV devices, activity), so a long
 * history never pushes the rest out of sight.
 */
export function SubscriberSheet({ state, api, sub, pkg, currency, channelName = (id) => id, onAction }: {
  state: ReturnType<typeof useOverlayState>; api: IptvApi; sub: IptvSubscriber; pkg?: IptvPackage; currency: string;
  channelName?: (id: string) => string;
  onAction: (a: "bill" | "edit" | "password" | "askArgos" | "link" | "copy" | "remove") => void;
}) {
  const S = T.sheet;
  const B = T.bill;
  const [devices, setDevices] = useState<IptvDevice[] | null>(null);
  const [sessions, setSessions] = useState<IptvSession[] | null>(null);
  const [bill, setBill] = useState<IptvBilling | null>(null);
  const [messages, setMessages] = useState<IptvMessage[] | null>(null);
  const [failed, setFailed] = useState(false);
  const [kicking, setKicking] = useState(false);
  const [moveKind, setMoveKind] = useState<"" | IptvMovement["kind"]>("");
  const status = statusOf(sub);
  const ownBilling = !sub.argosServiceId;
  const money = (c: number) => formatMoney(c, currency);

  useEffect(() => {
    let live = true;
    void Promise.allSettled([
      api.devices().then((all) => live && setDevices(all.filter((d) => d.subscriberId === sub.id))),
      api.sessions().then((all) => live && setSessions(all.filter((s) => s.subscriberId === sub.id))),
      ownBilling ? api.billing(sub.id).then((b) => live && setBill(b)) : Promise.resolve(),
      api.messages().then((all) => live && setMessages(all.filter((m) => messageLive(m) && messageFor(m, sub)))),
    ]).then((r) => live && setFailed(r.some((x) => x.status === "rejected")));
    return () => { live = false; };
  }, [api, sub.id, ownBilling]);

  const act = (a: Parameters<typeof onAction>[0]) => { state.close(); onAction(a); };
  const kick = async () => {
    setKicking(true);
    try {
      await api.kick(sub.id);
      setSessions([]);
      toast.success(S.kicked);
    } catch (e) {
      toast.danger(errorText(e));
    } finally {
      setKicking(false);
    }
  };

  const lines = bill ? statementLines(bill) : [];
  const payments = lines.filter((m) => m.kind === "pago");
  const year = new Date().getFullYear();
  const paidYear = payments.filter((m) => new Date(m.at * 1000).getFullYear() === year).reduce((n, m) => n + Math.abs(m.amount), 0);
  const lastPay = payments[0];
  const byMonth = new Map<string, { total: number; n: number }>();
  for (const m of payments) {
    const d = new Date(m.at * 1000);
    const key = `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, "0")}`;
    const v = byMonth.get(key) ?? { total: 0, n: 0 };
    byMonth.set(key, { total: v.total + Math.abs(m.amount), n: v.n + 1 });
  }
  const monthName = (key: string) => {
    const [y = 1970, mo = 1] = key.split("-").map(Number);
    const s = new Date(y, mo - 1, 1).toLocaleDateString("es", { month: "long", year: "numeric" });
    return s.charAt(0).toUpperCase() + s.slice(1);
  };
  const alerts = (devices ?? []).filter(deviceAlert).length;

  const loading = <div className="grid place-items-center py-6"><Spinner size="sm" /></div>;
  const argosNote = <SheetEmpty>{S.billedByArgos}</SheetEmpty>;

  const summary = (
    <div className="flex flex-col gap-5" data-testid="iptv-sheet-summary">
      <dl className="grid grid-cols-2 gap-x-6 gap-y-3 sm:grid-cols-3">
        <SheetFact label={S.user} value={sub.username} />
        <SheetFact label={S.plan} value={pkg?.name ?? S.noPlan} />
        <SheetFact label={S.screens} value={String(sub.screens || pkg?.screens || 1)} />
        <SheetFact label={S.expires} value={sub.expiresAt ? day(sub.expiresAt) : S.never} />
        <SheetFact label={S.zone} value={sub.zone || "—"} />
        <SheetFact label={S.contact} value={sub.contact || "—"} />
        <SheetFact label={S.seen} value={sub.lastSeen ? `${when(sub.lastSeen)}${sub.lastIp ? ` · ${sub.lastIp}` : ""}` : T.sub.firstLogin} />
      </dl>
      {sub.note ? <p className="rounded-xl bg-[var(--surface-secondary)] px-3 py-2 text-sm">{sub.note}</p> : null}
      <div className="grid gap-3 sm:grid-cols-3">
        <div className="rounded-2xl border border-[var(--border)] p-3">
          <p className="text-xs text-[var(--muted)]">{S.balance}</p>
          <p className="text-lg font-semibold tabular-nums">{!ownBilling ? "—" : bill ? `${money(Math.abs(bill.balance))}${bill.balance < 0 ? ` ${B.inFavor}` : ""}` : "…"}</p>
          {ownBilling && bill?.enabled ? <Chip size="sm" variant="soft" color={BILL_COLOR[bill.status]}>{B.status[bill.status]}</Chip> : <p className="text-xs text-[var(--muted)]">{ownBilling ? (bill ? S.noBilling : "") : S.byArgosShort}</p>}
        </div>
        <div className="rounded-2xl border border-[var(--border)] p-3">
          <p className="text-xs text-[var(--muted)]">{S.devices}</p>
          <p className="text-lg font-semibold tabular-nums">{devices ? devices.length : "…"}</p>
          <p className={`text-xs ${alerts ? "text-[var(--warning)]" : "text-[var(--muted)]"}`}>{alerts ? fmt(S.devicesAlert, { n: alerts }) : S.devicesOk}</p>
        </div>
        <div className="rounded-2xl border border-[var(--border)] p-3">
          <p className="text-xs text-[var(--muted)]">{S.watching}</p>
          <p className="truncate text-lg font-semibold">{sessions === null ? "…" : sessions.length ? [...new Set(sessions.map((s) => channelName(s.channel)))].join(", ") : "—"}</p>
          <p className="text-xs text-[var(--muted)]">{sessions?.length ? fmt(S.screensNow, { n: sessions.length, max: sub.screens || pkg?.screens || 1 }) : S.notWatchingShort}</p>
        </div>
      </div>
      <div className="flex flex-wrap gap-2">
        {ownBilling ? <Button size="sm" variant="primary" onPress={() => act("bill")}><Wallet size={14} aria-hidden /> {S.charge}</Button> : null}
        <Button size="sm" variant="secondary" onPress={() => act("edit")}><Pencil size={14} aria-hidden /> {T.edit}</Button>
        <Button size="sm" variant="secondary" onPress={() => act(ownBilling ? "password" : "askArgos")}><KeyRound size={14} aria-hidden /> {ownBilling ? T.sub.changePassword : T.sub.askArgos}</Button>
        <Button size="sm" variant="ghost" onPress={() => act("copy")}><Copy size={14} aria-hidden /> {T.sub.copyM3u}</Button>
        {ownBilling && sub.kind !== "sitio" ? <Button size="sm" variant="ghost" onPress={() => act("link")}><Link2 size={14} aria-hidden /> {T.sub.link}</Button> : null}
        {ownBilling ? <Button size="sm" variant="ghost" onPress={() => act("remove")}><Trash2 size={14} aria-hidden /> {T.remove}</Button> : null}
      </div>
    </div>
  );

  const shownLines = moveKind ? lines.filter((m) => m.kind === moveKind) : lines;
  const statement = !ownBilling ? argosNote : bill === null ? loading : (
    <div className="flex flex-col gap-4" data-testid="iptv-sheet-billing">
      <div className="flex flex-wrap items-center gap-x-6 gap-y-2 rounded-2xl border border-[var(--border)] p-4">
        <div className="flex flex-col">
          <span className="text-xs text-[var(--muted)]">{B.balance}</span>
          <span className="text-2xl font-semibold tabular-nums">{money(Math.abs(bill.balance))}{bill.balance < 0 ? ` ${B.inFavor}` : ""}</span>
        </div>
        {bill.enabled ? (
          <div className="flex min-w-48 flex-1 flex-col gap-1">
            <Chip size="sm" variant="soft" color={BILL_COLOR[bill.status]} className="self-start">{B.status[bill.status]}</Chip>
            <span className="text-xs text-[var(--muted)]">{fmt(B.statusHelp[bill.status], { due: day(bill.dueAt), cut: day(bill.cutAt) })}</span>
            {bill.nextChargeAt && bill.price > 0 ? <span className="text-xs text-[var(--muted)]">{fmt(B.next, { date: day(bill.nextChargeAt), amount: money(bill.price) })}</span> : null}
          </div>
        ) : <span className="text-xs text-[var(--muted)]">{S.noBilling}</span>}
        <Button size="sm" variant="primary" className="ml-auto" onPress={() => act("bill")}><Wallet size={14} aria-hidden /> {S.charge}</Button>
      </div>
      {lines.length === 0 ? <SheetEmpty>{B.noHistory}</SheetEmpty> : (
        <>
          <div className="flex flex-wrap gap-1" role="group" aria-label={S.filterMoves}>
            {(["", "cargo", "pago", "ajuste"] as const).map((k) => (
              <Button key={k || "all"} size="sm" variant={moveKind === k ? "primary" : "ghost"} onPress={() => setMoveKind(k)}>{k ? S.moveKinds[k] : S.allMoves}</Button>
            ))}
          </div>
          <ul className="rounded-2xl border border-[var(--border)] text-sm" aria-label={S.tabStatement}>
            {shownLines.map((m) => (
              <li key={m.id} className="grid grid-cols-[minmax(0,1fr)_auto] gap-x-3 gap-y-0.5 border-b border-[var(--border)] px-3 py-2 last:border-0">
                <span className="min-w-0 break-words">
                  {B.kinds[m.kind]}{m.period ? ` · ${fmt(B.cycle, { period: m.period })}` : ""}{m.method ? ` · ${B.methods[m.method]}` : ""}
                  {m.note ? <span className="text-[var(--muted)]"> · {m.note}</span> : null}
                </span>
                <span className="text-right"><MovementAmount m={m} money={money} /></span>
                <span className="text-xs text-[var(--muted)]">{day(m.at)}</span>
                <span className="whitespace-nowrap text-right text-xs tabular-nums text-[var(--muted)]">{S.colBalance} {money(Math.abs(m.after))}{m.after < 0 ? ` ${B.inFavor}` : ""}</span>
              </li>
            ))}
          </ul>
        </>
      )}
    </div>
  );

  const paymentsView = !ownBilling ? argosNote : bill === null ? loading : (
    <div className="flex flex-col gap-4" data-testid="iptv-sheet-payments">
      <dl className="grid grid-cols-2 gap-3 sm:grid-cols-3">
        <div className="rounded-2xl border border-[var(--border)] p-3"><dt className="text-xs text-[var(--muted)]">{fmt(S.paidYear, { year })}</dt><dd className="text-lg font-semibold tabular-nums">{money(paidYear)}</dd></div>
        <div className="rounded-2xl border border-[var(--border)] p-3"><dt className="text-xs text-[var(--muted)]">{S.lastPayment}</dt><dd className="text-lg font-semibold tabular-nums">{lastPay ? money(Math.abs(lastPay.amount)) : "—"}</dd><dd className="text-xs text-[var(--muted)]">{lastPay ? day(lastPay.at) : S.noPayments}</dd></div>
        <div className="rounded-2xl border border-[var(--border)] p-3"><dt className="text-xs text-[var(--muted)]">{S.paymentsCount}</dt><dd className="text-lg font-semibold tabular-nums">{payments.length}</dd></div>
      </dl>
      {payments.length === 0 ? <SheetEmpty>{S.noPayments}</SheetEmpty> : (
        <div className="flex flex-col gap-4">
          {[...byMonth.entries()].map(([key, v]) => (
            <section key={key} className="flex flex-col gap-1">
              <h4 className="flex items-baseline gap-2 text-sm font-semibold"><span>{monthName(key)}</span><span className="ml-auto text-xs font-normal text-[var(--muted)] tabular-nums">{money(v.total)}</span></h4>
              <ul className="rounded-2xl border border-[var(--border)] text-sm">
                {payments.filter((m) => { const d = new Date(m.at * 1000); return `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, "0")}` === key; }).map((m) => (
                  <li key={m.id} className="flex flex-wrap items-baseline gap-x-3 gap-y-0.5 border-b border-[var(--border)] px-3 py-2 last:border-0">
                    <span className="w-20 shrink-0 text-xs text-[var(--muted)]">{day(m.at)}</span>
                    <span className="min-w-0 flex-1">{m.method ? B.methods[m.method] : B.kinds.pago}{m.note ? <span className="text-[var(--muted)]"> · {m.note}</span> : null}{m.actor ? <span className="text-xs text-[var(--muted)]"> · {fmt(B.by, { who: m.actor })}</span> : null}</span>
                    <MovementAmount m={m} money={money} />
                  </li>
                ))}
              </ul>
            </section>
          ))}
        </div>
      )}
    </div>
  );

  const devicesView = devices === null ? loading : (
    <div className="flex flex-col gap-3" data-testid="iptv-sheet-devices">
      {devices.length === 0 ? <SheetEmpty>{S.noDevices}</SheetEmpty> : (
        <ul className="flex flex-col gap-2">
          {devices.map((d) => (
            <li key={d.id} className={`rounded-2xl border px-3 py-2.5 ${deviceAlert(d) ? "border-[var(--warning)]" : "border-[var(--border)]"}`}>
              <div className="flex flex-wrap items-center gap-2 text-sm">
                <Tv size={15} aria-hidden className="text-[var(--muted)]" />
                <span className="font-medium">{d.room ? fmt(T.dev.roomShort, { room: d.room }) : d.label || d.code}</span>
                <span className="text-xs text-[var(--muted)]">{T.dev.kinds[d.kind] ?? d.kind}{d.model && !d.model.includes("Mozilla/") ? ` · ${d.model}` : ""}{d.appVersion ? ` · ${d.appVersion}` : ""}</span>
                {d.state !== "habilitado" ? <Chip size="sm" variant="soft" color="warning">{d.state}</Chip> : null}
                {d.delivery ? <Chip size="sm" variant="soft">{T.dev.deliveries[d.delivery]}{d.fallback ? ` → ${T.dev.deliveries[d.fallback]}` : ""}</Chip> : null}
              </div>
              <p className="text-xs text-[var(--muted)]">{d.lastSeen ? fmt(T.dev.lastSeen, { when: when(d.lastSeen) }) : S.neverSeen}{d.lastIp ? ` · ${d.lastIp}` : ""}{d.mac ? ` · ${d.mac}` : ""}</p>
              {d.net ? <NetLine net={d.net} /> : null}
            </li>
          ))}
        </ul>
      )}
      <a className="self-start text-sm text-[var(--accent)] underline" href={hrefFor({ name: "iptv", tab: "devices" })} onClick={() => state.close()}>{S.allDevices}</a>
    </div>
  );

  const activity = (
    <div className="flex flex-col gap-5" data-testid="iptv-sheet-activity">
      <section className="flex flex-col gap-2" data-testid="iptv-sheet-watching">
        <div className="flex items-center gap-2">
          <h3 className="text-sm font-semibold">{S.watching}</h3>
          {sessions?.length ? <Button size="sm" variant="ghost" className="ml-auto" isPending={kicking} onPress={() => void kick()}><Power size={14} aria-hidden /> {S.kick}</Button> : null}
        </div>
        {sessions === null ? <Spinner size="sm" /> : sessions.length === 0 ? <SheetEmpty>{S.notWatching}</SheetEmpty> : (
          <ul className="flex flex-col gap-1 rounded-2xl border border-[var(--border)] text-sm">
            {sessions.map((s, i) => (
              <li key={i} className="flex flex-wrap gap-x-3 border-b border-[var(--border)] px-3 py-2 last:border-0">
                <span className="font-medium">{channelName(s.channel)}</span>
                <span className="text-[var(--muted)]">{s.kind === "hls" ? "HLS" : "HTTP-TS"} · {s.ip} · {fmt(S.since, { when: when(s.since) })}</span>
                {s.agent ? <span className="w-full truncate text-xs text-[var(--muted)]" title={s.agent}>{s.agent}</span> : null}
              </li>
            ))}
          </ul>
        )}
        <p className="text-xs text-[var(--muted)]">{fmt(S.lastSeenLine, { when: sub.lastSeen ? when(sub.lastSeen) : T.sub.firstLogin, ip: sub.lastIp || "—" })}</p>
      </section>
      <section className="flex flex-col gap-2" data-testid="iptv-sheet-messages">
        <div className="flex items-center gap-2">
          <h3 className="text-sm font-semibold">{S.messages}{messages ? ` (${messages.length})` : ""}</h3>
          <a className="ml-auto text-xs text-[var(--accent)] underline" href={hrefFor({ name: "iptv", tab: "messages" })} onClick={() => state.close()}>{S.allMessages}</a>
        </div>
        {messages === null ? <Spinner size="sm" /> : messages.length === 0 ? <SheetEmpty>{S.noMessages}</SheetEmpty> : (
          <ul className="flex flex-col gap-1 text-sm">
            {messages.map((m) => (
              <li key={m.id} className="flex flex-wrap gap-x-3">
                <span className="font-medium">{m.title}</span>
                <span className="text-[var(--muted)]">{T.msg.kinds[m.kind]}{m.once ? ` · ${T.msg.onceTag}` : ""}</span>
              </li>
            ))}
          </ul>
        )}
      </section>
    </div>
  );

  return (
    <ResponsiveOverlay state={state} title={sub.name || sub.username} size="xl" footer={null} cancel={T.sheet.close}>
      <div className="flex flex-col gap-4" data-testid="iptv-sheet">
        <div className="flex flex-wrap items-center gap-2">
          <Chip size="sm" variant="soft" color={STATUS_COLOR[status]}>{T.status[status]}</Chip>
          {sub.argosServiceId ? <Chip size="sm" variant="soft">{T.argos} · {sub.argosServiceId}</Chip> : null}
          {sub.access === "inalambrico" ? <Chip size="sm" variant="soft" color="warning">{T.sub.accessWireless}</Chip> : null}
          {sub.access === "fibra" ? <Chip size="sm" variant="soft">{T.sub.accessFiber}</Chip> : null}
          {sub.kind === "sitio" ? <Chip size="sm" variant="soft" color="accent">{S.site}</Chip> : null}
        </div>
        {failed ? <Danger>{S.partial}</Danger> : null}
        <FormSteps label={S.views} compact steps={[
          { id: "summary", title: S.tabSummary, icon: Info, content: summary },
          { id: "statement", title: S.tabStatement, icon: FileSpreadsheet, content: statement },
          { id: "payments", title: S.tabPayments, icon: Wallet, content: paymentsView },
          { id: "devices", title: devices ? `${S.tabDevices} (${devices.length})` : S.tabDevices, icon: Tv, invalid: alerts > 0, content: devicesView },
          { id: "activity", title: S.tabActivity, icon: Radio, content: activity },
        ]} />
      </div>
    </ResponsiveOverlay>
  );
}

// ---------------------------------------------------------------------------------------------------------------
// Billing (subscribers Nodo bills itself)

export const BILL_COLOR: Record<BillingStatus, "success" | "warning" | "danger"> = { al_dia: "success", moroso: "warning", corte: "danger" };

export const PAY_METHODS: PayMethod[] = ["efectivo", "deposito", "transferencia", "tarjeta", "otro"];

export function BillingDialog({ state, api, sub, pkg, currency, onChange }: {
  state: ReturnType<typeof useOverlayState>; api: IptvApi; sub: IptvSubscriber; pkg?: IptvPackage; currency: string; onChange: () => void;
}) {
  const B = T.bill;
  const [bill, setBill] = useState<IptvBilling | null>(null);
  const [error, setError] = useState("");
  const [enabled, setEnabled] = useState(false);
  const [billDay, setBillDay] = useState("1");
  const [grace, setGrace] = useState("5");
  const [amount, setAmount] = useState("");
  const [method, setMethod] = useState<PayMethod>("efectivo");
  const [note, setNote] = useState("");
  const [adjusting, setAdjusting] = useState(false);
  const [pending, setPending] = useState(false);
  const money = (c: number) => formatMoney(c, currency);

  const show = useCallback((b: IptvBilling) => {
    setBill(b);
    setEnabled(b.enabled);
    if (b.enabled) {
      setBillDay(String(b.day ?? 1));
      setGrace(String(b.grace ?? 0));
    }
  }, []);
  useEffect(() => {
    void api.billing(sub.id).then(show).catch((e) => setError(errorText(e)));
  }, [api, sub.id, show]);

  const run = async (work: () => Promise<IptvBilling>, done: string) => {
    setPending(true);
    setError("");
    try {
      show(await work());
      toast.success(done);
      onChange();
      return true;
    } catch (e) {
      setError(errorText(e));
      return false;
    } finally {
      setPending(false);
    }
  };
  const saveSetup = () => void run(() => api.setBilling(sub.id, enabled ? Number.parseInt(billDay, 10) || 0 : 0, Number.parseInt(grace, 10) || 0), T.saved);
  const register = async () => {
    const cents = adjusting ? parseSigned(amount) : parseMoney(amount);
    if (cents === null || cents === 0) {
      setError(B.badAmount);
      return;
    }
    const ok = await run(() => api.addMovement(sub.id, adjusting ? { kind: "ajuste", amount: cents, note } : { kind: "pago", amount: cents, method, note }), adjusting ? B.adjusted : B.paid);
    if (ok) {
      setAmount("");
      setNote("");
    }
  };

  return (
    <ResponsiveOverlay state={state} title={fmt(B.title, { name: sub.name || sub.username })} size="lg" footer={null}>
      <div className="flex flex-col gap-5" data-testid="iptv-billing">
        {error ? <Danger>{error}</Danger> : null}
        {!bill && !error ? <div className="grid place-items-center py-6"><Spinner /></div> : null}
        {bill ? (
          <>
            <section className="flex flex-wrap items-center gap-x-6 gap-y-2 rounded-2xl border border-[var(--border)] bg-[var(--surface)] p-4 sm:p-5" data-testid="iptv-bill-balance">
              <div className="flex flex-col">
                <span className="text-xs text-[var(--muted)]">{B.balance}</span>
                <span className="text-2xl font-semibold tabular-nums">{money(Math.abs(bill.balance))}{bill.balance < 0 ? ` ${B.inFavor}` : ""}</span>
              </div>
              {bill.enabled ? (
                <div className="flex min-w-48 flex-1 flex-col gap-1">
                  <Chip size="sm" variant="soft" color={BILL_COLOR[bill.status]} className="self-start">{B.status[bill.status]}</Chip>
                  <span className="text-xs text-[var(--muted)]">{fmt(B.statusHelp[bill.status], { due: day(bill.dueAt), cut: day(bill.cutAt) })}</span>
                  {bill.autoCut ? <span className="text-xs text-[var(--danger)]">{B.autoCut}</span> : null}
                  {bill.nextChargeAt && bill.price > 0 ? <span className="text-xs text-[var(--muted)]">{fmt(B.next, { date: day(bill.nextChargeAt), amount: money(bill.price) })}</span> : null}
                </div>
              ) : null}
            </section>

            <fieldset className="flex flex-col gap-3 rounded-2xl border border-[var(--border)] bg-[var(--surface)] p-4 sm:p-5">
              <legend className="px-1 text-sm font-semibold">{B.setup}</legend>
              {!sub.packageId ? <p className="text-xs text-[var(--muted)]">{B.noPackage}</p> : null}
              {sub.packageId && !pkg?.price ? <p className="text-xs text-[var(--warning)]">{B.noPrice}</p> : null}
              {!bill.enabled ? <p className="text-xs text-[var(--muted)]">{B.off}</p> : null}
              <SwitchField label={B.enable} isSelected={enabled} onChange={setEnabled} />
              {enabled ? (
                <div className="grid gap-3 sm:grid-cols-2">
                  <Field label={B.day} help={B.dayHelp} value={billDay} onChange={setBillDay} mode="numeric" testId="iptv-bill-day" />
                  <Field label={B.grace} help={B.graceHelp} value={grace} onChange={setGrace} mode="numeric" testId="iptv-bill-grace" />
                </div>
              ) : null}
              <Button variant="secondary" className="self-start" isPending={pending} onPress={saveSetup}
                isDisabled={enabled === bill.enabled && (!enabled || (billDay === String(bill.day) && grace === String(bill.grace)))}>{B.saveSetup}</Button>
            </fieldset>

            <fieldset className="flex flex-col gap-3 rounded-2xl border border-[var(--border)] bg-[var(--surface)] p-4 sm:p-5" data-testid="iptv-bill-pay">
              <legend className="px-1 text-sm font-semibold">{adjusting ? B.adjust : B.pay}</legend>
              {adjusting ? <p className="text-xs text-[var(--muted)]">{B.adjustHelp}</p> : null}
              <div className="grid gap-3 sm:grid-cols-2">
                <Field label={B.amount} help={adjusting ? undefined : B.amountHelp} value={amount} onChange={setAmount} mode={adjusting ? "text" : "numeric"} placeholder="0.00" testId="iptv-bill-amount" />
                {!adjusting ? <Pick label={B.method} value={method} onChange={(v) => setMethod(v as PayMethod)} options={PAY_METHODS.map((m): [string, string] => [m, B.methods[m]])} /> : null}
              </div>
              <Field label={adjusting ? B.adjustNote : B.note} value={note} onChange={setNote} />
              <div className="flex flex-wrap gap-2">
                <Button variant="primary" isPending={pending} isDisabled={!amount.trim() || (adjusting && !note.trim())} onPress={() => void register()} data-testid="iptv-bill-register">{adjusting ? B.adjust : B.pay}</Button>
                {!adjusting && bill.balance > 0 ? <Button variant="ghost" onPress={() => setAmount((bill.balance / 100).toFixed(2))}>{B.payAll}</Button> : null}
                <Button variant="ghost" onPress={() => { setAdjusting(!adjusting); setAmount(""); setError(""); }}>{adjusting ? B.pay : B.adjust}</Button>
              </div>
            </fieldset>

            <section className="flex flex-col gap-1">
              <h3 className="text-sm font-semibold">{B.history}</h3>
              {bill.movements.length === 0 ? <p className="text-sm text-[var(--muted)]">{B.noHistory}</p> : null}
              <ul className="max-h-72 overflow-y-auto text-sm" data-testid="iptv-bill-history">
                {bill.movements.map((m) => (
                  <li key={m.id} className="flex items-baseline gap-3 border-b border-[var(--border)] py-1.5 last:border-0">
                    <span className="w-24 shrink-0 text-xs text-[var(--muted)]">{day(m.at)}</span>
                    <span className="min-w-0 flex-1">
                      {B.kinds[m.kind]}{m.period ? ` · ${fmt(B.cycle, { period: m.period })}` : ""}{m.method ? ` · ${B.methods[m.method]}` : ""}
                      {m.note ? <span className="text-[var(--muted)]"> · {m.note}</span> : null}
                      {m.actor ? <span className="text-xs text-[var(--muted)]"> · {fmt(B.by, { who: m.actor })}</span> : null}
                    </span>
                    <span className={`shrink-0 tabular-nums ${m.kind === "pago" || m.amount < 0 ? "text-[var(--success)]" : ""}`}>
                      {m.kind === "pago" || m.amount < 0 ? "−" : "+"}{money(Math.abs(m.amount))}
                    </span>
                  </li>
                ))}
              </ul>
            </section>
          </>
        ) : null}
      </div>
    </ResponsiveOverlay>
  );
}
