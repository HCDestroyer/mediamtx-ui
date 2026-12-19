import { useCallback, useEffect, useMemo, useState } from "react";
import { AlertDialog, Button, Chip, Input, Label, TextField, toast, useOverlayState } from "@heroui/react";
import { Coins, Copy, FileSpreadsheet, Gift, KeyRound, Link2, MessageSquareText, Pause, Pencil, Play, Plus, RefreshCw, Search, Share2, Store, Trash2, Users } from "lucide-react";
import { AgentError, type AgentClient } from "../core/agent/api";
import type { IptvPackage, ListLinks } from "../core/agent/iptv";
import {
  clientMessage, myResellerApi, resellerLinesCsv, resellersApi, type Reseller, type ResellerLine, type ResellerMe, type ResellerMove, type ResellerPackage,
} from "../core/agent/resellers";
import { EmptyView, ErrorView, LoadingView, problemOf } from "../components/StateViews";
import { ResponsiveOverlay } from "../components/ResponsiveOverlay";
import { RowMenu } from "../components/RowMenu";
import { SwitchField } from "../components/SwitchField";
import { useActiveAgent } from "../hooks/useAgentClient";
import { fmt, t } from "../i18n/es";
import { copyText } from "../core/clipboard";

const R = t.resellers;

/** The agent's reason in the reseller's words when there is one, else the generic failure. */
function errorText(e: unknown): string {
  if (e instanceof AgentError && e.detail) {
    const known = Object.entries(R.errors).find(([k]) => e.detail?.includes(k));
    return known ? known[1] : e.detail;
  }
  return R.failed;
}

function day(unix?: number): string {
  return unix ? new Date(unix * 1000).toLocaleDateString("es", { day: "numeric", month: "short", year: "numeric" }) : "";
}

function Field({ label, value, onChange, help, type, mode, autoFocus, testId }: {
  label: string; value: string; onChange: (v: string) => void; help?: string; type?: string; mode?: "text" | "numeric"; autoFocus?: boolean; testId?: string;
}) {
  return (
    <TextField value={value} onChange={onChange} autoFocus={autoFocus}>
      <Label>{label}</Label>
      <Input fullWidth type={type} inputMode={mode} autoCapitalize="none" autoCorrect="off" spellCheck={false} data-testid={testId} />
      {help ? <p className="text-xs text-[var(--muted)]">{help}</p> : null}
    </TextField>
  );
}

function Confirm({ state, title, body, action, onConfirm }: {
  state: ReturnType<typeof useOverlayState>; title: string; body: string; action: string; onConfirm: () => void;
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
              <Button variant="danger" onPress={() => { state.close(); onConfirm(); }}>{action}</Button>
            </AlertDialog.Footer>
          </AlertDialog.Dialog>
        </AlertDialog.Container>
      </AlertDialog.Backdrop>
    </AlertDialog>
  );
}

function Moves({ moves }: { moves: ResellerMove[] | null }) {
  if (!moves) return <LoadingView rows={3} />;
  if (moves.length === 0) return <p className="text-sm text-[var(--muted)]">{R.noMoves}</p>;
  return (
    <ul className="flex flex-col divide-y divide-[var(--border)]" data-testid="reseller-moves">
      {moves.map((m) => (
        <li key={m.id} className="flex flex-wrap items-baseline justify-between gap-x-4 gap-y-1 py-2 text-sm">
          <span className="min-w-0 break-words">
            <span className="font-medium">{R.reasons[m.reason] ?? m.reason}</span>
            {m.line ? <span className="text-[var(--muted)]"> · {m.line}</span> : null}
            <span className="block text-xs text-[var(--muted)]">{new Date(m.at * 1000).toLocaleString("es")}{m.actor ? ` · ${m.actor}` : ""}</span>
          </span>
          {m.delta === 0 ? (
            // A hand-over, a trial or its removal moves no credits: no amount to show.
            <span className="shrink-0 text-xs text-[var(--muted)]">{R.noCredits}</span>
          ) : (
            <span className="shrink-0 tabular-nums">
              <span className={m.delta < 0 ? "text-[var(--danger)]" : "text-[var(--success)]"}>{m.delta > 0 ? `+${m.delta}` : m.delta}</span>
              <span className="text-[var(--muted)]"> → {m.balance}</span>
            </span>
          )}
        </li>
      ))}
    </ul>
  );
}

// ---- the operator's page ----

