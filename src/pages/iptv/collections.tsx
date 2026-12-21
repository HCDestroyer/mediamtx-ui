import { useCallback, useEffect, useState } from "react";
import { Button } from "@heroui/react";
import { ChevronLeft, ChevronRight, FileSpreadsheet } from "lucide-react";
import { type IptvApi, formatMoney, reportCsv, effectOf, type IptvReport, type PayMethod } from "../../core/agent/iptv";
import { EmptyView, ErrorView, LoadingView, problemOf } from "../../components/StateViews";
import { fmt } from "../../i18n/es";
import { T } from "./shared";

/** YYYY-MM of a date, and the month n months away. */
export const monthOf = (d: Date) => `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, "0")}`;

export function shiftMonth(month: string, n: number): string {
  const [y, m] = month.split("-").map(Number);
  return monthOf(new Date(y!, m! - 1 + n, 1));
}

/**
 * The month's collections: what came in (and by which means), what was charged, and what is owed now; the lines
 * below and a spreadsheet to take away. Only for the subscribers Nodo bills: Argos invoices the linked ones.
 */
export function CollectionsSection({ api }: { api: IptvApi }) {
  const B = T.cobros;
  const thisMonth = monthOf(new Date());
  const [month, setMonth] = useState(thisMonth);
  const [rep, setRep] = useState<IptvReport | null>(null);
  const [failed, setFailed] = useState<ReturnType<typeof problemOf> | null>(null);
  const load = useCallback(async () => {
    try {
      setRep(await api.report(month));
      setFailed(null);
    } catch (e) {
      setFailed(problemOf(e));
    }
  }, [api, month]);
  useEffect(() => { setRep(null); void load(); }, [load]);

  const money = (c: number) => formatMoney(c, rep?.currency);
  const [y, m] = month.split("-").map(Number);
  const long = new Date(y!, m! - 1, 1).toLocaleDateString("es", { month: "long", year: "numeric" });
  const title = long.charAt(0).toUpperCase() + long.slice(1);
  const exportCsv = () => {
    if (!rep) return;
    const csv = reportCsv(rep, { kinds: T.bill.kinds, methods: T.bill.methods, header: B.columns });
    const url = URL.createObjectURL(new Blob([csv], { type: "text/csv;charset=utf-8" }));
    const a = document.createElement("a");
    a.href = url;
    a.download = `cobros-${month}.csv`;
    a.click();
    window.setTimeout(() => URL.revokeObjectURL(url), 1000);
  };
  const methods = rep ? (Object.entries(rep.byMethod) as Array<[PayMethod, number]>).filter(([, v]) => v > 0).sort((a, b) => b[1] - a[1]) : [];

  return (
    <div className="flex flex-col gap-4">
      <div className="flex flex-wrap items-center gap-2">
        <div className="flex items-center gap-1 rounded-2xl border border-[var(--border)] bg-[var(--surface)] p-1">
          <Button isIconOnly variant="ghost" size="sm" aria-label={B.prev} onPress={() => setMonth(shiftMonth(month, -1))}><ChevronLeft size={18} aria-hidden /></Button>
          <span className="min-w-36 text-center font-semibold" aria-live="polite" data-testid="cobros-month">{title}</span>
          <Button isIconOnly variant="ghost" size="sm" aria-label={B.next} isDisabled={month >= thisMonth} onPress={() => setMonth(shiftMonth(month, 1))}><ChevronRight size={18} aria-hidden /></Button>
        </div>
        {month !== thisMonth ? <Button variant="ghost" size="sm" onPress={() => setMonth(thisMonth)}>{B.thisMonth}</Button> : null}
        <span className="flex-1" />
        <Button variant="secondary" isDisabled={!rep || rep.lines.length === 0} onPress={exportCsv} data-testid="cobros-export">
          <FileSpreadsheet size={16} aria-hidden /> {B.export}
        </Button>
      </div>

      {failed && !rep ? <ErrorView title={B.loadFailed} problem={failed} onRetry={load} /> : null}
      {!rep && !failed ? <LoadingView rows={3} /> : null}
      {rep ? (
        <>
          <div className="grid gap-2 [grid-template-columns:repeat(auto-fill,minmax(9rem,1fr))]" data-testid="cobros-summary">
            <div className="rounded-2xl border border-[var(--border)] bg-[var(--surface)] px-4 py-3">
              <div className="text-2xl font-bold tabular-nums text-[var(--success)]">{money(rep.paid)}</div>
              <div className="text-xs text-[var(--muted)]">{B.paid}</div>
            </div>
            <div className="rounded-2xl border border-[var(--border)] bg-[var(--surface)] px-4 py-3">
              <div className="text-2xl font-bold tabular-nums">{money(rep.charged)}</div>
              <div className="text-xs text-[var(--muted)]">{B.charged}</div>
            </div>
            {rep.adjusted ? (
              <div className="rounded-2xl border border-[var(--border)] bg-[var(--surface)] px-4 py-3">
                <div className="text-2xl font-bold tabular-nums">{money(rep.adjusted)}</div>
                <div className="text-xs text-[var(--muted)]">{B.adjusted}</div>
              </div>
            ) : null}
            <div className="rounded-2xl border border-[var(--border)] bg-[var(--surface)] px-4 py-3">
              <div className={`text-2xl font-bold tabular-nums ${rep.owed > 0 ? "text-[var(--warning)]" : ""}`}>{money(rep.owed)}</div>
              <div className="text-xs text-[var(--muted)]">{fmt(B.owed, { overdue: rep.overdue, cut: rep.cut })}</div>
            </div>
          </div>

          {methods.length ? (
            <div className="flex flex-col gap-2 rounded-2xl border border-[var(--border)] bg-[var(--surface)] p-4" data-testid="cobros-methods">
              <p className="text-sm font-semibold">{B.byMethod}</p>
              {methods.map(([method, value]) => (
                <div key={method} className="grid grid-cols-[7rem_1fr_auto] items-center gap-3 text-sm">
                  <span className="text-[var(--muted)]">{T.bill.methods[method] ?? method}</span>
                  <svg viewBox="0 0 100 8" preserveAspectRatio="none" className="h-2 w-full" aria-hidden>
                    <rect width="100" height="8" rx="4" className="fill-[var(--surface-secondary)]" />
                    <rect width={Math.max(2, (value / rep.paid) * 100)} height="8" rx="4" className="fill-[var(--success)]" />
                  </svg>
                  <span className="tabular-nums">{money(value)}</span>
                </div>
              ))}
            </div>
          ) : null}

          {rep.lines.length === 0 ? (
            <EmptyView title={B.empty} text={rep.billed ? B.emptyHint : B.noneBilled} />
          ) : (
            <ul className="divide-y divide-[var(--border)] rounded-2xl border border-[var(--border)]" data-testid="cobros-lines">
              {[...rep.lines].reverse().map((l) => {
                const effect = effectOf(l);
                return (
                  <li key={l.id} className="flex flex-wrap items-baseline gap-x-3 gap-y-0.5 px-4 py-2.5 text-sm">
                    <span className="w-24 shrink-0 tabular-nums text-[var(--muted)]">{new Date(l.at * 1000).toLocaleDateString("es", { day: "numeric", month: "short" })}</span>
                    <span className="min-w-0 flex-1">
                      <span className="font-medium">{l.name || l.username}</span>
                      <span className="text-[var(--muted)]"> · {T.bill.kinds[l.kind]}
                        {l.period ? ` ${l.period}` : ""}{l.method ? ` · ${T.bill.methods[l.method] ?? l.method}` : ""}{l.note ? ` · ${l.note}` : ""}
                        {l.actor ? ` · ${fmt(T.bill.by, { who: l.actor })}` : ""}</span>
                    </span>
                    <span className={`tabular-nums font-semibold ${effect < 0 ? "text-[var(--success)]" : ""}`}>{effect < 0 ? "−" : "+"}{money(Math.abs(effect))}</span>
                  </li>
                );
              })}
            </ul>
          )}
          <p className="text-xs text-[var(--muted)]">{B.footnote}</p>
        </>
      ) : null}
    </div>
  );
}

// ---------------------------------------------------------------------------------------------------------------
// Devices
