import { useCallback, useState } from "react";
import { Alert, Button, Chip, Label, ListBox, Select, toast, useOverlayState } from "@heroui/react";
import { ArrowDown, ArrowUp, Check, ChevronDown, CopyPlus, Pencil, Plus, RotateCcw, Tags, Trash2 } from "lucide-react";
import { blankPlan, duplicatePlan, money, move, same, type LandingApi } from "../../core/agent/landing";
import { orderTotal, type Plan, type PlanPeriod } from "../../core/landing/types";
import { RowMenu } from "../../components/RowMenu";
import { EmptyView, ErrorView, LoadingView, problemOf } from "../../components/StateViews";
import { SwitchField, WhyDisabled } from "../../components/SwitchField";
import { fmt } from "../../i18n/es";
import { Confirm, NumberText, StringList, T, Text, errorText, useLeaveGuard, useLoad } from "./common";
import { SaveBar } from "./ContentView";

const P = T.plans;
const PERIODS: PlanPeriod[] = ["month", "year", "once"];

/** The price line of a plan, as the site shows it. */
function priceText(p: Plan, currency: string): string {
  return p.price > 0 ? `${money(p.price, currency)} ${P.per[p.period]}` : P.quote;
}

/** A plan as the site draws it: what the operator is about to publish. */
export function PlanPreview({ plan, currency, discount }: { plan: Plan; currency: string; discount: number }) {
  const yearly = plan.period === "month" && plan.price > 0 && discount > 0 ? orderTotal({ ...plan, setup: 0 }, true, discount) : 0;
  return (
    <div className={`relative flex min-w-0 flex-col gap-3 rounded-2xl border p-5 ${plan.highlighted ? "border-[var(--accent)] shadow-[0_0_0_1px_var(--accent),0_16px_40px_-24px_var(--accent)]" : "border-[var(--border)]"} ${plan.active ? "" : "opacity-60"}`}
      data-testid="landing-plan-preview">
      {plan.highlighted ? <span className="absolute -top-3 left-5 rounded-full bg-[var(--accent)] px-3 py-0.5 text-xs font-semibold text-[var(--accent-foreground)]">{P.recommended}</span> : null}
      <span className="text-xs font-semibold uppercase tracking-wider text-[var(--muted)]">{plan.category || "—"}</span>
      <div className="min-w-0">
        <p className="break-words font-heading text-xl font-bold">{plan.name || P.untitled}</p>
        {plan.tagline ? <p className="break-words text-sm text-[var(--muted)]">{plan.tagline}</p> : null}
      </div>
      <div className="min-w-0">
        {plan.price > 0 ? (
          <p className="flex flex-wrap items-baseline gap-x-1.5"><span className="text-3xl font-black tabular-nums">{money(plan.price, currency)}</span><span className="text-sm text-[var(--muted)]">{P.per[plan.period]}</span></p>
        ) : <p className="text-3xl font-black">{P.quote}</p>}
        {plan.setup > 0 ? <p className="text-xs text-[var(--muted)]">{fmt(P.plusSetup, { amount: money(plan.setup, currency) })}</p> : null}
        {yearly ? <p className="text-xs text-[var(--success)]">{fmt(P.yearly, { amount: money(yearly, currency), pct: discount })}</p> : null}
      </div>
      <ul className="flex flex-col gap-1.5 text-sm">
        {plan.features.filter(Boolean).map((f, i) => (
          <li key={i} className="flex min-w-0 items-start gap-2"><Check size={16} aria-hidden className="mt-0.5 shrink-0 text-[var(--accent)]" /><span className="min-w-0 break-words">{f}</span></li>
        ))}
      </ul>
      <span className={`mt-auto rounded-xl px-4 py-2 text-center text-sm font-semibold ${plan.highlighted ? "bg-[var(--accent)] text-[var(--accent-foreground)]" : "bg-[var(--surface-secondary)]"}`}>{plan.cta || "—"}</span>
    </div>
  );
}

