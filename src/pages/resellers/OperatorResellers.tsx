import { useCallback, useEffect, useMemo, useState, type ReactNode } from "react";
import { Alert, Button, Chip, Input, TextField, toast, useOverlayState } from "@heroui/react";
import { Coins, Gift, Pencil, Plus, RefreshCw, Store, Trash2, Users } from "lucide-react";
import type { AgentClient } from "../../core/agent/api";
import type { IptvPackage } from "../../core/agent/iptv";
import { resellersApi, type Reseller, type ResellerMove, type ResellerPackage } from "../../core/agent/resellers";
import { EmptyView, ErrorView, LoadingView, problemOf } from "../../components/StateViews";
import { ResponsiveOverlay } from "../../components/ResponsiveOverlay";
import { RowMenu } from "../../components/RowMenu";
import { SwitchField } from "../../components/SwitchField";
import { fmt } from "../../i18n/es";
import { Confirm, credits, errorText, Field, MovesOverlay, R, type OverlayState } from "./shared";

type Api = ReturnType<typeof resellersApi>;

/** Abonados filtered to one reseller's lines. */
function linesHref(username: string): string {
  return `#/iptv/subscribers?owner=${encodeURIComponent(username)}`;
}

/** Credits used this month (sales and renewals) across the resellers. */
function usedThisMonth(moves: ResellerMove[][]): number {
  const d = new Date();
  const since = new Date(d.getFullYear(), d.getMonth(), 1).getTime() / 1000;
  return moves.flat().filter((m) => m.at >= since && m.delta < 0 && m.reason !== "recarga").reduce((n, m) => n - m.delta, 0);
}

function Stat({ label, value }: { label: string; value: string | number }) {
  return (
    <div className="flex flex-col gap-1 rounded-2xl border border-[var(--border)] bg-[var(--surface)] p-4">
      <span className="text-xs text-[var(--muted)]">{label}</span>
      <span className="text-2xl font-bold tabular-nums">{value}</span>
    </div>
  );
}