/** Downloads the lines on screen (with the view and search applied) as a spreadsheet. */
function exportLines(lines: ResellerLine[], pkgName: (id?: number) => string) {
  const csv = resellerLinesCsv(lines, { header: R.exportHeader, states: R.states, pkgName, yes: R.exportYes });
  const url = URL.createObjectURL(new Blob([csv], { type: "text/csv;charset=utf-8" }));
  const a = document.createElement("a");
  a.href = url;
  a.download = `mis-lineas-${new Date().toISOString().slice(0, 10)}.csv`;
  a.click();
  URL.revokeObjectURL(url);
}

/** Abonados filtered to one reseller's lines. */
function linesHref(username: string): string {
  return `#/iptv/subscribers?owner=${encodeURIComponent(username)}`;
}

/** IPTV → Revendedores: who sells lines, their credits and what they may sell. */
export function ResellersSection({ client, packages }: { client: AgentClient; packages: IptvPackage[] }) {
  const api = useMemo(() => resellersApi(client), [client]);
  const [data, setData] = useState<Reseller[] | null>(null);
  const [error, setError] = useState<unknown>(null);
  const [editing, setEditing] = useState<Reseller | null>(null);
  const [target, setTarget] = useState<Reseller | null>(null);
  const form = useOverlayState();
  const credits = useOverlayState();
  const history = useOverlayState();
  const del = useOverlayState();
  const reload = useCallback(() => {
    api.list().then((v) => { setData(v); setError(null); }, setError);
  }, [api]);
  useEffect(reload, [reload]);
  const pkgName = (id: number) => packages.find((p) => p.id === id)?.name ?? `#${id}`;
  if (error && !data) return <ErrorView title={R.failed} problem={problemOf(error)} onRetry={reload} />;
  return (
    <section className="flex flex-col gap-4" data-testid="resellers">
      <div className="flex flex-wrap items-center justify-end gap-3">
        <Button variant="primary" onPress={() => { setEditing(null); form.open(); }} data-testid="reseller-add"><Plus size={16} aria-hidden /> {R.add}</Button>
      </div>
      {!data ? <LoadingView rows={3} /> : null}
      {data && data.length === 0 ? <EmptyView icon={Store} title={R.empty} text={R.emptyHint} /> : null}
      {data && data.length > 0 ? (
        <ul className="flex flex-col divide-y divide-[var(--border)] rounded-2xl border border-[var(--border)]">
          {data.map((v) => (
            <li key={v.username} className="flex flex-wrap items-center gap-3 p-3">
              <div className="min-w-0 flex-1 basis-48">
                <p className="break-words font-semibold">{v.name || v.username}{v.disabled ? <Chip size="sm" variant="soft" color="warning" className="ml-2">{R.off}</Chip> : null}</p>
                <p className="break-words text-xs text-[var(--muted)]">
                  {v.username} · {v.packages.length ? v.packages.map((p) => `${pkgName(p.id)} ${p.credits} ${R.perMonth}`).join(" · ") : R.packages + ": —"}
                </p>
              </div>
              <div className="flex shrink-0 items-center gap-4 text-sm tabular-nums">
                <span title={R.credits} className="flex items-center gap-1"><Coins size={14} aria-hidden /> {v.credits}</span>
                <a href={linesHref(v.username)} title={R.seeLines} className="flex items-center gap-1 rounded hover:underline"><Users size={14} aria-hidden /> {v.maxLines ? fmt(R.linesOf, { n: v.lines, max: v.maxLines }) : v.lines}</a>
                {v.trialsPerDay ? <span className="flex items-center gap-1"><Gift size={14} aria-hidden /> {fmt(R.trialsOf, { n: v.trialsUsed ?? 0, max: v.trialsPerDay })}</span> : null}
              </div>
              <Button size="sm" variant="secondary" onPress={() => { setTarget(v); credits.open(); }}>{R.topUp}</Button>
              <RowMenu label={fmt(R.menu, { name: v.name || v.username })} actions={[
                { id: "lines", label: R.seeLines, icon: Users, onAction: () => { window.location.hash = linesHref(v.username); } },
                { id: "moves", label: R.moves, icon: RefreshCw, onAction: () => { setTarget(v); history.open(); } },
                { id: "edit", label: R.edit, icon: Pencil, onAction: () => { setEditing(v); form.open(); } },
                { id: "remove", label: R.remove, icon: Trash2, danger: true, onAction: () => { setTarget(v); del.open(); } },
              ]} />
            </li>
          ))}
        </ul>
      ) : null}
      {form.isOpen ? <ResellerForm api={api} state={form} reseller={editing} packages={packages} onSaved={reload} /> : null}
      {credits.isOpen && target ? <TopUpForm api={api} state={credits} reseller={target} onSaved={reload} /> : null}
      {history.isOpen && target ? <MovesOverlay load={() => api.moves(target.username)} state={history} title={`${R.moves} · ${target.name || target.username}`} /> : null}
      <Confirm state={del} title={fmt(R.removeTitle, { name: target?.name || target?.username || "" })} body={R.removeText} action={R.remove}
        onConfirm={() => { if (target) api.remove(target.username).then(reload, (e) => toast.danger(R.failed, { description: errorText(e) })); }} />
    </section>
  );
}

