import { useEffect, useState } from "react";
import { Button, ToggleButton, toast } from "@heroui/react";
import { Wand2 } from "lucide-react";
import type { ListLinks } from "../../core/agent/iptv";
import { clientMessage, newPassword, type myResellerApi, type ResellerLine, type ResellerMe } from "../../core/agent/resellers";
import { Choice } from "../../components/Choice";
import { LoadingView } from "../../components/StateViews";
import { ResponsiveOverlay } from "../../components/ResponsiveOverlay";
import { fmt } from "../../i18n/es";
import { ClientMessage, CopyRow, credits, day, errorText, Field, R, type OverlayState } from "./shared";
import { TermPicker, termOk, useTerm } from "./TermPicker";

export type MyApi = ReturnType<typeof myResellerApi>;
type Pkg = ResellerMe["packages"][number];

const option = (selected: boolean) =>
  `plain flex min-h-11 flex-col items-start justify-center rounded-xl px-3 py-1.5 text-left text-sm transition-colors ${
    selected ? "border border-transparent bg-[var(--accent)] text-[var(--accent-foreground)]" : "border border-[var(--border)] hover:bg-[var(--surface-secondary)]"}`;

/** What a package gives and costs: "2 pantallas · 1 crédito/mes". */
function pkgLine(p: Pkg, trial?: boolean): string {
  const screens = p.screens ? (p.screens === 1 ? R.screenOne : fmt(R.screens, { n: p.screens })) : "";
  return [screens, trial ? "" : fmt(R.perMonthOf, { credits: credits(p.credits) })].filter(Boolean).join(" · ");
}

function PackagePicker({ packages, value, onChange, trial, label = R.package }: {
  packages: Pkg[]; value: number; onChange: (id: number) => void; trial?: boolean; label?: string;
}) {
  return (
    <div className="flex flex-col gap-2">
      <span className="text-sm font-medium">{label}</span>
      <Choice<string> aria-label={label} value={String(value)} onChange={(v) => onChange(Number(v))} isDetached className="grid gap-2 [grid-template-columns:repeat(auto-fill,minmax(10rem,1fr))]">
        {packages.map((p) => (
          <ToggleButton key={p.id} id={String(p.id)} className={option(value === p.id)}>
            <span className="font-semibold">{p.name}</span>
            <span className="text-xs opacity-80">{pkgLine(p, trial)}</span>
          </ToggleButton>
        ))}
      </Choice>
    </div>
  );
}

/** A password field with a Generate button. */
function PasswordField({ value, onChange, autoFocus, testId }: { value: string; onChange: (v: string) => void; autoFocus?: boolean; testId?: string }) {
  return (
    <Field label={R.password} value={value} onChange={onChange} help={R.passwordHelp} autoFocus={autoFocus} testId={testId}
      end={<Button size="sm" variant="secondary" onPress={() => { onChange(newPassword()); toast.success(R.generated); }} data-testid="password-generate"><Wand2 size={14} aria-hidden /> {R.generate}</Button>} />
  );
}

// SellForm sells a line for a term, or with trial opens a free 24-hour one (no term, no cost).
export function SellForm({ api, me, state, onDone, trial, left = 0 }: { api: MyApi; me: ResellerMe; state: OverlayState; onDone: () => void; trial?: boolean; left?: number }) {
  const [username, setUsername] = useState("");
  const [password, setPassword] = useState("");
  const [name, setName] = useState("");
  const [contact, setContact] = useState("");
  const [pkg, setPkg] = useState(me.packages[0]?.id ?? 0);
  const term = useTerm();
  const [busy, setBusy] = useState(false);
  // After the sale: the message for the client, built while the password typed here is still known.
  const [ready, setReady] = useState<{ line: ResellerLine; server: string } | null>(null);
  const now = Date.now() / 1000;
  const price = me.packages.find((p) => p.id === pkg);
  const payable = trial || termOk(term, price, me.credits, now);
  const save = async () => {
    setBusy(true);
    try {
      const sale = { username: username.trim(), password, name, contact, note: "", packageId: pkg };
      const line = await (trial ? api.trial(sale) : api.sell(sale, term.term ?? { months: 1 }));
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
        <ClientMessage text={clientMessage({ server: ready.server, username: ready.line.username, password, expires: day(ready.line.expiresAt), never: !ready.line.expiresAt }, R.message)} help={R.messageHelp} />
      </ResponsiveOverlay>
    );
  }
  return (
    <ResponsiveOverlay state={state} title={trial ? R.trialTitle : R.sellTitle}
      footer={<Button variant="primary" isPending={busy} isDisabled={!username.trim() || password.length < 8 || !pkg || !payable} onPress={() => void save()} data-testid="reseller-sell-save">{trial ? R.trialOpen : R.sell}</Button>}>
      <div className="flex flex-col gap-4">
        {trial ? <p className="text-sm text-[var(--muted)]">{R.trialHelp}</p> : null}
        <Field label={R.username} value={username} onChange={setUsername} help={R.usernameHelp} autoFocus testId="sell-user" />
        <PasswordField value={password} onChange={setPassword} testId="sell-pass" />
        <div className="grid gap-4 sm:grid-cols-2">
          <Field label={R.name} value={name} onChange={setName} />
          <Field label={R.contact} value={contact} onChange={setContact} />
        </div>
        <PackagePicker packages={me.packages} value={pkg} onChange={setPkg} trial={trial} />
        {trial
          ? <p className="text-sm" role="status">{fmt(R.trialLeft, { n: left, max: me.trialsPerDay ?? 0 })}</p>
          : <TermPicker state={term} price={price} have={me.credits} now={now} />}
      </div>
    </ResponsiveOverlay>
  );
}

