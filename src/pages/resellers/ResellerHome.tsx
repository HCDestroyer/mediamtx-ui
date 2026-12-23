import { useCallback, useEffect, useMemo, useState } from "react";
import { Button, Chip, Input, TextField, toast, ToggleButton, useOverlayState } from "@heroui/react";
import { ChevronRight, Coins, FileSpreadsheet, Gift, KeyRound, Link2, MonitorPlay, Pause, Pencil, Play, Plus, Search, Store, Trash2, Users } from "lucide-react";
import { AgentError } from "../../core/agent/api";
import { myResellerApi, resellerLinesCsv, type ResellerLine, type ResellerMe } from "../../core/agent/resellers";
import { Choice } from "../../components/Choice";
import { EmptyView, ErrorView, LoadingView, problemOf } from "../../components/StateViews";
import { RowMenu } from "../../components/RowMenu";
import { useActiveAgent } from "../../hooks/useAgentClient";
import { useAccount } from "../../store/account";
import { fmt } from "../../i18n/es";
import { Confirm, errorText, expiryText, MovesOverlay, R } from "./shared";
import { EditLineForm, ExtendForm, LinksOverlay, PasswordForm, SellForm } from "./lineForms";
import { ScreensOverlay } from "./ScreensOverlay";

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

const viewClass = (selected: boolean) =>
  `plain min-h-8 rounded-full px-3 text-sm font-semibold transition-colors ${selected ? "bg-[var(--accent)] text-[var(--accent-foreground)]" : "bg-[var(--surface-secondary)] hover:bg-[var(--surface-tertiary)]"}`;

