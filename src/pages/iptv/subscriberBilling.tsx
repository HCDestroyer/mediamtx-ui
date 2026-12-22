import { useCallback, useEffect, useState } from "react";
import { Button, Chip, Spinner, toast, useOverlayState } from "@heroui/react";
import { type IptvApi, type IptvPackage, type IptvSubscriber, formatMoney, parseMoney, type IptvBilling, type PayMethod, type BillingStatus } from "../../core/agent/iptv";
import { ResponsiveOverlay } from "../../components/ResponsiveOverlay";
import { SwitchField } from "../../components/SwitchField";
import { fmt } from "../../i18n/es";
import { parseSigned } from "./packages";
import { Danger, Field, Pick, T, day, errorText } from "./shared";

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