function ResellerForm({ api, state, reseller, packages, onSaved }: {
  api: ReturnType<typeof resellersApi>; state: ReturnType<typeof useOverlayState>; reseller: Reseller | null; packages: IptvPackage[]; onSaved: () => void;
}) {
  const [user, setUser] = useState(reseller?.username ?? "");
  const [name, setName] = useState(reseller?.name ?? "");
  const [maxLines, setMaxLines] = useState(String(reseller?.maxLines ?? 0));
  const [trials, setTrials] = useState(String(reseller?.trialsPerDay ?? 0));
  const [note, setNote] = useState(reseller?.note ?? "");
  const [disabled, setDisabled] = useState(reseller?.disabled ?? false);
  const [prices, setPrices] = useState<Record<number, string>>(() => Object.fromEntries((reseller?.packages ?? []).map((p) => [p.id, String(p.credits)])));
  const [busy, setBusy] = useState(false);
  const save = async () => {
    setBusy(true);
    try {
      const pk: ResellerPackage[] = Object.entries(prices).map(([id, c]) => ({ id: Number(id), credits: Math.max(0, Math.round(Number(c) || 0)) }));
      await api.save(user.trim(), { name, maxLines: Math.max(0, Math.round(Number(maxLines) || 0)), trialsPerDay: Math.min(100, Math.max(0, Math.round(Number(trials) || 0))), note, disabled, packages: pk });
      toast.success(R.saved);
      onSaved();
      state.close();
    } catch (e) {
      toast.danger(R.failed, { description: errorText(e) });
    } finally {
      setBusy(false);
    }
  };
  return (
    <ResponsiveOverlay state={state} title={reseller ? R.formEdit : R.formAdd}
      footer={<Button variant="primary" isPending={busy} isDisabled={!user.trim()} onPress={() => void save()} data-testid="reseller-save">{R.save}</Button>}>
      <div className="flex flex-col gap-4">
        {!reseller ? <Field label={R.user} value={user} onChange={setUser} help={R.userHelp} autoFocus testId="reseller-user" /> : null}
        <Field label={R.name} value={name} onChange={setName} />
        <Field label={R.maxLines} value={maxLines} onChange={setMaxLines} help={R.maxLinesHelp} mode="numeric" />
        <Field label={R.trialsPerDay} value={trials} onChange={setTrials} help={R.trialsPerDayHelp} mode="numeric" testId="reseller-trials" />
        <div className="flex flex-col gap-2">
          <span className="text-sm font-medium">{R.packages}</span>
          <span className="text-xs text-[var(--muted)]">{R.packagesHelp}</span>
          {packages.map((p) => {
            const on = prices[p.id] !== undefined;
            return (
              <div key={p.id} className="flex flex-wrap items-center gap-3">
                <SwitchField className="min-w-0 flex-1 basis-40" label={p.name} isSelected={on}
                  onChange={(v) => setPrices((cur) => { const next = { ...cur }; if (v) next[p.id] = next[p.id] ?? "1"; else delete next[p.id]; return next; })} />
                {on ? (
                  <TextField value={prices[p.id]} onChange={(v) => setPrices((cur) => ({ ...cur, [p.id]: v }))} aria-label={`${p.name} ${R.perMonth}`} className="w-36">
                    <div className="flex items-center gap-2"><Input inputMode="numeric" className="w-20" /><span className="text-xs text-[var(--muted)]">{R.perMonth}</span></div>
                  </TextField>
                ) : null}
              </div>
            );
          })}
        </div>
        <SwitchField label={R.disabled} help={R.disabledHelp} isSelected={disabled} onChange={setDisabled} />
        <Field label={R.note} value={note} onChange={setNote} />
      </div>
    </ResponsiveOverlay>
  );
}