/** What a reseller sees after signing in: its credits and its lines, nothing else of Nodo. */
export default function ResellerHome() {
  const { client } = useActiveAgent();
  const self = useAccount((s) => s.user?.name);
  const api = useMemo(() => (client ? myResellerApi(client) : null), [client]);
  const [me, setMe] = useState<ResellerMe | null>(null);
  const [lines, setLines] = useState<ResellerLine[] | null>(null);
  const [error, setError] = useState<unknown>(null);
  const [query, setQuery] = useState("");
  const [view, setView] = useState<LineView>("all");
  const [target, setTarget] = useState<ResellerLine | null>(null);
  const sell = useOverlayState();
  const trial = useOverlayState();
  const extend = useOverlayState();
  const edit = useOverlayState();
  const pass = useOverlayState();
  const links = useOverlayState();
  const screens = useOverlayState();
  const history = useOverlayState();
  const del = useOverlayState();
  const trialsLeft = me?.trialsPerDay ? Math.max(0, me.trialsPerDay - (me.trialsUsed ?? 0)) : 0;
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
  const open = (l: ResellerLine, o: { open: () => void }) => { setTarget(l); o.open(); };
  return (
    <div className="mx-auto flex w-full max-w-4xl flex-col gap-6" data-testid="reseller-home">
      <header className="flex flex-col gap-1">
        <h1 className="text-2xl font-bold">{R.title}</h1>
        <p className="text-sm text-[var(--muted)]">{R.subtitle}</p>
      </header>
      {me?.disabled ? <p className="rounded-xl border border-[var(--warning)] p-3 text-sm">{R.pausedMe}</p> : null}
      <div className="grid gap-3 [grid-template-columns:repeat(auto-fill,minmax(13rem,1fr))]">
        <div className="flex flex-col gap-2 rounded-2xl border border-[var(--border)] bg-[var(--surface)] p-4">
          <span className="flex items-center gap-2 text-xs text-[var(--muted)]"><Coins size={14} aria-hidden /> {R.balance}</span>
          <span className="text-2xl font-bold tabular-nums" data-testid="reseller-credits">{me?.credits ?? "…"}</span>
          <Button size="sm" variant="ghost" className="-ml-2 self-start" onPress={history.open} data-testid="reseller-moves-open">
            {R.seeMoves} <ChevronRight size={14} aria-hidden />
          </Button>
        </div>
        <div className="flex flex-col gap-2 rounded-2xl border border-[var(--border)] bg-[var(--surface)] p-4">
          <span className="flex items-center gap-2 text-xs text-[var(--muted)]"><Users size={14} aria-hidden /> {R.myLines}</span>
          <span className="text-2xl font-bold tabular-nums">{me ? (me.maxLines ? fmt(R.linesOf, { n: me.lines, max: me.maxLines }) : me.lines) : "…"}</span>
        </div>
      </div>
      <div className="flex flex-wrap gap-3">
        <Button variant="primary" isDisabled={!me || me.disabled || me.packages.length === 0} onPress={sell.open} data-testid="reseller-sell"><Plus size={16} aria-hidden /> {R.sell}</Button>
        {me?.trialsPerDay ? (
          <Button variant="secondary" isDisabled={me.disabled || me.packages.length === 0 || trialsLeft === 0} onPress={trial.open} data-testid="reseller-trial">
            <Gift size={16} aria-hidden /> {R.trial} · {trialsLeft}/{me.trialsPerDay}
          </Button>
        ) : null}
      </div>
      {lines && lines.length > 0 ? (
        <div className="flex flex-col gap-3">
          <div className="flex flex-wrap items-center gap-3">
            <TextField value={query} onChange={setQuery} className="min-w-0 flex-1 basis-60" aria-label={R.search}>
              <div className="relative">
                <Search size={16} aria-hidden className="pointer-events-none absolute left-3 top-1/2 -translate-y-1/2 text-[var(--muted)]" />
                <Input fullWidth placeholder={R.search} className="pl-9" />
              </div>
            </TextField>
            <Button variant="ghost" isDisabled={shown.length === 0} onPress={() => exportLines(shown, pkgName)} data-testid="reseller-export">
              <FileSpreadsheet size={16} aria-hidden /> {R.export}
            </Button>
          </div>
          <Choice<LineView> aria-label={R.viewsLabel} value={view} onChange={setView} isDetached className="flex flex-wrap justify-start gap-2" data-testid="reseller-views">
            {LINE_VIEWS.filter((v) => v === "all" || counts[v] > 0 || view === v).map((v) => (
              <ToggleButton key={v} id={v} className={viewClass(view === v)}>
                {R.views[v]} <span className="ml-1 tabular-nums opacity-80">{counts[v]}</span>
              </ToggleButton>
            ))}
          </Choice>
        </div>
      ) : null}
      {!lines ? <LoadingView rows={4} /> : null}
      {lines && lines.length === 0 ? <EmptyView icon={Users} title={R.noLines} text={R.noLinesHint} /> : null}
      {lines && lines.length > 0 && shown.length === 0 ? <EmptyView title={R.noneFound} /> : null}
      {shown.length > 0 ? (
        <ul className="flex flex-col divide-y divide-[var(--border)] rounded-2xl border border-[var(--border)]" data-testid="reseller-lines">
          {shown.map((l) => {
            const late = Boolean(l.expiresAt && l.expiresAt < now);
            const forever = !l.expiresAt && !isTrial(l);
            return (
              <li key={l.id} className="flex flex-wrap items-center gap-x-3 gap-y-2 p-3">
                <div className="min-w-0 flex-1 basis-48">
                  <p className="break-words font-semibold">{l.username}{l.name ? <span className="font-normal text-[var(--muted)]"> · {l.name}</span> : null}</p>
                  <p className="break-words text-xs text-[var(--muted)]">
                    {[pkgName(l.packageId), expiryText(l.expiresAt, now), l.contact ?? ""].filter(Boolean).join(" · ")}
                  </p>
                </div>
                <div className="flex flex-wrap items-center gap-2">
                  {isTrial(l) ? <Chip size="sm" variant="soft" color="accent">{R.trialChip}</Chip> : null}
                  <Chip size="sm" variant="soft" color={late ? "danger" : l.state === "activo" ? "success" : "warning"}>{late ? fmt(R.expired, { date: "" }).trim() : R.states[l.state] ?? l.state}</Chip>
                  {forever ? null : <Button size="sm" variant="secondary" isDisabled={!me || me.disabled} onPress={() => open(l, extend)}>{R.extend}</Button>}
                  <RowMenu label={l.username} actions={[
                    { id: "screens", label: R.screensTitle, icon: MonitorPlay, onAction: () => open(l, screens) },
                    { id: "links", label: R.connect, icon: Link2, onAction: () => open(l, links) },
                    { id: "edit", label: R.editLine, icon: Pencil, onAction: () => open(l, edit) },
                    l.state === "corte"
                      ? { id: "resume", label: R.resume, icon: Play, onAction: () => void toggle(l) }
                      : { id: "pause", label: R.pause, icon: Pause, onAction: () => void toggle(l) },
                    { id: "password", label: R.changePassword, icon: KeyRound, onAction: () => open(l, pass) },
                    { id: "remove", label: R.removeLine, icon: Trash2, danger: true, onAction: () => open(l, del) },
                  ]} />
                </div>
              </li>
            );
          })}
        </ul>
      ) : null}
      {sell.isOpen && me ? <SellForm api={api} me={me} state={sell} onDone={reload} /> : null}
      {trial.isOpen && me ? <SellForm api={api} me={me} state={trial} onDone={reload} trial left={trialsLeft} /> : null}
      {extend.isOpen && me && target ? <ExtendForm api={api} me={me} line={target} state={extend} onDone={reload} trial={isTrial(target)} /> : null}
      {edit.isOpen && target ? <EditLineForm api={api} line={target} state={edit} onDone={reload} /> : null}
      {pass.isOpen && target ? <PasswordForm api={api} line={target} state={pass} /> : null}
      {links.isOpen && target ? <LinksOverlay api={api} line={target} state={links} /> : null}
      {screens.isOpen && target ? <ScreensOverlay api={api} line={target} state={screens} /> : null}
      {history.isOpen ? <MovesOverlay load={api.moves} state={history} title={R.moves} self={self ?? ""} /> : null}
      <Confirm state={del} title={fmt(R.removeLineTitle, { user: target?.username ?? "" })} body={R.removeLineText} action={R.removeLine}
        onConfirm={() => { if (target) api.remove(target.id).then(() => { toast.success(R.removed); reload(); }, (e) => toast.danger(R.failed, { description: errorText(e) })); }} />
    </div>
  );
}