/** Renew a line for a term, optionally onto another package; a trial becomes a paid line. */
export function ExtendForm({ api, me, line, state, onDone, trial }: { api: MyApi; me: ResellerMe; line: ResellerLine; state: OverlayState; onDone: () => void; trial: boolean }) {
  const sold = me.packages.some((p) => p.id === line.packageId);
  const [pkg, setPkg] = useState(sold ? line.packageId ?? 0 : me.packages[0]?.id ?? 0);
  const term = useTerm();
  const [busy, setBusy] = useState(false);
  const now = Date.now() / 1000;
  const chosen = me.packages.find((p) => p.id === pkg);
  const price = chosen && { ...chosen, was: trial ? undefined : me.packages.find((p) => p.id === line.packageId)?.credits };
  const save = async () => {
    setBusy(true);
    try {
      const v = await api.extend(line.id, term.term ?? { months: 1 }, pkg !== line.packageId ? pkg : undefined);
      toast.success(v.expiresAt ? fmt(R.extended, { date: day(v.expiresAt) }) : R.endsNever);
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
      footer={<Button variant="primary" isPending={busy} isDisabled={!termOk(term, price, me.credits, now, line.expiresAt)} onPress={() => void save()} data-testid="reseller-extend-save">{R.extend}</Button>}>
      <div className="flex flex-col gap-4">
        {trial ? <p className="text-sm text-[var(--muted)]">{R.trialRenew}</p> : null}
        {me.packages.length > 1 || !sold ? <PackagePicker packages={me.packages} value={pkg} onChange={setPkg} label={R.changePackage} /> : null}
        <TermPicker state={term} price={price} have={me.credits} now={now} expires={line.expiresAt} />
      </div>
    </ResponsiveOverlay>
  );
}

/** Change a line's name, contact and note. */
export function EditLineForm({ api, line, state, onDone }: { api: MyApi; line: ResellerLine; state: OverlayState; onDone: () => void }) {
  const [name, setName] = useState(line.name ?? "");
  const [contact, setContact] = useState(line.contact ?? "");
  const [note, setNote] = useState(line.note ?? "");
  const [busy, setBusy] = useState(false);
  const save = async () => {
    setBusy(true);
    try {
      await api.edit(line.id, { name, contact, note, state: line.state === "corte" ? "corte" : "activo" });
      toast.success(R.lineSaved);
      onDone();
      state.close();
    } catch (e) {
      toast.danger(R.failed, { description: errorText(e) });
    } finally {
      setBusy(false);
    }
  };
  return (
    <ResponsiveOverlay state={state} title={fmt(R.editLineTitle, { user: line.username })}
      footer={<Button variant="primary" isPending={busy} onPress={() => void save()} data-testid="line-edit-save">{R.save}</Button>}>
      <div className="flex flex-col gap-4">
        <Field label={R.name} value={name} onChange={setName} autoFocus testId="line-edit-name" />
        <Field label={R.contact} value={contact} onChange={setContact} />
        <Field label={R.note} value={note} onChange={setNote} />
      </div>
    </ResponsiveOverlay>
  );
}

export function PasswordForm({ api, line, state }: { api: MyApi; line: ResellerLine; state: OverlayState }) {
  const [password, setPassword] = useState("");
  const [busy, setBusy] = useState(false);
  const [done, setDone] = useState(false);
  const save = async () => {
    setBusy(true);
    try {
      await api.password(line.id, password);
      toast.success(R.passwordDone);
      setDone(true);
    } catch (e) {
      toast.danger(R.failed, { description: errorText(e) });
    } finally {
      setBusy(false);
    }
  };
  if (done) {
    // The new password is known only now: the message to send the client goes with it.
    return (
      <ResponsiveOverlay state={state} title={`${R.changePassword} · ${line.username}`} footer={null} cancel={R.close}>
        <LinksMessage api={api} line={line} password={password} />
      </ResponsiveOverlay>
    );
  }
  return (
    <ResponsiveOverlay state={state} title={`${R.changePassword} · ${line.username}`}
      footer={<Button variant="primary" isPending={busy} isDisabled={password.length < 8} onPress={() => void save()}>{R.changePassword}</Button>}>
      <PasswordField value={password} onChange={setPassword} autoFocus />
    </ResponsiveOverlay>
  );
}

function LinksMessage({ api, line, password }: { api: MyApi; line: ResellerLine; password: string }) {
  const [links, setLinks] = useState<ListLinks | null>(null);
  useEffect(() => { api.links(line.id).then(setLinks, () => setLinks(null)); }, [api, line.id]);
  if (!links) return <LoadingView rows={2} />;
  return <ClientMessage text={clientMessage({ server: links.server, username: links.username, password, expires: day(line.expiresAt), never: !line.expiresAt }, R.message)} help={R.messageHelp} />;
}

export function LinksOverlay({ api, line, state }: { api: MyApi; line: ResellerLine; state: OverlayState }) {
  const [links, setLinks] = useState<ListLinks | null>(null);
  useEffect(() => { api.links(line.id).then(setLinks, () => setLinks(null)); }, [api, line.id]);
  return (
    <ResponsiveOverlay state={state} title={`${R.connect} · ${line.username}`} footer={null} cancel={R.close}>
      <div className="flex flex-col gap-3">
        <p className="text-xs text-[var(--muted)]">{R.connectHelp}</p>
        {!links ? <LoadingView rows={2} /> : (
          <>
            <ClientMessage text={clientMessage({ server: links.server, username: links.username, expires: day(line.expiresAt), never: !line.expiresAt }, R.message)} />
            <CopyRow label={R.server} value={links.server} />
            <CopyRow label={R.username} value={links.username} />
            <CopyRow label={R.m3u} value={links.m3uPlus} />
          </>
        )}
      </div>
    </ResponsiveOverlay>
  );
}