function TopUpForm({ api, state, reseller, onSaved }: {
  api: ReturnType<typeof resellersApi>; state: ReturnType<typeof useOverlayState>; reseller: Reseller; onSaved: () => void;
}) {
  const [amount, setAmount] = useState("");
  const [note, setNote] = useState("");
  const [busy, setBusy] = useState(false);
  const n = Math.round(Number(amount) || 0);
  const save = async () => {
    setBusy(true);
    try {
      const v = await api.topUp(reseller.username, n, note);
      toast.success(fmt(R.topUpDone, { n: v.credits }));
      onSaved();
      state.close();
    } catch (e) {
      toast.danger(R.failed, { description: errorText(e) });
    } finally {
      setBusy(false);
    }
  };
  return (
    <ResponsiveOverlay state={state} title={`${R.topUp} · ${reseller.name || reseller.username}`}
      footer={<Button variant="primary" isPending={busy} isDisabled={n === 0} onPress={() => void save()} data-testid="reseller-topup-save">{R.topUp}</Button>}>
      <div className="flex flex-col gap-4">
        <p className="text-sm">{R.credits}: <span className="font-semibold tabular-nums">{reseller.credits}</span></p>
        <Field label={R.credits} value={amount} onChange={setAmount} help={R.topUpHelp} mode="numeric" autoFocus testId="reseller-topup" />
        <Field label={R.topUpNote} value={note} onChange={setNote} />
      </div>
    </ResponsiveOverlay>
  );
}

function MovesOverlay({ load, state, title }: { load: () => Promise<ResellerMove[]>; state: ReturnType<typeof useOverlayState>; title: string }) {
  const [moves, setMoves] = useState<ResellerMove[] | null>(null);
  useEffect(() => { load().then(setMoves, () => setMoves([])); }, [load]);
  return (
    <ResponsiveOverlay state={state} title={title} footer={null} cancel={R.close}>
      <Moves moves={moves} />
    </ResponsiveOverlay>
  );
}

// ---- the reseller's own page ----

