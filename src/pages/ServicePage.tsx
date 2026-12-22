import { useCallback, useEffect, useMemo, useRef, useState, type ReactNode } from "react";
import { AlertDialog, Button, Card, Chip, Input, Label, Spinner, TextField, ToggleButton, ToggleButtonGroup, toast, useOverlayState } from "@heroui/react";
import {
  BadgeCheck, ChartColumn, ChevronRight, Copy, Download, HardDrive, ImagePlus, KeyRound, Pencil, Plus, RefreshCw, Search, Server, Settings2,
  Trash2, TriangleAlert, Unlink, type LucideIcon,
} from "lucide-react";
import { AgentError } from "../core/agent/api";
import {
  APPS_LICENSE, humanBytes, serviceApi, usageBy, type ServiceApi, type ServiceEntry, type ServiceLicense, type ServiceLicenseInput, type ServiceSeen,
  type ServiceUsage,
} from "../core/agent/service";
import { Choice } from "../components/Choice";
import { KpiCard } from "../components/KpiCard";
import { ResponsiveOverlay } from "../components/ResponsiveOverlay";
import { RowMenu } from "../components/RowMenu";
import { EmptyView, ErrorView, LoadingView, problemOf } from "../components/StateViews";
import { SwitchField } from "../components/SwitchField";
import { useActiveAgent } from "../hooks/useAgentClient";
import { fmt, t } from "../i18n/es";
import { hrefFor, useRoute } from "../router";
import { copyText } from "../core/clipboard";

const T = t.svc;

export type ServiceTab = "catalog" | "licenses" | "nodos" | "usage" | "settings";
const TABS: ServiceTab[] = ["catalog", "licenses", "nodos", "usage", "settings"];
const ICONS: Record<ServiceTab, LucideIcon> = { catalog: Server, licenses: KeyRound, nodos: HardDrive, usage: ChartColumn, settings: Settings2 };

const DAY = 86400;

function errorText(e: unknown): string {
  if (e instanceof AgentError && e.detail) return e.detail;
  return T.failed;
}

function day(unix: number | undefined): string {
  return unix ? new Date(unix * 1000).toLocaleDateString("es", { day: "numeric", month: "short", year: "numeric" }) : T.never;
}

function when(unix: number): string {
  const s = Math.max(0, Date.now() / 1000 - unix);
  if (s < 3600) return `hace ${Math.max(1, Math.round(s / 60))} min`;
  if (s < DAY) return `hace ${Math.round(s / 3600)} h`;
  return `hace ${Math.round(s / DAY)} días`;
}

function licenseState(l: ServiceLicense): "active" | "suspended" | "expired" {
  if (l.suspended) return "suspended";
  if (l.until && l.until * 1000 <= Date.now()) return "expired";
  return "active";
}
const LICENSE_COLOR = { active: "success", suspended: "warning", expired: "danger" } as const;

/** Loads one list and keeps it, with a way to load it again after a change. */
function useLoad<V>(load: (() => Promise<V>) | null): { data: V | null; error: unknown; reload: () => void } {
  const [data, setData] = useState<V | null>(null);
  const [error, setError] = useState<unknown>(null);
  const [n, setN] = useState(0);
  useEffect(() => {
    if (!load) return;
    let live = true;
    load().then((v) => { if (live) { setData(v); setError(null); } }, (e) => { if (live) setError(e); });
    return () => { live = false; };
  }, [load, n]);
  return { data, error, reload: useCallback(() => setN((x) => x + 1), []) };
}

function copy(text: string, done: string) {
  void copyText(text).then((ok) => (ok ? toast.success(done) : toast.danger(T.failed)));
}

function Confirm({ state, title, body, action, danger, onConfirm }: {
  state: ReturnType<typeof useOverlayState>; title: string; body: string; action: string; danger?: boolean; onConfirm: () => void;
}) {
  return (
    <AlertDialog isOpen={state.isOpen} onOpenChange={state.setOpen}>
      <AlertDialog.Backdrop>
        <AlertDialog.Container>
          <AlertDialog.Dialog>
            <AlertDialog.Header><AlertDialog.Heading>{title}</AlertDialog.Heading></AlertDialog.Header>
            <AlertDialog.Body><p>{body}</p></AlertDialog.Body>
            <AlertDialog.Footer>
              <Button variant="tertiary" onPress={state.close}>{t.edit.cancel}</Button>
              <Button variant={danger ? "danger" : "primary"} onPress={() => { state.close(); onConfirm(); }}>{action}</Button>
            </AlertDialog.Footer>
          </AlertDialog.Dialog>
        </AlertDialog.Container>
      </AlertDialog.Backdrop>
    </AlertDialog>
  );
}

function Field({ label, value, onChange, help, type, placeholder, testId, autoFocus, mode }: {
  label: string; value: string; onChange: (v: string) => void; help?: string; type?: string; placeholder?: string; testId?: string;
  autoFocus?: boolean; mode?: "text" | "numeric" | "url";
}) {
  return (
    <TextField value={value} onChange={onChange} autoFocus={autoFocus}>
      <Label>{label}</Label>
      <Input fullWidth type={type} inputMode={mode} placeholder={placeholder} autoCapitalize="none" autoCorrect="off" spellCheck={false} data-testid={testId} />
      {help ? <p className="text-xs text-[var(--muted)]">{help}</p> : null}
    </TextField>
  );
}