/** IPTV → Revendedores: who sells lines, their credits and what they may sell. */
export function ResellersSection({ client, packages, publicUrls }: { client: AgentClient; packages: IptvPackage[]; publicUrls?: string[] }) {
  const api = useMemo(() => resellersApi(client), [client]);
  const [data, setData] = useState<Reseller[] | null>(null);
  const [used, setUsed] = useState<number | null>(null);
  const [error, setError] = useState<unknown>(null);
  const [editing, setEditing] = useState<Reseller | null>(null);
  const [target, setTarget] = useState<Reseller | null>(null);
  const form = useOverlayState();
  const topUp = useOverlayState();
  const history = useOverlayState();
  const del = useOverlayState();
  const reload = useCallback(() => {
    api.list().then((v) => {
      setData(v);
      setError(null);
      Promise.all(v.map((r) => api.moves(r.username).catch(() => []))).then((m) => setUsed(usedThisMonth(m)), () => setUsed(null));
    }, setError);
  }, [api]);
  useEffect(reload, [reload]);
  const pkgName = (id: number) => packages.find((p) => p.id === id)?.name ?? `#${id}`;
  if (error && !data) return <ErrorView title={R.failed} problem={problemOf(error)} onRetry={reload} />;
  const prices = (v: Reseller) => v.packages.map((p) => [`${pkgName(p.id)} ${fmt(R.perMonthOf, { credits: credits(p.credits) })}`, p.forever ? fmt(R.foreverOf, { credits: credits(p.forever) }) : ""].filter(Boolean).join(", ")).join(" · ");
  return (
    <section className="flex flex-col gap-4" data-testid="resellers">
      {publicUrls && !publicUrls.some((u) => u.trim()) ? (
        // Without a public address the links carry the one the reseller opened the panel by (often a LAN address).
        <Alert status="warning" data-testid="resellers-no-public-url">
          <Alert.Indicator />
          <Alert.Content>
            <Alert.Description>{R.noPublicUrl}</Alert.Description>
            <a href="#/iptv/settings" className="mt-1 inline-block text-sm font-semibold underline">{R.noPublicUrlAction}</a>
          </Alert.Content>
        </Alert>
      ) : null}
      {data && data.length > 0 ? (
        <div className="grid gap-3 [grid-template-columns:repeat(auto-fill,minmax(12rem,1fr))]" data-testid="resellers-summary">
          <Stat label={R.summaryCredits} value={data.reduce((n, r) => n + r.credits, 0)} />
          <Stat label={R.summaryLines} value={data.reduce((n, r) => n + r.lines, 0)} />
          <Stat label={R.summarySold} value={used ?? "…"} />
        </div>
      ) : null}
      <div className="flex flex-wrap items-center justify-end gap-3">
        <Button variant="primary" onPress={() => { setEditing(null); form.open(); }} data-testid="reseller-add"><Plus size={16} aria-hidden /> {R.add}</Button>
      </div>
      {!data ? <LoadingView rows={3} /> : null}
      {data && data.length === 0 ? <EmptyView icon={Store} title={R.empty} text={R.emptyHint} /> : null}
      {data && data.length > 0 ? (
        <ul className="flex flex-col divide-y divide-[var(--border)] rounded-2xl border border-[var(--border)]">
          {data.map((v) => (
            <li key={v.username} className="flex flex-wrap items-center gap-x-4 gap-y-2 p-3">
              <div className="min-w-0 flex-1 basis-56">
                <p className="break-words font-semibold">{v.name || v.username}{v.disabled ? <Chip size="sm" variant="soft" color="warning" className="ml-2">{R.off}</Chip> : null}</p>
                <p className="break-words text-xs text-[var(--muted)]">{v.username} · {v.packages.length ? prices(v) : `${R.packages}: —`}</p>
              </div>
              <div className="flex flex-wrap items-center gap-x-4 gap-y-1 text-sm tabular-nums">
                <span className="flex items-center gap-1"><Coins size={14} aria-hidden /> {credits(v.credits)}</span>
                <a href={linesHref(v.username)} className="flex items-center gap-1 rounded hover:underline">
                  <Users size={14} aria-hidden /> {v.maxLines ? fmt(R.linesOfMax, { n: v.lines, max: v.maxLines }) : fmt(R.linesCount, { n: v.lines })}
                </a>
                {v.trialsPerDay ? <span className="flex items-center gap-1"><Gift size={14} aria-hidden /> {fmt(R.trialsOf, { n: v.trialsUsed ?? 0, max: v.trialsPerDay })}</span> : null}
              </div>
              <div className="flex items-center gap-2">
                <Button size="sm" variant="secondary" onPress={() => { setTarget(v); topUp.open(); }}>{R.topUp}</Button>
                <RowMenu label={fmt(R.menu, { name: v.name || v.username })} actions={[
                  { id: "lines", label: R.seeLines, icon: Users, onAction: () => { window.location.hash = linesHref(v.username); } },
                  { id: "moves", label: R.moves, icon: RefreshCw, onAction: () => { setTarget(v); history.open(); } },
                  { id: "edit", label: R.edit, icon: Pencil, onAction: () => { setEditing(v); form.open(); } },
                  { id: "remove", label: R.remove, icon: Trash2, danger: true, onAction: () => { setTarget(v); del.open(); } },
                ]} />
              </div>
            </li>
          ))}
        </ul>
      ) : null}
      {form.isOpen ? <ResellerForm client={client} api={api} state={form} reseller={editing} packages={packages} onSaved={reload} /> : null}
      {topUp.isOpen && target ? <TopUpForm api={api} state={topUp} reseller={target} onSaved={reload} /> : null}
      {history.isOpen && target ? <MovesOverlay load={() => api.moves(target.username)} state={history} title={`${R.moves} · ${target.name || target.username}`} /> : null}
      <Confirm state={del} title={fmt(R.removeTitle, { name: target?.name || target?.username || "" })} body={R.removeText} action={R.remove}
        onConfirm={() => { if (target) api.remove(target.username).then(reload, (e) => toast.danger(R.failed, { description: errorText(e) })); }} />
    </section>
  );
}

function Section({ title, children }: { title: string; children: ReactNode }) {
  return (
    <fieldset className="flex flex-col gap-4 border-t border-[var(--border)] pt-4 first:border-t-0 first:pt-0">
      <legend className="pb-2 text-xs font-semibold uppercase tracking-wider text-[var(--muted)]">{title}</legend>
      {children}
    </fieldset>
  );
}

const whole = (v: string) => Math.max(0, Math.round(Number(v) || 0));