/** What a reseller sees after signing in: its credits and its lines, nothing else of Nodo. */
export default function ResellerHome() {
  const { client } = useActiveAgent();
  const api = useMemo(() => (client ? myResellerApi(client) : null), [client]);
  const [me, setMe] = useState<ResellerMe | null>(null);
  const [lines, setLines] = useState<ResellerLine[] | null>(null);
  const [error, setError] = useState<unknown>(null);
  const [query, setQuery] = useState("");
  const [view, setView] = useState<LineView>("all");
  const [target, setTarget] = useState<ResellerLine | null>(null);
  const sell = useOverlayState();
  const trial = useOverlayState();
  const trialsLeft = me?.trialsPerDay ? Math.max(0, me.trialsPerDay - (me.trialsUsed ?? 0)) : 0;
  const extend = useOverlayState();
  const pass = useOverlayState();
  const links = useOverlayState();
  const history = useOverlayState();
  const del = useOverlayState();
  const reload = useCallback(() => {
    if (!api) return;
    Promise.all([api.me(), api.lines()]).then(([m, l]) => { setMe(m); setLines(l); setError(null); }, setError);
  }, [api]);
  useEffect(reload, [reload]);
  if (!api) return null;
  if (error && !me) {
    const notSetUp = error instanceof AgentError && error.status === 404;
    return notSetUp ? <EmptyView icon={Store} title={R.title} text={R.notSetUp} /> : <ErrorView title={R.failed} problem={problemOf(error)} onRetry={reload} />;
  }
  const q = query.trim().toLowerCase();
  const now = Date.now() / 1000;
  const counts = Object.fromEntries(LINE_VIEWS.map((v) => [v, (lines ?? []).filter((l) => inView(l, v, now)).length])) as Record<LineView, number>;
  const shown = (lines ?? [])
    .filter((l) => inView(l, view, now) && (!q || [l.username, l.name, l.contact].some((s) => s?.toLowerCase().includes(q))))
    .sort(view === "soon" || view === "late" ? (a, b) => (a.expiresAt ?? 0) - (b.expiresAt ?? 0) : () => 0);
  const pkgName = (id?: number) => me?.packages.find((p) => p.id === id)?.name ?? "";
  const toggle = async (l: ResellerLine) => {
    const state = l.state === "corte" ? "activo" : "corte";
    try {
      await api.edit(l.id, { name: l.name ?? "", contact: l.contact ?? "", note: l.note ?? "", state });
      toast.success(state === "corte" ? R.paused : R.resumed);
      reload();
    } catch (e) {
      toast.danger(R.failed, { description: errorText(e) });
    }
  };
  return (
    <div className="mx-auto flex w-full max-w-4xl flex-col gap-6" data-testid="reseller-home">
      <header className="flex flex-col gap-1">
        <h1 className="text-2xl font-bold">{R.title}</h1>
        <p className="text-sm text-[var(--muted)]">{R.subtitle}</p>
      </header>
      {me?.disabled ? <p className="rounded-xl border border-[var(--warning)] p-3 text-sm">{R.pausedMe}</p> : null}
      <div className="grid gap-3 [grid-template-columns:repeat(auto-fill,minmax(11rem,1fr))]">
        <button type="button" onClick={history.open} className="flex flex-col gap-1 rounded-2xl border border-[var(--border)] bg-[var(--surface)] p-4 text-left hover:bg-[var(--surface-secondary)]">
          <span className="flex items-center gap-2 text-xs text-[var(--muted)]"><Coins size={14} aria-hidden /> {R.balance}</span>
          <span className="text-2xl font-bold tabular-nums" data-testid="reseller-credits">{me?.credits ?? "…"}</span>
        </button>
        <div className="flex flex-col gap-1 rounded-2xl border border-[var(--border)] bg-[var(--surface)] p-4">
          <span className="flex items-center gap-2 text-xs text-[var(--muted)]"><Users size={14} aria-hidden /> {R.myLines}</span>
          <span className="text-2xl font-bold tabular-nums">{me ? (me.maxLines ? fmt(R.linesOf, { n: me.lines, max: me.maxLines }) : me.lines) : "…"}</span>
        </div>
      </div>
      <div className="flex flex-wrap items-end gap-3">
        <TextField value={query} onChange={setQuery} className="min-w-0 flex-1 basis-60" aria-label={R.search}>
          <div className="relative">
            <Search size={16} aria-hidden className="pointer-events-none absolute left-3 top-1/2 -translate-y-1/2 text-[var(--muted)]" />
            <Input fullWidth placeholder={R.search} className="pl-9" />
          </div>
        </TextField>
        <Button variant="primary" isDisabled={!me || me.disabled || me.packages.length === 0} onPress={sell.open} data-testid="reseller-sell"><Plus size={16} aria-hidden /> {R.sell}</Button>
        {me?.trialsPerDay ? (
          <Button variant="secondary" isDisabled={me.disabled || me.packages.length === 0 || trialsLeft === 0} onPress={trial.open} data-testid="reseller-trial">
            <Gift size={16} aria-hidden /> {R.trial} · {trialsLeft}/{me.trialsPerDay}
          </Button>
        ) : null}
        {shown.length > 0 ? (
          <Button variant="ghost" onPress={() => exportLines(shown, pkgName)} data-testid="reseller-export">
            <FileSpreadsheet size={16} aria-hidden /> {R.export}
          </Button>
        ) : null}
      </div>
      {lines && lines.length > 0 ? (
        <div className="flex flex-wrap gap-2" role="group" aria-label={R.viewsLabel} data-testid="reseller-views">
          {LINE_VIEWS.filter((v) => v === "all" || counts[v] > 0 || view === v).map((v) => (
            <Button key={v} size="sm" variant={view === v ? "primary" : "secondary"} aria-pressed={view === v} onPress={() => setView(v)}>
              {R.views[v]} <span className="tabular-nums">{counts[v]}</span>
            </Button>
          ))}
        </div>
      ) : null}
      {!lines ? <LoadingView rows={4} /> : null}
      {lines && lines.length === 0 ? <EmptyView icon={Users} title={R.noLines} text={R.noLinesHint} /> : null}
      {lines && lines.length > 0 && shown.length === 0 ? <EmptyView title={R.noneFound} /> : null}
      {shown.length > 0 ? (
        <ul className="flex flex-col divide-y divide-[var(--border)] rounded-2xl border border-[var(--border)]" data-testid="reseller-lines">
          {shown.map((l) => {
            const late = Boolean(l.expiresAt && l.expiresAt < now);
            return (
              <li key={l.id} className="flex flex-wrap items-center gap-3 p-3">
                <div className="min-w-0 flex-1 basis-48">
                  <p className="break-words font-semibold">{l.username}{l.name ? <span className="font-normal text-[var(--muted)]"> · {l.name}</span> : null}</p>
                  <p className="break-words text-xs text-[var(--muted)]">
                    {[pkgName(l.packageId), l.expiresAt ? fmt(late ? R.expired : R.expires, { date: day(l.expiresAt) }) : "", l.contact ?? ""].filter(Boolean).join(" · ")}
                  </p>
                </div>
                {isTrial(l) ? <Chip size="sm" variant="soft" color="accent">{R.trialChip}</Chip> : null}
                <Chip size="sm" variant="soft" color={late ? "danger" : l.state === "activo" ? "success" : "warning"}>{late ? fmt(R.expired, { date: "" }).trim() : R.states[l.state] ?? l.state}</Chip>
                <Button size="sm" variant="secondary" isDisabled={!me || me.disabled} onPress={() => { setTarget(l); extend.open(); }}>{R.extend}</Button>
                <RowMenu label={l.username} actions={[
                  { id: "links", label: R.connect, icon: Link2, onAction: () => { setTarget(l); links.open(); } },
                  l.state === "corte"
                    ? { id: "resume", label: R.resume, icon: Play, onAction: () => void toggle(l) }
                    : { id: "pause", label: R.pause, icon: Pause, onAction: () => void toggle(l) },
                  { id: "password", label: R.changePassword, icon: KeyRound, onAction: () => { setTarget(l); pass.open(); } },
                  { id: "remove", label: R.removeLine, icon: Trash2, danger: true, onAction: () => { setTarget(l); del.open(); } },
                ]} />
              </li>
            );
          })}
        </ul>
      ) : null}
      {sell.isOpen && me ? <SellForm api={api} me={me} state={sell} onDone={reload} /> : null}
      {trial.isOpen && me ? <SellForm api={api} me={me} state={trial} onDone={reload} trial left={trialsLeft} /> : null}
      {extend.isOpen && me && target ? <ExtendForm api={api} me={me} line={target} state={extend} onDone={reload} /> : null}
      {pass.isOpen && target ? <PasswordForm api={api} line={target} state={pass} /> : null}
      {links.isOpen && target ? <LinksOverlay api={api} line={target} state={links} /> : null}
      {history.isOpen ? <MovesOverlay load={api.moves} state={history} title={R.moves} /> : null}
      <Confirm state={del} title={fmt(R.removeLineTitle, { user: target?.username ?? "" })} body={R.removeLineText} action={R.removeLine}
        onConfirm={() => { if (target) api.remove(target.id).then(() => { toast.success(R.removed); reload(); }, (e) => toast.danger(R.failed, { description: errorText(e) })); }} />
    </div>
  );
}