/** The logo of a catalog server, or its initial when it has none. */
function EntryLogo({ api, base, entry, bust, size = "size-9" }: { api: ServiceApi; base: string; entry?: Pick<ServiceEntry, "id" | "name" | "logo" | "blocked">; bust?: number; size?: string }) {
  if (entry?.logo && !entry.blocked) {
    return <img src={`${base}${api.logoPath(entry.id)}${bust ? `?v=${bust}` : ""}`} alt="" className={`${size} shrink-0 rounded-xl bg-white/10 object-contain`} />;
  }
  return <span aria-hidden className={`${size} grid shrink-0 place-items-center rounded-xl bg-[var(--surface-secondary)] text-sm font-bold`}>{(entry?.name ?? "?").slice(0, 1).toUpperCase()}</span>;
}

function Head({ tab }: { tab: ServiceTab }) {
  const Icon = ICONS[tab];
  const h = T.heads[tab];
  return (
    <header className="flex items-start gap-4">
      <span className="hidden size-12 shrink-0 place-items-center rounded-2xl bg-[linear-gradient(135deg,var(--accent),color-mix(in_oklab,var(--accent)_55%,#a855f7))] text-[var(--accent-foreground)] sm:grid">
        <Icon size={22} aria-hidden />
      </span>
      <div className="min-w-0 flex-1">
        <nav aria-label={T.trail} className="flex flex-wrap items-center gap-1 text-xs font-medium text-[var(--muted)]">
          <span>{T.title}</span>
          <ChevronRight size={12} aria-hidden />
          <a href={hrefFor({ name: "service", tab })} className="rounded hover:text-[var(--foreground)] hover:underline">{h.title}</a>
        </nav>
        <h1 className="page-title">{h.title}</h1>
        <p className="mt-0.5 max-w-2xl text-sm text-[var(--muted)]">{h.subtitle}</p>
      </div>
    </header>
  );
}

export default function ServicePage() {
  const route = useRoute();
  const tab: ServiceTab = route.name === "service" && TABS.includes(route.tab as ServiceTab) ? (route.tab as ServiceTab) : "catalog";
  const { client } = useActiveAgent();
  const api = useMemo(() => (client ? serviceApi(client) : null), [client]);
  if (!api || !client) return <LoadingView label={T.loading} variant="page" />;
  const base = client.baseUrl.replace(/\/+$/, "");
  return (
    <div className="flex flex-col gap-6" data-testid={`service-${tab}`}>
      <Head tab={tab} />
      {tab === "catalog" ? <CatalogView api={api} base={base} /> : null}
      {tab === "licenses" ? <LicensesView api={api} base={base} /> : null}
      {tab === "nodos" ? <NodosView api={api} /> : null}
      {tab === "usage" ? <UsageView api={api} /> : null}
      {tab === "settings" ? <SettingsView api={api} /> : null}
    </div>
  );
}

// ---- catalog ----

function CatalogView({ api, base }: { api: ServiceApi; base: string }) {
  const { data, error, reload } = useLoad(useCallback(() => api.catalog(), [api]));
  const [query, setQuery] = useState("");
  const [editing, setEditing] = useState<ServiceEntry | null>(null);
  const [target, setTarget] = useState<ServiceEntry | null>(null);
  const [bust, setBust] = useState(0);
  const form = useOverlayState();
  const del = useOverlayState();
  const q = query.trim().toLowerCase();
  const rows = (data ?? []).filter((e) => !q || e.name.toLowerCase().includes(q) || e.server.includes(q));
  const remove = async () => {
    if (!target) return;
    try {
      await api.removeEntry(target.id);
      toast.success(C.removed);
      reload();
    } catch (e) {
      toast.danger(T.failed, { description: errorText(e) });
    }
  };
  const menu = (e: ServiceEntry) => (
    <RowMenu label={fmt(C.menu, { name: e.name })} actions={[
      { id: "edit", label: C.edit, icon: Pencil, onAction: () => { setEditing(e); form.open(); } },
      { id: "remove", label: C.remove, icon: Trash2, danger: true, onAction: () => { setTarget(e); del.open(); } },
    ]} />
  );
  if (error && !data) return <ErrorView title={T.failed} problem={problemOf(error)} onRetry={reload} />;
  return (
    <section className="flex flex-col gap-4">
      <div className="flex flex-wrap items-end gap-3">
        <TextField value={query} onChange={setQuery} className="min-w-0 flex-1 basis-60" aria-label={C.search}>
          <div className="relative">
            <Search size={16} aria-hidden className="pointer-events-none absolute left-3 top-1/2 -translate-y-1/2 text-[var(--muted)]" />
            <Input fullWidth placeholder={C.search} className="pl-9" data-testid="svc-catalog-search" />
          </div>
        </TextField>
        <Button variant="primary" onPress={() => { setEditing(null); form.open(); }} data-testid="svc-catalog-add"><Plus size={16} aria-hidden /> {C.add}</Button>
      </div>
      {!data ? <LoadingView label={T.loading} rows={4} /> : null}
      {data && data.length === 0 ? <EmptyView icon={Server} title={C.empty} text={C.emptyHint} /> : null}
      {data && data.length > 0 && rows.length === 0 ? <EmptyView title={C.emptySearch} /> : null}
      {rows.length > 0 ? (
        <ul className="flex flex-col divide-y divide-[var(--border)] rounded-2xl border border-[var(--border)]" data-testid="svc-catalog">
          {rows.map((e) => (
            <li key={e.id} className="flex flex-wrap items-center gap-x-3 gap-y-1 px-3 py-2.5 sm:flex-nowrap" data-testid={`svc-entry-${e.id}`}>
              <EntryLogo api={api} base={base} entry={e} bust={bust} />
              <div className="min-w-0 flex-1 basis-40">
                <Button className="plain block max-w-full truncate text-left font-semibold hover:underline" onPress={() => { setEditing(e); form.open(); }}>{e.name}</Button>
                <span className="block break-all text-xs text-[var(--muted)]">{e.server}</span>
              </div>
              <span className="order-last w-full pl-12 text-xs text-[var(--muted)] sm:order-none sm:w-auto sm:pl-0">{fmt(C.useLine, { l: e.licenses, n: e.nodos })}</span>
              {e.apps && !e.blocked ? <Chip size="sm" variant="soft" color="accent">{C.appsChip}</Chip> : null}
              <Chip size="sm" variant="soft" color={e.blocked ? "danger" : "success"}>{e.blocked ? C.blocked : C.active}</Chip>
              {menu(e)}
            </li>
          ))}
        </ul>
      ) : null}
      {data && data.some((e) => e.apps && !e.blocked) ? <AddressProbe api={api} /> : null}
      {form.isOpen ? <EntryForm api={api} base={base} state={form} entry={editing} bust={bust} onSaved={() => { setBust(Date.now()); reload(); }} /> : null}
      <Confirm state={del} danger title={fmt(C.removeTitle, { name: target?.name ?? "" })} body={C.removeText} action={C.remove} onConfirm={() => void remove()} />
    </section>
  );
}
const C = T.catalog;

