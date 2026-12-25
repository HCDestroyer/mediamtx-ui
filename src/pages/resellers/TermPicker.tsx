import { useEffect, useState } from "react";
import { ToggleButton } from "@heroui/react";
import { Choice } from "../../components/Choice";
import { fromDateInput } from "../../core/agent/iptv/subscribers";
import { termPrice, upgradePrice, type Price, type Term } from "../../core/agent/resellers";
import { fmt } from "../../i18n/es";
import { credits, day, Field, R } from "./shared";

type Kind = "1" | "3" | "6" | "12" | "other" | "until" | "forever";

/** The term a reseller picks for a sale or a renewal: 1, 3, 6 or 12 months, another number, up to a date, or (when
 * the operator priced the package that way) for good. */
export function useTerm() {
  const [kind, setKind] = useState<Kind>("1");
  const [months, setMonths] = useState("");
  const [until, setUntil] = useState("");
  let term: Term | null;
  if (kind === "forever") term = { forever: true };
  else if (kind === "until") term = fromDateInput(until) ? { until: fromDateInput(until) } : null;
  else if (kind === "other") term = /^\d{1,2}$/.test(months.trim()) ? { months: Number(months) } : null;
  else term = { months: Number(kind) };
  return { kind, setKind, months, setMonths, until, setUntil, term };
}

type TermState = ReturnType<typeof useTerm>;

const option = (selected: boolean) =>
  `plain min-h-9 rounded-lg px-3 text-sm font-semibold transition-colors ${selected ? "border border-transparent bg-[var(--accent)] text-[var(--accent-foreground)]" : "border border-[var(--border)] hover:bg-[var(--surface-secondary)]"}`;

/**
 * The term picker and what it costs for the package (price per month, and the one-time price for good when offered).
 * expires is the current end of a line being renewed. It says what is wrong instead of a price when it cannot be sold.
 */
export function TermPicker({ state, price, have, now, expires = 0 }: {
  state: TermState; price: Price | undefined; have: number; now: number; expires?: number;
}) {
  const { kind, setKind, months, setMonths, until, setUntil, term } = state;
  const forever = Boolean(price?.forever);
  // Another package without a price for good: back to one month.
  useEffect(() => { if (kind === "forever" && !forever) setKind("1"); }, [kind, forever, setKind]);
  const kinds: Array<[Kind, string]> = [["1", "1"], ["3", "3"], ["6", "6"], ["12", "12"], ["other", R.termOther], ["until", R.termUntil], ...(forever ? [["forever", R.termForever] as [Kind, string]] : [])];
  const quote = price && term ? termPrice(price, term, now, expires) : null;
  const base = expires > now ? expires : now;
  let status: { text: string; bad: boolean };
  if (!price) status = { text: R.errors["that package is not for sale to this reseller"] ?? R.failed, bad: true };
  else if (!quote) status = { text: kind === "until" ? fmt(R.untilBad, { date: day(base) }) : R.monthsBad, bad: true };
  else if (quote.cost > have) status = { text: fmt(R.notEnough, { credits: credits(quote.cost), have }), bad: true };
  else {
    const ends = quote.ends ? fmt(R.endsOn, { date: day(quote.ends) }) : `${R.endsNever} ${R.foreverOnce}`;
    status = { text: `${fmt(R.cost, { credits: credits(quote.cost), left: have - quote.cost })} ${ends}`, bad: false };
  }
  const extra = price && quote && kind !== "forever" ? upgradePrice(price.was, price.credits, now, expires) : 0;
  return (
    <div className="flex flex-col gap-3">
      <div className="flex flex-col gap-2">
        <span className="text-sm font-medium">{R.term}</span>
        <Choice<Kind> aria-label={R.term} value={kind} onChange={setKind} isDetached className="flex flex-wrap justify-start gap-2">
          {kinds.map(([id, text]) => <ToggleButton key={id} id={id} className={option(kind === id)}>{text}</ToggleButton>)}
        </Choice>
      </div>
      {kind === "other" ? <Field label={R.monthsCount} value={months} onChange={setMonths} help={R.monthsCountHelp} mode="numeric" autoFocus testId="term-months" /> : null}
      {kind === "until" ? <Field label={R.untilDate} value={until} onChange={setUntil} help={R.untilHelp} type="date" testId="term-until" /> : null}
      <p className={`text-sm ${status.bad ? "text-[var(--danger)]" : ""}`} role="status" data-testid="term-status">{status.text}</p>
      {extra > 0 ? <p className="text-xs text-[var(--muted)]">{fmt(R.upgradeNote, { credits: credits(extra) })}</p> : null}
    </div>
  );
}

/** Whether the picked term can be paid: a price, a valid term and enough credits. */
export function termOk(state: TermState, price: Price | undefined, have: number, now: number, expires = 0): boolean {
  const q = price && state.term ? termPrice(price, state.term, now, expires) : null;
  return Boolean(q && q.cost <= have);
}