type MyApi = ReturnType<typeof myResellerApi>;

/** Quick views of the reseller's lines: what to renew this week, what already ended, the trials. */
const LINE_VIEWS = ["all", "soon", "late", "trial"] as const;
type LineView = (typeof LINE_VIEWS)[number];
const SOON = 7 * 24 * 3600;

function inView(l: ResellerLine, v: LineView, now: number): boolean {
  const ends = l.expiresAt ?? 0;
  switch (v) {
    case "soon": return ends > now && ends - now <= SOON && l.state !== "baja";
    case "late": return ends > 0 && ends <= now;
    case "trial": return isTrial(l);
    default: return true;
  }
}

/** A trial line until it is renewed; older agents do not say, so a line that lives about a day counts as one. */
function isTrial(l: ResellerLine): boolean {
  return l.trial ?? Boolean(l.expiresAt && l.expiresAt - l.created <= 25 * 3600);
}

function MonthsField({ months, setMonths }: { months: string; setMonths: (v: string) => void }) {
  return (
    <div className="flex flex-col gap-2">
      <span className="text-sm font-medium">{R.months}</span>
      <div className="flex flex-wrap gap-2">
        {["1", "3", "6", "12"].map((m) => (
          <Button key={m} size="sm" variant={months === m ? "primary" : "secondary"} onPress={() => setMonths(m)}>{m}</Button>
        ))}
      </div>
    </div>
  );
}