/** For support: what the LG and Samsung apps find for an address a viewer types. */
function AddressProbe({ api }: { api: ServiceApi }) {
  const [server, setServer] = useState("");
  const [busy, setBusy] = useState(false);
  const [result, setResult] = useState<{ ok: boolean; text: string } | null>(null);
  const run = async () => {
    if (!server.trim()) return;
    setBusy(true);
    try {
      const r = await api.checkAddress(server.trim());
      setResult(r.disponible ? { ok: true, text: fmt(C.probeYes, { name: r.nombre ?? "", server: r.url ?? "" }) } : { ok: false, text: C.probeNo });
    } catch (e) {
      setResult({ ok: false, text: errorText(e) });
    } finally {
      setBusy(false);
    }
  };
  return (
    <form className="flex flex-col gap-2 rounded-2xl border border-[var(--border)] p-3" onSubmit={(ev) => { ev.preventDefault(); void run(); }} data-testid="svc-probe">
      <span className="font-semibold">{C.probe}</span>
      <span className="text-xs text-[var(--muted)]">{C.probeHelp}</span>
      <div className="flex flex-wrap items-center gap-2">
        <TextField value={server} onChange={(v) => { setServer(v); setResult(null); }} className="min-w-0 flex-1 basis-60" aria-label={C.probe}>
          <Input fullWidth placeholder="proveedor.com:8080" />
        </TextField>
        <Button type="submit" variant="secondary" isDisabled={busy || !server.trim()}>{busy ? <Spinner size="sm" /> : null}{C.probeRun}</Button>
      </div>
      {result ? <Chip size="sm" variant="soft" color={result.ok ? "success" : "danger"} className="h-auto whitespace-normal break-words py-1">{result.text}</Chip> : null}
    </form>
  );
}

function readBase64(file: File): Promise<string> {
  return new Promise((resolve, reject) => {
    const r = new FileReader();
    r.onload = () => resolve(String(r.result).replace(/^data:[^,]*,/, ""));
    r.onerror = () => reject(r.error);
    r.readAsDataURL(file);
  });
}

function EntryForm({ api, base, state, entry, bust, onSaved }: {
  api: ServiceApi; base: string; state: ReturnType<typeof useOverlayState>; entry: ServiceEntry | null; bust: number; onSaved: () => void;
}) {
  const [name, setName] = useState(entry?.name ?? "");
  const [server, setServer] = useState(entry?.server ?? "");
  const [id, setId] = useState("");
  const [blocked, setBlocked] = useState(entry?.blocked ?? false);
  const [apps, setApps] = useState(entry?.apps ?? false);
  const [current, setCurrent] = useState<ServiceEntry | null>(entry);
  const [busy, setBusy] = useState(false);
  const [logoBust, setLogoBust] = useState(bust);
  const file = useRef<HTMLInputElement>(null);
  const save = async () => {
    setBusy(true);
    try {
      const saved = current
        ? await api.saveEntry(current.id, { name, server, blocked, apps })
        : await api.addEntry({ id: id.trim() || undefined, name, server, blocked, apps });
      toast.success(T.saved);
      onSaved();
      if (current) state.close();
      else setCurrent({ ...saved, licenses: 0, nodos: 0 }); // stays open: the logo goes on the saved server
    } catch (e) {
      toast.danger(T.failed, { description: errorText(e) });
    } finally {
      setBusy(false);
    }
  };
  const upload = async (f: File | undefined) => {
    if (!f || !current) return;
    if (f.size > 128 * 1024) {
      toast.danger(C.logoTooBig);
      return;
    }
    try {
      const saved = await api.setLogo(current.id, await readBase64(f));
      setCurrent((c) => (c ? { ...c, logo: saved.logo } : c));
      setLogoBust(Date.now());
      onSaved();
    } catch (e) {
      toast.danger(T.failed, { description: errorText(e) });
    }
  };
  const dropLogo = async () => {
    if (!current) return;
    try {
      await api.removeLogo(current.id);
      setCurrent((c) => (c ? { ...c, logo: "" } : c));
      onSaved();
    } catch (e) {
      toast.danger(T.failed, { description: errorText(e) });
    }
  };
  return (
    <ResponsiveOverlay state={state} title={current ? C.formEdit : C.formAdd}
      footer={<Button variant="primary" isPending={busy} isDisabled={!name.trim() || !server.trim()} onPress={() => void save()} data-testid="svc-entry-save">{C.save}</Button>}>
      <div className="flex flex-col gap-4">
        <Field label={C.name} value={name} onChange={setName} autoFocus testId="svc-entry-name" />
        <Field label={C.server} value={server} onChange={setServer} help={C.serverHelp} mode="url" placeholder="https://tv.ejemplo.com" testId="svc-entry-server" />
        {!current ? <Field label={C.id} value={id} onChange={setId} help={C.idHelp} /> : null}
        <SwitchField label={C.apps} help={C.appsHelp} isSelected={apps} onChange={setApps} />
        <SwitchField label={C.block} help={C.blockHelp} isSelected={blocked} onChange={setBlocked} />
        {current ? (
          <div className="flex flex-col gap-2">
            <span className="text-sm font-medium">{C.logo}</span>
            <div className="flex flex-wrap items-center gap-3">
              <EntryLogo api={api} base={base} entry={{ ...current, blocked: false }} bust={logoBust} size="size-16" />
              {/* native: hidden file picker opened from a HeroUI Button; HeroUI has no file trigger */}
              <input ref={file} type="file" accept="image/png,image/jpeg,image/webp,image/gif,image/svg+xml" className="hidden"
                onChange={(e) => { void upload(e.target.files?.[0]); e.target.value = ""; }} data-testid="svc-entry-logo" />
              <Button variant="secondary" size="sm" onPress={() => file.current?.click()}><ImagePlus size={16} aria-hidden /> {current.logo ? C.logoChange : C.logoUpload}</Button>
              {current.logo ? <Button variant="ghost" size="sm" onPress={() => void dropLogo()}>{C.logoRemove}</Button> : null}
            </div>
            <p className="text-xs text-[var(--muted)]">{C.logoHelp}</p>
          </div>
        ) : null}
      </div>
    </ResponsiveOverlay>
  );
}