/** Adding a reseller creates its panel account too (unless the password is left empty for an existing one). */
function ResellerForm({ client, api, state, reseller, packages, onSaved }: {
  client: AgentClient; api: Api; state: OverlayState; reseller: Reseller | null; packages: IptvPackage[]; onSaved: () => void;
}) {
  const [user, setUser] = useState(reseller?.username ?? "");
  const [password, setPassword] = useState("");
  const [name, setName] = useState(reseller?.name ?? "");
  const [maxLines, setMaxLines] = useState(String(reseller?.maxLines ?? 0));
  const [trials, setTrials] = useState(String(reseller?.trialsPerDay ?? 0));
  const [note, setNote] = useState(reseller?.note ?? "");
  const [disabled, setDisabled] = useState(reseller?.disabled ?? false);
  type Price = { credits: string; forever: string };
  const [prices, setPrices] = useState<Record<number, Price>>(() =>
    Object.fromEntries((reseller?.packages ?? []).map((p) => [p.id, { credits: String(p.credits), forever: p.forever ? String(p.forever) : "" }])));
  const [busy, setBusy] = useState(false);
  const setPrice = (id: number, change: Partial<Price>) => setPrices((cur) => ({ ...cur, [id]: { credits: "", forever: "", ...cur[id], ...change } }));
  const save = async () => {
    setBusy(true);
    try {
      const username = user.trim();
      if (!reseller && password) {
        await client.addUser(username, password, "reseller");
        toast.success(fmt(R.accountCreated, { user: username }));
      }
      const pk: ResellerPackage[] = Object.entries(prices).map(([id, p]) => ({ id: Number(id), credits: whole(p.credits), ...(whole(p.forever) ? { forever: whole(p.forever) } : {}) }));
      await api.save(username, { name, maxLines: whole(maxLines), trialsPerDay: Math.min(100, whole(trials)), note, disabled, packages: pk });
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
      footer={<Button variant="primary" isPending={busy} isDisabled={!user.trim() || (password.length > 0 && password.length < 8)} onPress={() => void save()} data-testid="reseller-save">{R.save}</Button>}>
      <div className="flex flex-col gap-6">
        <Section title={R.sectionAccount}>
          {!reseller ? <Field label={R.user} value={user} onChange={setUser} help={R.userHelp} autoFocus testId="reseller-user" /> : null}
          {!reseller ? <Field label={R.accountPassword} value={password} onChange={setPassword} help={R.accountPasswordHelp} type="password" testId="reseller-password" /> : null}
          <Field label={R.name} value={name} onChange={setName} />
          <Field label={R.note} value={note} onChange={setNote} />
          {reseller ? <SwitchField label={R.disabled} help={R.disabledHelp} isSelected={disabled} onChange={setDisabled} /> : null}
        </Section>
        <Section title={R.sectionLimits}>
          <div className="grid gap-4 sm:grid-cols-2">
            <Field label={R.maxLines} value={maxLines} onChange={setMaxLines} help={R.maxLinesHelp} mode="numeric" />
            <Field label={R.trialsPerDay} value={trials} onChange={setTrials} mode="numeric" testId="reseller-trials" />
          </div>
          <p className="-mt-2 text-xs text-[var(--muted)]">{R.trialsPerDayHelp}</p>
        </Section>
        <Section title={R.sectionSale}>
          <p className="-mt-2 text-xs text-[var(--muted)]">{R.packagesHelp} {R.foreverPriceHelp}</p>
          {packages.map((p) => {
            const price = prices[p.id];
            return (
              <div key={p.id} className="flex flex-col gap-2 rounded-xl bg-[var(--surface-secondary)] p-3">
                <SwitchField label={p.name} isSelected={price !== undefined}
                  onChange={(v) => setPrices((cur) => { const next = { ...cur }; if (v) next[p.id] = next[p.id] ?? { credits: "1", forever: "" }; else delete next[p.id]; return next; })} />
                {price ? (
                  <div className="grid gap-3 sm:grid-cols-2">
                    <TextField value={price.credits} onChange={(v) => setPrice(p.id, { credits: v })} aria-label={`${p.name}: ${R.perMonth}`}>
                      <span className="text-xs text-[var(--muted)]">{R.perMonth}</span>
                      <Input inputMode="numeric" data-testid={`reseller-price-${p.id}`} />
                    </TextField>
                    <TextField value={price.forever} onChange={(v) => setPrice(p.id, { forever: v })} aria-label={`${p.name}: ${R.foreverPrice}`}>
                      <span className="text-xs text-[var(--muted)]">{R.foreverPrice}</span>
                      <Input inputMode="numeric" placeholder="—" data-testid={`reseller-forever-${p.id}`} />
                    </TextField>
                  </div>
                ) : null}
              </div>
            );
          })}
        </Section>
      </div>
    </ResponsiveOverlay>
  );
}

function TopUpForm({ api, state, reseller, onSaved }: { api: Api; state: OverlayState; reseller: Reseller; onSaved: () => void }) {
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
