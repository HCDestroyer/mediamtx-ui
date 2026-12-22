import { useEffect, useState, type ReactNode } from "react";
import { Button, Chip, Spinner, toast, useOverlayState } from "@heroui/react";
import { Info, Tv, Radio, Copy, FileSpreadsheet, KeyRound, Link2, Pencil, Power, Trash2, Wallet } from "lucide-react";
import { statusOf, type IptvMovement, type IptvApi, type IptvDevice, type IptvPackage, type IptvSession, type IptvSubscriber, formatMoney, effectOf, type IptvBilling, messageFor, messageLive, type IptvMessage } from "../../core/agent/iptv";
import { ResponsiveOverlay } from "../../components/ResponsiveOverlay";
import { fmt } from "../../i18n/es";
import { hrefFor } from "../../router";
import { deviceAlert } from "./devices";
import { Danger, FormSteps, NetLine, STATUS_COLOR, T, day, errorText, when } from "./shared";
import { BILL_COLOR } from "./subscriberBilling";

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