// ---- licenses ----

const L = T.licenses;

function emptyInput(): ServiceLicenseInput {
  return { client: "", servers: [], maxServers: 0, maxNodos: 1, until: 0, suspended: false, note: "" };
}

function planLine(l: ServiceLicense): string {
  const servers = l.servers?.length ? fmt(L.someServers, { n: l.servers.length }) : L.allServers;
  return `${servers} · ${l.maxServers ? fmt(L.atOnce, { n: l.maxServers }) : L.unlimited}`;
}

function LicensesView({ api, base }: { api: ServiceApi; base: string }) {
  const { data, error, reload } = useLoad(useCallback(() => api.licenses(), [api]));
  const catalog = useLoad(useCallback(() => api.catalog(), [api]));
  const [editing, setEditing] = useState<ServiceLicense | null>(null);
  const [target, setTarget] = useState<ServiceLicense | null>(null);
  const [key, setKey] = useState<ServiceLicense | null>(null);
  const form = useOverlayState();
  const del = useOverlayState();
  const rot = useOverlayState();
  const keyState = useOverlayState();
  const showKey = (l: ServiceLicense) => { setKey(l); keyState.open(); };
  const act = async (f: () => Promise<unknown>, ok: string) => {
    try {
      await f();
      toast.success(ok);
      reload();
    } catch (e) {
      toast.danger(T.failed, { description: errorText(e) });
    }
  };
  if (error && !data) return <ErrorView title={T.failed} problem={problemOf(error)} onRetry={reload} />;
  return (
    <section className="flex flex-col gap-4">
      <div className="flex justify-end">
        <Button variant="primary" onPress={() => { setEditing(null); form.open(); }} data-testid="svc-license-add"><Plus size={16} aria-hidden /> {L.add}</Button>
      </div>
      {!data ? <LoadingView label={T.loading} rows={3} /> : null}
      {data && data.length === 0 ? <EmptyView icon={KeyRound} title={L.empty} text={L.emptyHint} /> : null}
      {data && data.length > 0 ? (
        <ul className="flex flex-col divide-y divide-[var(--border)] rounded-2xl border border-[var(--border)]" data-testid="svc-licenses">
          {data.map((l) => {
            const st = licenseState(l);
            return (
              <li key={l.id} className="flex flex-wrap items-center gap-x-3 gap-y-1 px-3 py-2.5" data-testid={`svc-license-${l.id}`}>
                <div className="min-w-0 flex-1 basis-48">
                  <Button className="plain block max-w-full truncate text-left font-semibold hover:underline" onPress={() => { setEditing(l); form.open(); }}>{l.client}</Button>
                  <span className="block text-xs text-[var(--muted)]">{fmt(L.keyHint, { hint: l.hint })} · {planLine(l)}</span>
                </div>
                <div className="flex flex-wrap items-center gap-x-3 gap-y-1 text-xs text-[var(--muted)]">
                  <span>{L.cols.until}: {day(l.until)}</span>
                  <span>{L.cols.nodos}: {l.maxNodos ? fmt(L.nodosOf, { n: l.nodos, max: l.maxNodos }) : l.nodos}</span>
                </div>
                <Chip size="sm" variant="soft" color={LICENSE_COLOR[st]}>{L[st]}</Chip>
                <RowMenu label={fmt(L.menu, { name: l.client })} actions={[
                  { id: "edit", label: L.edit, icon: Pencil, onAction: () => { setEditing(l); form.open(); } },
                  { id: "rotate", label: L.rotate, icon: RefreshCw, onAction: () => { setTarget(l); rot.open(); } },
                  { id: "remove", label: L.remove, icon: Trash2, danger: true, onAction: () => { setTarget(l); del.open(); } },
                ]} />
              </li>
            );
          })}
        </ul>
      ) : null}
      {form.isOpen ? (
        <LicenseForm api={api} base={base} state={form} license={editing} catalog={catalog.data ?? []}
          onSaved={(l) => { reload(); catalog.reload(); if (l.key) showKey(l); }} />
      ) : null}
      <KeyDialog state={keyState} license={key} />
      <Confirm state={rot} title={fmt(L.rotateTitle, { name: target?.client ?? "" })} body={L.rotateText} action={L.rotate}
        onConfirm={() => target && void api.rotateLicense(target.id).then((l) => { reload(); showKey(l); }, (e) => toast.danger(T.failed, { description: errorText(e) }))} />
      <Confirm state={del} danger title={fmt(L.removeTitle, { name: target?.client ?? "" })} body={L.removeText} action={L.remove}
        onConfirm={() => target && void act(() => api.removeLicense(target.id), L.removed)} />
    </section>
  );
}

