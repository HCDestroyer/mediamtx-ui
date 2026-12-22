// Billing of the subscribers Nodo bills itself: ledger, money and the month's collections. Part of the IPTV module of the agent (src/core/agent/iptv.ts).

export type BillingStatus = "al_dia" | "moroso" | "corte";
export type PayMethod = "efectivo" | "deposito" | "transferencia" | "tarjeta" | "otro";

/** A line of a subscriber's ledger; amounts in cents. */
export interface IptvMovement {
  id: number;
  kind: "cargo" | "pago" | "ajuste";
  amount: number;
  period?: string;
  method?: PayMethod;
  note?: string;
  at: number;
  actor?: string;
}

/** A subscriber's billing by Nodo (Argos bills the linked ones). */
export interface IptvBilling {
  enabled: boolean;
  day?: number;
  grace?: number;
  since?: number;
  price: number;
  balance: number;
  status: BillingStatus;
  dueAt?: number;
  cutAt?: number;
  nextChargeAt?: number;
  autoCut?: boolean;
  movements: IptvMovement[];
}

/** Cents as the panel writes money: "Q 150.00". */
export function formatMoney(cents: number, currency = "GTQ"): string {
  const sym = ({ GTQ: "Q", USD: "US$", MXN: "$", EUR: "€" } as Record<string, string>)[currency] ?? currency;
  const sign = cents < 0 ? "-" : "";
  const abs = Math.abs(Math.round(cents));
  const whole = Math.floor(abs / 100).toString().replace(/\B(?=(\d{3})+(?!\d))/g, ",");
  return `${sign}${sym} ${whole}.${String(abs % 100).padStart(2, "0")}`;
}

/** A ledger line in the month's collections, with its subscriber. */
export interface IptvReportLine extends IptvMovement {
  subscriberId: number;
  username: string;
  name?: string;
}

/** The month's collections of the subscribers Nodo bills. Amounts in cents; billed, overdue, cut and owed are now. */
export interface IptvReport {
  from: string;
  to: string;
  currency: string;
  charged: number;
  paid: number;
  adjusted: number;
  byMethod: Partial<Record<PayMethod, number>>;
  billed: number;
  overdue: number;
  cut: number;
  owed: number;
  lines: IptvReportLine[];
}

/** What a line does to the balance: a charge adds, a payment takes away, an adjustment goes with its sign. */
export function effectOf(line: Pick<IptvMovement, "kind" | "amount">): number {
  return line.kind === "pago" ? -Math.abs(line.amount) : line.amount;
}

const cents = (n: number) => `${n < 0 ? "-" : ""}${Math.floor(Math.abs(n) / 100)}.${String(Math.abs(n) % 100).padStart(2, "0")}`;

/** One CSV cell of free text: quoted when needed, and kept as text when a spreadsheet would run it as a formula. */
export function csvText(v: string): string {
  const safe = /^[=+\-@\t\r]/.test(v) ? `'${v}` : v;
  return /[",\n\r;]/.test(safe) ? `"${safe.replace(/"/g, '""')}"` : safe;
}

/**
 * The month's collections as a spreadsheet (CSV that Excel and LibreOffice open as is): one row per movement, the
 * amount with its effect on the balance. Text that a spreadsheet would run as a formula is kept as text.
 */
export function reportCsv(rep: IptvReport, labels: { kinds: Record<string, string>; methods: Record<string, string>; header: readonly string[] }): string {
  const text = csvText;
  const when = (at: number) => {
    const d = new Date(at * 1000);
    const p = (n: number) => String(n).padStart(2, "0");
    return `${d.getFullYear()}-${p(d.getMonth() + 1)}-${p(d.getDate())} ${p(d.getHours())}:${p(d.getMinutes())}`;
  };
  const rows = rep.lines.map((l) => [
    when(l.at), text(l.name || l.username), text(l.username), labels.kinds[l.kind] ?? l.kind, l.period ?? "",
    l.method ? labels.methods[l.method] ?? l.method : "", cents(effectOf(l)), text(l.note ?? ""), text(l.actor || "Nodo"),
  ].join(","));
  return "\uFEFF" + [labels.header.join(","), ...rows].join("\r\n") + "\r\n";
}

/** Reads "150", "150.5", "1,500.50" or "150,50" as cents; null when it is not an amount. */
export function parseMoney(text: string): number | null {
  let v = text.trim().replace(/^(Q|US\$|\$|€)\s*/i, "");
  if (/^\d+,\d{1,2}$/.test(v)) v = v.replace(",", ".");
  v = v.replace(/,/g, "");
  if (!/^\d+(\.\d{1,2})?$/.test(v)) return null;
  const [whole, frac = ""] = v.split(".");
  return Number(whole) * 100 + Number(frac.padEnd(2, "0"));
}