function PlanForm({ plan, set }: { plan: Plan; set: (p: Plan) => void }) {
  return (
    <div className="flex min-w-0 flex-col gap-4">
      <div className="grid min-w-0 gap-4 md:grid-cols-2">
        <Text label={P.name} value={plan.name} onChange={(name) => set({ ...plan, name })} invalid={!plan.name.trim()} testId="landing-plan-name" />
        <Text label={P.category} value={plan.category} onChange={(category) => set({ ...plan, category })} help={P.categoryHelp} />
      </div>
      <Text label={P.tagline} value={plan.tagline} onChange={(tagline) => set({ ...plan, tagline })} />
      <div className="grid min-w-0 gap-4 md:grid-cols-3">
        <NumberText label={P.price} value={plan.price} onChange={(price) => set({ ...plan, price })} decimals help={P.priceHelp} testId="landing-plan-price" />
        <Select selectedKey={plan.period} onSelectionChange={(k) => k != null && set({ ...plan, period: String(k) as PlanPeriod })} aria-label={P.period} className="min-w-0">
          <Label>{P.period}</Label>
          <Select.Trigger><Select.Value /><Select.Indicator /></Select.Trigger>
          <Select.Popover>
            <ListBox>
              {PERIODS.map((p) => <ListBox.Item key={p} id={p} textValue={P.periods[p]}>{P.periods[p]}<ListBox.ItemIndicator /></ListBox.Item>)}
            </ListBox>
          </Select.Popover>
        </Select>
        <NumberText label={P.setup} value={plan.setup} onChange={(setup) => set({ ...plan, setup })} decimals help={P.setupHelp} />
      </div>
      <StringList label={P.features} items={plan.features} onChange={(features) => set({ ...plan, features })} addLabel={P.addFeature} itemLabel={P.feature} />
      <div className="grid min-w-0 gap-4 md:grid-cols-2">
        <Text label={P.cta} value={plan.cta} onChange={(cta) => set({ ...plan, cta })} />
        <Text label={P.payLink} value={plan.payLink} onChange={(payLink) => set({ ...plan, payLink: payLink.trim() })} help={P.payLinkHelp} mode="url" placeholder="https://" />
      </div>
      <SwitchField label={P.highlighted} help={P.highlightedHelp} isSelected={plan.highlighted} onChange={(highlighted) => set({ ...plan, highlighted })} />
      <SwitchField label={P.active} help={P.activeHelp} isSelected={plan.active} onChange={(active) => set({ ...plan, active })} />
      <p className="break-all text-xs text-[var(--muted)]">{fmt(P.id, { id: plan.id })}</p>
    </div>
  );
}