/** The key, shown once: right after the license is made or its key is changed. */
function KeyDialog({ state, license }: { state: ReturnType<typeof useOverlayState>; license: ServiceLicense | null }) {
  return (
    <ResponsiveOverlay state={state} title={L.keyTitle} cancel={false}
      footer={<Button variant="primary" onPress={state.close}>{L.keyDone}</Button>}>
      <div className="flex flex-col gap-3">
        <p className="text-sm">{license?.client}</p>
        <div className="flex flex-wrap items-center gap-2 rounded-xl border border-[var(--border)] bg-[var(--surface-secondary)] p-3">
          <code className="min-w-0 flex-1 break-all font-mono text-base font-semibold" data-testid="svc-license-key">{license?.key}</code>
          <Button size="sm" variant="secondary" onPress={() => license?.key && copy(license.key, L.keyCopied)}><Copy size={14} aria-hidden /> {L.keyCopy}</Button>
        </div>
        <p className="text-sm text-[var(--muted)]">{L.keyText}</p>
      </div>
    </ResponsiveOverlay>
  );
}

function toDate(unix: number | undefined): string {
  if (!unix) return "";
  const d = new Date(unix * 1000);
  return `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, "0")}-${String(d.getDate()).padStart(2, "0")}`;
}

function fromDate(s: string): number {
  if (!s) return 0;
  const [y, m, d] = s.split("-").map(Number);
  return Math.floor(new Date(y ?? 0, (m ?? 1) - 1, d ?? 1, 23, 59, 59).getTime() / 1000);
}

function LicenseForm({ api, base, state, license, catalog, onSaved }: {
  api: ServiceApi; base: string; state: ReturnType<typeof useOverlayState>; license: ServiceLicense | null; catalog: ServiceEntry[];
  onSaved: (l: ServiceLicense) => void;
}) {
  const [v, setV] = useState<ServiceLicenseInput>(() => license
    ? { client: license.client, servers: license.servers ?? [], maxServers: license.maxServers ?? 0, maxNodos: license.maxNodos ?? 0, until: license.until ?? 0, suspended: !!license.suspended, note: license.note ?? "" }
    : emptyInput());
  const [busy, setBusy] = useState(false);
  const [find, setFind] = useState("");
  const set = (patch: Partial<ServiceLicenseInput>) => setV((x) => ({ ...x, ...patch }));
  const num = (s: string) => Math.max(0, Math.min(10000, Number.parseInt(s.replace(/\D/g, "") || "0", 10)));
  const save = async () => {
    setBusy(true);
    try {
      const saved = license ? await api.saveLicense(license.id, v) : await api.addLicense(v);
      toast.success(T.saved);
      state.close();
      onSaved(saved);
    } catch (e) {
      toast.danger(T.failed, { description: errorText(e) });
    } finally {
      setBusy(false);
    }
  };
  const q = find.trim().toLowerCase();
  const shown = catalog.filter((e) => !q || e.name.toLowerCase().includes(q));
  return (
    <ResponsiveOverlay state={state} title={license ? L.formEdit : L.formAdd} size="lg"
      footer={<Button variant="primary" isPending={busy} isDisabled={!v.client.trim()} onPress={() => void save()} data-testid="svc-license-save">{L.save}</Button>}>
      <div className="flex flex-col gap-4">
        <Field label={L.client} value={v.client} onChange={(client) => set({ client })} autoFocus testId="svc-license-client" />
        <div className="flex flex-col gap-2">
          <span className="text-sm font-medium">{L.servers}</span>
          {catalog.length > 8 ? (
            <TextField value={find} onChange={setFind} aria-label={C.search}><Input fullWidth placeholder={C.search} /></TextField>
          ) : null}
          <ToggleButtonGroup aria-label={L.servers} selectionMode="multiple" isDetached className="flex w-full flex-wrap justify-start gap-2"
            selectedKeys={v.servers}
            onSelectionChange={(keys) => set({ servers: [...v.servers.filter((id) => keys.has(id)), ...[...keys].map(String).filter((id) => !v.servers.includes(id))] })}>
            {shown.map((e) => {
              const on = v.servers.includes(e.id);
              return (
                <ToggleButton key={e.id} id={e.id} data-testid={`svc-license-server-${e.id}`}
                  className={`plain flex max-w-full items-center gap-2 rounded-xl border px-2 py-1.5 text-sm transition-colors ${on
                    ? "border-[var(--accent)] bg-[color-mix(in_oklab,var(--accent)_12%,transparent)] font-semibold" : "border-[var(--border)] hover:bg-[var(--surface-secondary)]"}`}>
                  <EntryLogo api={api} base={base} entry={e} size="size-6" />
                  <span className="break-words text-left">{e.name}</span>
                </ToggleButton>
              );
            })}
          </ToggleButtonGroup>
          <p className="text-xs text-[var(--muted)]">{L.serversHelp}</p>
        </div>
        <div className="grid gap-4 sm:grid-cols-2">
          <Field label={L.maxServers} value={String(v.maxServers)} onChange={(s) => set({ maxServers: num(s) })} mode="numeric" help={L.limitHelp} />
          <Field label={L.maxNodos} value={String(v.maxNodos)} onChange={(s) => set({ maxNodos: num(s) })} mode="numeric" help={L.limitHelp} />
        </div>
        <Field label={L.until} type="date" value={toDate(v.until)} onChange={(s) => set({ until: fromDate(s) })} help={L.untilHelp} />
        <SwitchField label={L.suspend} help={L.suspendHelp} isSelected={v.suspended} onChange={(suspended) => set({ suspended })} />
        <Field label={L.note} value={v.note} onChange={(note) => set({ note })} />
      </div>
    </ResponsiveOverlay>
  );
}