// SellForm sells a line, or with trial opens a free 24-hour one (no months, no cost).
function SellForm({ api, me, state, onDone, trial, left = 0 }: { api: MyApi; me: ResellerMe; state: ReturnType<typeof useOverlayState>; onDone: () => void; trial?: boolean; left?: number }) {
  const [username, setUsername] = useState("");
  const [password, setPassword] = useState("");
  const [name, setName] = useState("");
  const [contact, setContact] = useState("");
  const [pkg, setPkg] = useState(me.packages[0]?.id ?? 0);
  const [months, setMonths] = useState("1");
  const [busy, setBusy] = useState(false);
  // After the sale: the message for the client, built while the password typed here is still known.
  const [ready, setReady] = useState<{ line: ResellerLine; server: string } | null>(null);
  const cost = trial ? 0 : (me.packages.find((p) => p.id === pkg)?.credits ?? 0) * Number(months);
  const short = cost > me.credits;
  const save = async () => {
    setBusy(true);
    try {
      const sale = { username: username.trim(), password, name, contact, note: "", packageId: pkg, months: Number(months) };
      const line = await (trial ? api.trial(sale) : api.sell(sale));
      toast.success(trial ? R.trialOpened : R.sold);
      onDone();
      const links = await api.links(line.id).catch(() => null);
      if (links) setReady({ line, server: links.server });
      else state.close();
    } catch (e) {
      toast.danger(R.failed, { description: errorText(e) });
    } finally {
      setBusy(false);
    }
  };
  if (ready) {
    return (
      <ResponsiveOverlay state={state} title={`${R.readyTitle} · ${ready.line.username}`} footer={null} cancel={R.close}>
        <ClientMessage text={clientMessage({ server: ready.server, username: ready.line.username, password, expires: day(ready.line.expiresAt) }, R.message)} help={R.messageHelp} />
      </ResponsiveOverlay>
    );
  }
  return (
    <ResponsiveOverlay state={state} title={trial ? R.trialTitle : R.sellTitle}
      footer={<Button variant="primary" isPending={busy} isDisabled={!username.trim() || password.length < 8 || short || !pkg} onPress={() => void save()} data-testid="reseller-sell-save">{trial ? R.trialOpen : R.sell}</Button>}>
      <div className="flex flex-col gap-4">
        {trial ? <p className="text-sm text-[var(--muted)]">{R.trialHelp}</p> : null}
        <Field label={R.username} value={username} onChange={setUsername} help={R.usernameHelp} autoFocus testId="sell-user" />
        <Field label={R.password} value={password} onChange={setPassword} help={R.passwordHelp} testId="sell-pass" />
        <Field label={R.name} value={name} onChange={setName} />
        <Field label={R.contact} value={contact} onChange={setContact} />
        <div className="flex flex-col gap-2">
          <span className="text-sm font-medium">{R.package}</span>
          <div className="flex flex-wrap gap-2">
            {me.packages.map((p) => (
              <Button key={p.id} size="sm" variant={pkg === p.id ? "primary" : "secondary"} onPress={() => setPkg(p.id)}>
                {trial ? p.name : `${p.name} · ${fmt(R.costShort, { n: p.credits })}`}
              </Button>
            ))}
          </div>
        </div>
        {trial ? (
          <p className="text-sm" role="status">{fmt(R.trialLeft, { n: left, max: me.trialsPerDay ?? 0 })}</p>
        ) : (
          <>
            <MonthsField months={months} setMonths={setMonths} />
            <p className={`text-sm ${short ? "text-[var(--danger)]" : ""}`} role="status">
              {short ? fmt(R.notEnough, { n: cost, have: me.credits }) : fmt(R.cost, { n: cost, left: me.credits - cost })}
            </p>
          </>
        )}
      </div>
    </ResponsiveOverlay>
  );
}

function ExtendForm({ api, me, line, state, onDone }: { api: MyApi; me: ResellerMe; line: ResellerLine; state: ReturnType<typeof useOverlayState>; onDone: () => void }) {
  const [months, setMonths] = useState("1");
  const [busy, setBusy] = useState(false);
  const price = me.packages.find((p) => p.id === line.packageId)?.credits;
  const cost = (price ?? 0) * Number(months);
  const short = price === undefined || cost > me.credits;
  const save = async () => {
    setBusy(true);
    try {
      const v = await api.extend(line.id, Number(months));
      toast.success(fmt(R.extended, { date: day(v.expiresAt) }));
      onDone();
      state.close();
    } catch (e) {
      toast.danger(R.failed, { description: errorText(e) });
    } finally {
      setBusy(false);
    }
  };
  return (
    <ResponsiveOverlay state={state} title={fmt(R.extendTitle, { user: line.username })}
      footer={<Button variant="primary" isPending={busy} isDisabled={short} onPress={() => void save()} data-testid="reseller-extend-save">{R.extend}</Button>}>
      <div className="flex flex-col gap-4">
        <MonthsField months={months} setMonths={setMonths} />
        <p className={`text-sm ${short ? "text-[var(--danger)]" : ""}`} role="status">
          {price === undefined ? R.errors["that package is not for sale to this reseller"]
            : short ? fmt(R.notEnough, { n: cost, have: me.credits }) : fmt(R.cost, { n: cost, left: me.credits - cost })}
        </p>
      </div>
    </ResponsiveOverlay>
  );
}