/** The plans of the site: one list, saved at once, each with a live preview. */
export function PlansView({ api }: { api: LandingApi }) {
  const { data, error, reload } = useLoad(useCallback(() => api.plans(), [api]));
  const content = useLoad(useCallback(() => api.content(), [api]));
  const [saved, setSaved] = useState<Plan[] | null>(null);
  const [draft, setDraft] = useState<Plan[] | null>(null);
  const [open, setOpen] = useState<string | null>(null);
  const [target, setTarget] = useState<number | null>(null);
  const [busy, setBusy] = useState(false);
  const del = useOverlayState();
  const reset = useOverlayState();
  const base = saved ?? data;
  const plans = draft ?? base;
  const dirty = Boolean(draft && base && !same(draft, base));
  useLeaveGuard(dirty);
  if (error && !data) return <ErrorView title={T.failed} problem={problemOf(error)} onRetry={reload} />;
  if (!plans) return <LoadingView label={T.loading} rows={4} />;

  const currency = content.data?.pricing.currency ?? "Q";
  const discount = content.data?.pricing.yearlyDiscount ?? 0;
  const unnamed = plans.some((p) => !p.name.trim());
  const change = (next: Plan[]) => setDraft(next);
  const add = () => {
    const p = blankPlan(plans, plans[plans.length - 1]?.category ?? "");
    change([...plans, p]);
    setOpen(p.id);
  };
  const save = async () => {
    setBusy(true);
    try {
      const next = await api.savePlans(plans);
      setSaved(next.length || !plans.length ? next : plans);
      setDraft(null);
      toast.success(T.saved);
    } catch (e) {
      toast.danger(T.failed, { description: errorText(e) });
    } finally {
      setBusy(false);
    }
  };
  const restore = async () => {
    try {
      await api.reset("plans");
      setSaved(await api.plans());
      setDraft(null);
      setOpen(null);
      toast.success(P.resetDone);
    } catch (e) {
      toast.danger(T.failed, { description: errorText(e) });
    }
  };

  return (
    <section className="flex min-w-0 flex-col gap-4">
      <SaveBar dirty={dirty} busy={busy} canSave={!unnamed} onSave={() => void save()} onDiscard={() => setDraft(null)}>
        <Button size="sm" variant="secondary" onPress={add} data-testid="landing-plan-add"><Plus size={15} aria-hidden /> {P.add}</Button>
        <Button size="sm" variant="ghost" onPress={reset.open} className="text-[var(--danger)]"><RotateCcw size={15} aria-hidden /> {P.reset}</Button>
      </SaveBar>
      {unnamed ? <WhyDisabled reason={P.noName} /> : null}
      <Alert status="warning">
        <Alert.Indicator />
        <Alert.Content><Alert.Description>{P.hint}</Alert.Description></Alert.Content>
      </Alert>
      {plans.length === 0 ? <EmptyView icon={Tags} title={P.empty} text={P.emptyHint} /> : null}
      <ul className="flex min-w-0 flex-col gap-3" data-testid="landing-plans">
        {plans.map((p, i) => {
          const isOpen = open === p.id;
          const label = p.name || P.untitled;
          return (
            <li key={p.id} className="min-w-0 rounded-2xl border border-[var(--border)] bg-[var(--surface)]" data-testid={`landing-plan-${p.id}`}>
              <div className="flex min-w-0 flex-wrap items-center gap-x-2 gap-y-1 px-3 py-2.5">
                <Button aria-expanded={isOpen} onPress={() => setOpen(isOpen ? null : p.id)}
                  className="plain flex min-w-0 flex-1 basis-48 items-center gap-2 rounded-xl px-1 py-1 text-left hover:bg-[var(--surface-secondary)]">
                  <ChevronDown size={16} aria-hidden className={`shrink-0 transition-transform ${isOpen ? "" : "-rotate-90"}`} />
                  <span className="flex min-w-0 flex-col">
                    <span className="truncate font-semibold">{label}</span>
                    <span className="truncate text-xs text-[var(--muted)]">{[p.category, priceText(p, currency)].filter(Boolean).join(" · ")}</span>
                  </span>
                </Button>
                {p.highlighted ? <Chip size="sm" variant="soft" color="accent">{P.highlightedChip}</Chip> : null}
                {!p.active ? <Chip size="sm" variant="soft" color="warning">{P.inactive}</Chip> : null}
                <span className="ml-auto flex items-center">
                  <Button isIconOnly size="sm" variant="ghost" aria-label={`${T.list.up}: ${label}`} isDisabled={i === 0} onPress={() => change(move(plans, i, -1))}><ArrowUp size={15} aria-hidden /></Button>
                  <Button isIconOnly size="sm" variant="ghost" aria-label={`${T.list.down}: ${label}`} isDisabled={i === plans.length - 1} onPress={() => change(move(plans, i, 1))}><ArrowDown size={15} aria-hidden /></Button>
                  <RowMenu label={fmt(P.menu, { name: label })} actions={[
                    { id: "edit", label: P.edit, icon: Pencil, onAction: () => setOpen(p.id) },
                    { id: "dup", label: P.duplicate, icon: CopyPlus, onAction: () => { const next = duplicatePlan(plans, i, P.copySuffix); change(next); setOpen(next[i + 1]?.id ?? null); } },
                    { id: "remove", label: P.remove, icon: Trash2, danger: true, onAction: () => { setTarget(i); del.open(); } },
                  ]} />
                </span>
              </div>
              {isOpen ? (
                <div className="grid min-w-0 gap-5 border-t border-[var(--border)] p-4 xl:grid-cols-[minmax(0,1fr)_18rem]">
                  <PlanForm plan={p} set={(np) => change(plans.map((x, j) => (j === i ? np : x)))} />
                  <div className="flex min-w-0 flex-col gap-2 xl:sticky xl:top-[calc(var(--sticky-top)+6rem)] xl:self-start">
                    <span className="text-xs font-semibold uppercase tracking-wider text-[var(--muted)]">{P.preview}</span>
                    <div className="pt-3"><PlanPreview plan={p} currency={currency} discount={discount} /></div>
                  </div>
                </div>
              ) : null}
            </li>
          );
        })}
      </ul>
      <Confirm state={del} danger title={fmt(P.removeTitle, { name: target !== null ? plans[target]?.name || P.untitled : "" })} body={P.removeText} action={P.remove}
        onConfirm={() => target !== null && change(plans.filter((_, j) => j !== target))} />
      <Confirm state={reset} danger title={P.resetTitle} body={P.resetText} action={P.reset} onConfirm={() => void restore()} />
    </section>
  );
}