// ---- Nodo ----

const N = T.nodos;

function NodosView({ api }: { api: ServiceApi }) {
  const { data, error, reload } = useLoad(useCallback(() => api.nodos(), [api]));
  const licenses = useLoad(useCallback(() => api.licenses(), [api]));
  const catalog = useLoad(useCallback(() => api.catalog(), [api]));
  const [target, setTarget] = useState<ServiceSeen | null>(null);
  const forget = useOverlayState();
  const client = (id: string) => licenses.data?.find((l) => l.id === id)?.client ?? N.unknownLicense;
  const serverName = (id: string) => catalog.data?.find((e) => e.id === id)?.name ?? id;
  const now = Date.now() / 1000;
  if (error && !data) return <ErrorView title={T.failed} problem={problemOf(error)} onRetry={reload} />;
  return (
    <section className="flex flex-col gap-4">
      {!data ? <LoadingView label={T.loading} rows={3} /> : null}
      {data && data.length === 0 ? <EmptyView icon={HardDrive} title={N.empty} text={N.emptyHint} /> : null}
      {data && data.length > 0 ? (
        <ul className="flex flex-col divide-y divide-[var(--border)] rounded-2xl border border-[var(--border)]" data-testid="svc-nodos">
          {data.map((s) => {
            const live = Object.entries(s.servers ?? {}).filter(([, until]) => until > now);
            const stale = now - s.last > 2 * DAY;
            return (
              <li key={`${s.license}/${s.nodo}`} className="flex flex-wrap items-start gap-x-3 gap-y-1 px-3 py-2.5">
                <div className="min-w-0 flex-1 basis-56">
                  <span className="block font-semibold">{client(s.license)}</span>
                  <span className="block break-all font-mono text-xs text-[var(--muted)]">{s.nodo}</span>
                  <span className="block text-xs text-[var(--muted)]">{s.version || T.none} · {fmt(N.since, { date: day(s.first) })}</span>
                </div>
                <div className="flex min-w-0 flex-1 basis-56 flex-col gap-1">
                  <span className={`text-sm ${stale ? "font-semibold text-[var(--warning)]" : ""}`}>{when(s.last)}{stale ? ` · ${N.stale}` : ""}</span>
                  <div className="flex flex-wrap gap-1">
                    {live.length ? live.map(([id, until]) => (
                      <Chip key={id} size="sm" variant="soft" color="success" title={day(until)}>{serverName(id)}</Chip>
                    )) : <span className="text-xs text-[var(--muted)]">{fmt(N.authorized, { n: 0 })}</span>}
                  </div>
                </div>
                <RowMenu label={fmt(N.menu, { name: s.nodo.slice(0, 8) })} actions={[
                  { id: "forget", label: N.forget, icon: Unlink, danger: true, onAction: () => { setTarget(s); forget.open(); } },
                ]} />
              </li>
            );
          })}
        </ul>
      ) : null}
      <Confirm state={forget} danger title={N.forgetTitle} body={N.forgetText} action={N.forget}
        onConfirm={() => target && void api.forgetNodo(target.license, target.nodo).then(() => { toast.success(N.forgotten); reload(); }, (e) => toast.danger(T.failed, { description: errorText(e) }))} />
    </section>
  );
}

// ---- use ----

const U = T.usage;
const RANGES = ["7", "31", "90", "365"] as const;