function PasswordForm({ api, line, state }: { api: MyApi; line: ResellerLine; state: ReturnType<typeof useOverlayState> }) {
  const [password, setPassword] = useState("");
  const [busy, setBusy] = useState(false);
  const save = async () => {
    setBusy(true);
    try {
      await api.password(line.id, password);
      toast.success(R.passwordDone);
      state.close();
    } catch (e) {
      toast.danger(R.failed, { description: errorText(e) });
    } finally {
      setBusy(false);
    }
  };
  return (
    <ResponsiveOverlay state={state} title={`${R.changePassword} · ${line.username}`}
      footer={<Button variant="primary" isPending={busy} isDisabled={password.length < 8} onPress={() => void save()}>{R.changePassword}</Button>}>
      <Field label={R.password} value={password} onChange={setPassword} help={R.passwordHelp} autoFocus />
    </ResponsiveOverlay>
  );
}

/** Copies with the fallback the panel needs over plain http in a LAN, and says whether it worked. */
async function copy(text: string, done: string) {
  if (await copyText(text)) toast.success(done);
  else toast.danger(R.failed);
}

/** The message for the client, with Copy and (on phones that can) Share, e.g. straight to WhatsApp. */
function ClientMessage({ text, help }: { text: string; help?: string }) {
  const canShare = typeof navigator !== "undefined" && typeof navigator.share === "function";
  return (
    <div className="flex flex-col gap-2" data-testid="client-message">
      <span className="flex items-center gap-1 text-xs text-[var(--muted)]"><MessageSquareText size={14} aria-hidden /> {R.messageLabel}</span>
      <pre className="whitespace-pre-wrap break-words rounded-lg bg-[var(--surface-secondary)] p-3 font-sans text-sm">{text}</pre>
      {help ? <p className="text-xs text-[var(--muted)]">{help}</p> : null}
      <div className="flex flex-wrap gap-2">
        <Button size="sm" variant="primary" data-testid="client-message-copy"
          onPress={() => void copy(text, R.messageCopied)}>
          <Copy size={14} aria-hidden /> {R.messageCopy}
        </Button>
        {canShare ? (
          <Button size="sm" variant="secondary" onPress={() => void navigator.share({ text }).catch(() => undefined)}>
            <Share2 size={14} aria-hidden /> {R.messageShare}
          </Button>
        ) : null}
      </div>
    </div>
  );
}

function CopyRow({ label, value }: { label: string; value: string }) {
  return (
    <div className="flex flex-col gap-1">
      <span className="text-xs text-[var(--muted)]">{label}</span>
      <div className="flex items-start gap-2">
        <code className="min-w-0 flex-1 break-all rounded-lg bg-[var(--surface-secondary)] px-2 py-1 text-xs">{value}</code>
        <Button size="sm" variant="tertiary" isIconOnly aria-label={`${R.copy} ${label}`}
          onPress={() => void copy(value, R.copied)}><Copy size={14} aria-hidden /></Button>
      </div>
    </div>
  );
}

function LinksOverlay({ api, line, state }: { api: MyApi; line: ResellerLine; state: ReturnType<typeof useOverlayState> }) {
  const [links, setLinks] = useState<ListLinks | null>(null);
  useEffect(() => { api.links(line.id).then(setLinks, () => setLinks(null)); }, [api, line.id]);
  return (
    <ResponsiveOverlay state={state} title={`${R.connect} · ${line.username}`} footer={null} cancel={R.close}>
      <div className="flex flex-col gap-3">
        <p className="text-xs text-[var(--muted)]">{R.connectHelp}</p>
        {!links ? <LoadingView rows={2} /> : (
          <>
            <ClientMessage text={clientMessage({ server: links.server, username: links.username, expires: day(line.expiresAt) }, R.message)} />
            <CopyRow label={R.server} value={links.server} />
            <CopyRow label={R.username} value={links.username} />
            <CopyRow label={R.m3u} value={links.m3uPlus} />
          </>
        )}
      </div>
    </ResponsiveOverlay>
  );
}