function csv(rows: ServiceUsage[], client: (id: string) => string, server: (id: string) => string): string {
  const esc = (s: string) => (/[",\n;]/.test(s) ? `"${s.replace(/"/g, '""')}"` : s);
  const lines = ["dia,licencia,cliente,nodo,servidor,bytes,sesiones"];
  for (const u of rows) lines.push([u.day, u.license, client(u.license), u.nodo, server(u.server), String(u.bytes), String(u.sessions)].map(esc).join(","));
  return lines.join("\n") + "\n";
}

function UsageTable({ title, rows, name, max }: { title: string; rows: Array<{ id: string; bytes: number; sessions: number }>; name: (id: string) => string; max: number }) {
  return (
    <Card>
      <Card.Header><Card.Title>{title}</Card.Title></Card.Header>
      <Card.Content>
        <ul className="flex flex-col gap-2">
          {rows.map((r) => (
            <li key={r.id} className="flex flex-col gap-1">
              <div className="flex flex-wrap items-baseline justify-between gap-x-3 text-sm">
                <span className="min-w-0 break-words font-medium">{name(r.id)}</span>
                <span className="tabular-nums text-[var(--muted)]">{humanBytes(r.bytes)} · {r.sessions.toLocaleString("es")} {U.sessions.toLowerCase()}</span>
              </div>
              <span aria-hidden className="h-1.5 rounded-full bg-[var(--surface-secondary)]">
                <span className="block h-full rounded-full bg-[var(--accent)]" style={{ width: `${max ? Math.max(2, (r.bytes / max) * 100) : 0}%` }} />
              </span>
            </li>
          ))}
        </ul>
      </Card.Content>
    </Card>
  );
}

function UsageView({ api }: { api: ServiceApi }) {
  const [days, setDays] = useState<(typeof RANGES)[number]>("31");
  const { data, error, reload } = useLoad(useCallback(() => api.usage(Number(days)), [api, days]));
  const licenses = useLoad(useCallback(() => api.licenses(), [api]));
  const catalog = useLoad(useCallback(() => api.catalog(), [api]));
  const client = (id: string) => id === APPS_LICENSE ? U.apps : licenses.data?.find((l) => l.id === id)?.client ?? id;
  const server = (id: string) => catalog.data?.find((e) => e.id === id)?.name ?? id;
  const rows = data ?? [];
  const byLicense = usageBy(rows, "license");
  const byServer = usageBy(rows, "server");
  const byDay = useMemo(() => {
    const m = new Map<string, { id: string; bytes: number; sessions: number }>();
    for (const u of rows) {
      const x = m.get(u.day) ?? { id: u.day, bytes: 0, sessions: 0 };
      x.bytes += u.bytes;
      x.sessions += u.sessions;
      m.set(u.day, x);
    }
    return [...m.values()].sort((a, b) => b.id.localeCompare(a.id));
  }, [rows]);
  const total = byLicense.reduce((a, r) => ({ bytes: a.bytes + r.bytes, sessions: a.sessions + r.sessions }), { bytes: 0, sessions: 0 });
  const download = () => {
    const blob = new Blob([csv(rows, client, server)], { type: "text/csv;charset=utf-8" });
    const a = document.createElement("a");
    a.href = URL.createObjectURL(blob);
    a.download = `uso-servicio-${days}d.csv`;
    a.click();
    URL.revokeObjectURL(a.href);
  };
  if (error && !data) return <ErrorView title={T.failed} problem={problemOf(error)} onRetry={reload} />;
  return (
    <section className="flex flex-col gap-4">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <Choice<(typeof RANGES)[number]> aria-label={U.days} value={days} onChange={setDays} isDetached className="flex flex-wrap justify-start gap-1 rounded-xl border border-[var(--border)] p-1">
          {RANGES.map((r) => (
            <ToggleButton key={r} id={r}
              className={`plain rounded-lg px-3 py-1.5 text-sm ${days === r ? "bg-[var(--accent-soft)] font-semibold text-[var(--accent-soft-foreground)]" : "text-[var(--muted)] hover:text-[var(--foreground)]"}`}>
              {U.range[r]}
            </ToggleButton>
          ))}
        </Choice>
        <Button variant="secondary" isDisabled={!rows.length} onPress={download}><Download size={16} aria-hidden /> {U.export}</Button>
      </div>
      {!data ? <LoadingView label={T.loading} rows={3} variant="cards" /> : null}
      {data && rows.length === 0 ? <EmptyView icon={ChartColumn} title={U.empty} text={U.emptyHint} /> : null}
      {rows.length > 0 ? (
        <>
          <div className="grid gap-3 sm:grid-cols-2">
            <KpiCard icon={<ChartColumn size={16} aria-hidden />} label={`${U.total} · ${U.bytes}`} value={humanBytes(total.bytes)} />
            <KpiCard icon={<BadgeCheck size={16} aria-hidden />} label={`${U.total} · ${U.sessions}`} value={total.sessions.toLocaleString("es")} />
          </div>
          <div className="grid gap-4 lg:grid-cols-2">
            <UsageTable title={U.byLicense} rows={byLicense} name={client} max={byLicense[0]?.bytes ?? 0} />
            <UsageTable title={U.byServer} rows={byServer} name={server} max={byServer[0]?.bytes ?? 0} />
          </div>
          <UsageTable title={U.byDay} rows={byDay} name={(d) => new Date(`${d}T12:00:00Z`).toLocaleDateString("es", { weekday: "short", day: "numeric", month: "short" })}
            max={Math.max(0, ...byDay.map((d) => d.bytes))} />
        </>
      ) : null}
    </section>
  );
}

// ---- settings ----

const S = T.settings;

function SettingsView({ api }: { api: ServiceApi }) {
  const { data, error, reload } = useLoad(useCallback(() => api.settings(), [api]));
  const [url, setUrl] = useState<string | null>(null);
  const [daysText, setDaysText] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  if (error && !data) return <ErrorView title={T.failed} problem={problemOf(error)} onRetry={reload} />;
  if (!data) return <LoadingView label={T.loading} rows={2} />;
  const urlValue = url ?? data.publicUrl ?? "";
  const daysValue = daysText ?? (data.authDays ? String(data.authDays) : "");
  const save = async () => {
    setBusy(true);
    try {
      await api.saveSettings({ publicUrl: urlValue.trim(), authDays: Number.parseInt(daysValue || "0", 10) || 0 });
      toast.success(T.saved);
      setUrl(null);
      setDaysText(null);
      reload();
    } catch (e) {
      toast.danger(T.failed, { description: errorText(e) });
    } finally {
      setBusy(false);
    }
  };
  return (
    <section className="flex max-w-2xl flex-col gap-4">
      <Card>
        <Card.Header><Card.Title>{S.publicKey}</Card.Title><Card.Description>{S.publicKeyHelp}</Card.Description></Card.Header>
        <Card.Content>
          <div className="flex flex-wrap items-center gap-2 rounded-xl border border-[var(--border)] bg-[var(--surface-secondary)] p-3">
            <code className="min-w-0 flex-1 break-all font-mono text-sm" data-testid="svc-public-key">{data.publicKey}</code>
            <Button size="sm" variant="secondary" onPress={() => copy(data.publicKey, S.copied)}><Copy size={14} aria-hidden /> {S.copy}</Button>
          </div>
        </Card.Content>
      </Card>
      <Card>
        <Card.Content className="flex flex-col gap-4">
          <Field label={S.publicUrl} value={urlValue} onChange={setUrl} help={S.publicUrlHelp} mode="url" placeholder="https://" testId="svc-public-url" />
          <Field label={S.authDays} value={daysValue} onChange={(s) => setDaysText(s.replace(/\D/g, "").slice(0, 2))} help={S.authDaysHelp} mode="numeric" placeholder="7" />
          <div className="flex justify-end">
            <Button variant="primary" isPending={busy} isDisabled={url === null && daysText === null} onPress={() => void save()}>{S.save}</Button>
          </div>
        </Card.Content>
      </Card>
    </section>
  );
}

// ---- home ----

const H = T.home;

/** The start page of the «Servicio» edition: the business at a glance, and what needs a look. */
export function ServiceHome() {
  const { client } = useActiveAgent();
  const api = useMemo(() => (client ? serviceApi(client) : null), [client]);
  const catalog = useLoad(useMemo(() => (api ? () => api.catalog() : null), [api]));
  const licenses = useLoad(useMemo(() => (api ? () => api.licenses() : null), [api]));
  const nodos = useLoad(useMemo(() => (api ? () => api.nodos() : null), [api]));
  const usage = useLoad(useMemo(() => (api ? () => api.usage(1) : null), [api]));
  const now = Date.now() / 1000;
  const lic = licenses.data ?? [];
  const active = lic.filter((l) => licenseState(l) === "active");
  const expiring = active.filter((l) => l.until && l.until - now < 15 * DAY);
  const silent = (nodos.data ?? []).filter((s) => now - s.last > 2 * DAY);
  const today = (usage.data ?? []).reduce((a, u) => ({ bytes: a.bytes + u.bytes, sessions: a.sessions + u.sessions }), { bytes: 0, sessions: 0 });
  const clientOf = (id: string) => lic.find((l) => l.id === id)?.client ?? id;
  const attention: ReactNode[] = [
    ...expiring.map((l) => (
      <a key={`l-${l.id}`} href={hrefFor({ name: "service", tab: "licenses" })} className="flex flex-wrap items-center gap-2 rounded-xl px-3 py-2 hover:bg-[var(--surface-secondary)]">
        <TriangleAlert size={16} aria-hidden className="text-[var(--warning)]" />
        <span className="font-medium">{l.client}</span>
        <span className="text-sm text-[var(--muted)]">{fmt(H.expiresOn, { date: day(l.until) })}</span>
      </a>
    )),
    ...silent.map((s) => (
      <a key={`n-${s.license}-${s.nodo}`} href={hrefFor({ name: "service", tab: "nodos" })} className="flex flex-wrap items-center gap-2 rounded-xl px-3 py-2 hover:bg-[var(--surface-secondary)]">
        <TriangleAlert size={16} aria-hidden className="text-[var(--warning)]" />
        <span className="font-medium">{clientOf(s.license)}</span>
        <span className="text-sm text-[var(--muted)]">{fmt(H.silentFor, { when: when(s.last) })}</span>
      </a>
    )),
  ];
  const loading = !catalog.data || !licenses.data || !nodos.data;
  return (
    <div className="flex flex-col gap-6" data-testid="service-home">
      <header>
        <h1 className="page-title">{T.title}</h1>
        <p className="mt-0.5 text-sm text-[var(--muted)]">{H.title}</p>
      </header>
      {loading ? <LoadingView label={T.loading} variant="cards" /> : (
        <>
          <div className="grid gap-3 sm:grid-cols-2 xl:grid-cols-4">
            <a href={hrefFor({ name: "service", tab: "catalog" })}>
              <KpiCard icon={<Server size={16} aria-hidden />} label={H.servers} value={String(catalog.data?.length ?? 0)}
                hint={fmt(H.serversHint, { n: (catalog.data ?? []).filter((e) => e.blocked).length })} />
            </a>
            <a href={hrefFor({ name: "service", tab: "licenses" })}>
              <KpiCard icon={<KeyRound size={16} aria-hidden />} label={H.licenses} value={String(active.length)} hint={fmt(H.licensesHint, { n: lic.length })} />
            </a>
            <a href={hrefFor({ name: "service", tab: "nodos" })}>
              <KpiCard icon={<HardDrive size={16} aria-hidden />} label={H.nodos} value={String(nodos.data?.length ?? 0)}
                hint={fmt(H.nodosHint, { n: (nodos.data ?? []).filter((s) => now - s.last < DAY).length })} />
            </a>
            <a href={hrefFor({ name: "service", tab: "usage" })}>
              <KpiCard icon={<ChartColumn size={16} aria-hidden />} label={H.today} value={humanBytes(today.bytes)} hint={fmt(H.todayHint, { n: today.sessions })} />
            </a>
          </div>
          <Card>
            <Card.Header><Card.Title>{H.attention}</Card.Title></Card.Header>
            <Card.Content className="flex flex-col gap-1">
              {attention.length ? attention : <p className="flex items-center gap-2 text-sm text-[var(--muted)]"><BadgeCheck size={16} aria-hidden className="text-[var(--success)]" /> {H.allGood}</p>}
            </Card.Content>
          </Card>
        </>
      )}
    </div>
  );
}
