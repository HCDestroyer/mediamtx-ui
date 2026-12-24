import { useCallback, useEffect, useMemo, useState, type ReactNode } from "react";
import { Button, Chip, Input, Spinner, TextField, ToggleButton, toast, useOverlayState } from "@heroui/react";
import { buttonVariants } from "@heroui/styles";
import { Ban, Banknote, CircleCheck, CircleX, Download, ExternalLink, Eye, Hourglass, Receipt, ScanEye, Search, Trash2 } from "lucide-react";
import { OPEN_ORDER, fileSize, money, type LandingApi } from "../../core/agent/landing";
import type { Order, OrderStatus } from "../../core/landing/types";
import { Choice } from "../../components/Choice";
import { KpiCard } from "../../components/KpiCard";
import { ResponsiveOverlay } from "../../components/ResponsiveOverlay";
import { RowMenu } from "../../components/RowMenu";
import { StickyBar } from "../../components/StickyBar";
import { EmptyView, ErrorView, LoadingView, problemOf } from "../../components/StateViews";
import { fmt } from "../../i18n/es";
import { Confirm, T, Text, dateTime, errorText, useLoad } from "./common";
import { ContactLinks } from "./LeadsView";

const O = T.orders;
type Filter = "open" | "paid" | "rejected" | "cancelled" | "all";
const FILTERS: Filter[] = ["open", "paid", "rejected", "cancelled", "all"];
export const ORDER_COLOR = { pending: "warning", review: "accent", paid: "success", rejected: "danger", cancelled: "default" } as const;
const match = (o: Order, f: Filter) => (f === "all" ? true : f === "open" ? OPEN_ORDER.has(o.status) : o.status === f);
const total = (o: Order) => money(o.total, o.currency);
const planLine = (o: Order) => `${o.planName}${o.yearly ? ` · ${O.yearly.toLowerCase()}` : ""}`;

/** The customer's receipt, read with the session: an image shown in place, a PDF opened or downloaded. */
function ReceiptView({ api, order }: { api: LandingApi; order: Order }) {
  const [state, setState] = useState<{ url: string; type: string } | "loading" | "failed">("loading");
  useEffect(() => {
    let url = "";
    let live = true;
    api.receipt(order.id).then(
      (r) => { url = URL.createObjectURL(r.blob); if (live) setState({ url, type: r.type }); else URL.revokeObjectURL(url); },
      () => live && setState("failed"),
    );
    return () => { live = false; if (url) URL.revokeObjectURL(url); };
  }, [api, order.id, order.receipt?.at]);
  if (state === "loading") return <Spinner size="sm" aria-label={T.loading} />;
  if (state === "failed") return <p className="text-sm text-[var(--danger)]">{O.receiptFailed}</p>;
  const cls = `${buttonVariants({ variant: "secondary", size: "sm" })} inline-flex items-center gap-1.5`;
  const ext = state.type === "application/pdf" ? "pdf" : state.type.split("/")[1]?.replace("svg+xml", "svg") ?? "bin";
  return (
    <div className="flex min-w-0 flex-col gap-2" data-testid="landing-receipt">
      {state.type.startsWith("image/") ? (
        <a href={state.url} target="_blank" rel="noreferrer" className="block min-w-0">
          <img src={state.url} alt={O.receipt} className="max-h-96 max-w-full rounded-xl border border-[var(--border)] bg-white object-contain" />
        </a>
      ) : null}
      <div className="flex flex-wrap gap-2">
        {state.type === "application/pdf" ? <a className={cls} href={state.url} target="_blank" rel="noreferrer"><ExternalLink size={15} aria-hidden /> {O.receiptOpen}</a> : null}
        <a className={cls} href={state.url} download={`comprobante-${order.ref}.${ext}`}><Download size={15} aria-hidden /> {O.receiptDownload}</a>
      </div>
    </div>
  );
}

function Pair({ label, children }: { label: string; children: ReactNode }) {
  return (
    <div className="flex min-w-0 flex-col gap-0.5">
      <span className="text-xs font-medium uppercase tracking-wider text-[var(--muted)]">{label}</span>
      <div className="min-w-0 break-words text-sm">{children}</div>
    </div>
  );
}

function OrderDetail({ api, order, brand, state, onChanged, onAsk, onRemove }: {
  api: LandingApi; order: Order; brand: string; state: ReturnType<typeof useOverlayState>; onChanged: (o: Order) => void;
  onAsk: (o: Order, status: "rejected" | "cancelled", note: string) => void; onRemove: () => void;
}) {
  const [note, setNote] = useState(order.note);
  const [busy, setBusy] = useState<string | null>(null);
  const apply = async (status: OrderStatus) => {
    setBusy(status);
    try {
      const saved = await api.saveOrder(order.id, { status, note });
      toast.success(status === order.status ? T.saved : fmt(O.changed, { status: O.status[status] }));
      onChanged(saved ?? { ...order, status, note });
    } catch (e) {
      toast.danger(T.failed, { description: errorText(e) });
    } finally {
      setBusy(null);
    }
  };
  const c = order.customer;
  return (
    <ResponsiveOverlay state={state} size="lg" title={fmt(O.detail, { ref: order.ref })} cancel={T.close}
      footer={order.status !== "paid" ? (
        <Button variant="primary" isPending={busy === "paid"} isDisabled={busy !== null} onPress={() => void apply("paid")} data-testid="landing-order-paid">
          <CircleCheck size={16} aria-hidden /> {O.markPaid}
        </Button>
      ) : null}>
      <div className="flex min-w-0 flex-col gap-5" data-testid="landing-order-detail">
        <div className="flex min-w-0 flex-wrap items-center gap-2">
          <Chip variant="soft" color={ORDER_COLOR[order.status]}>{O.status[order.status]}</Chip>
          <span className="text-2xl font-black tabular-nums">{total(order)}</span>
          <span className="text-sm text-[var(--muted)]">{planLine(order)}</span>
        </div>
        <div className="grid min-w-0 gap-4 sm:grid-cols-2">
          <Pair label={O.customer}>
            <span className="block font-semibold">{c.name}</span>
            {c.company ? <span className="block text-[var(--muted)]">{c.company}</span> : null}
            {c.email ? <span className="block break-all">{c.email}</span> : null}
            {c.phone ? <span className="block tabular-nums">{c.phone}</span> : null}
          </Pair>
          <div className="grid min-w-0 gap-3">
            <Pair label={O.method}>{O.methods[order.method]}</Pair>
            <Pair label={O.created}>{dateTime(order.created)}</Pair>
          </div>
        </div>
        <ContactLinks email={c.email} phone={c.phone} waText={`${brand} · ${order.ref}`} />
        {order.message ? <Pair label={O.message}><p className="whitespace-pre-wrap">{order.message}</p></Pair> : null}
        <Pair label={O.receipt}>
          {order.receipt ? (
            <div className="flex min-w-0 flex-col gap-2">
              <span className="text-xs text-[var(--muted)]">{fmt(O.receiptAt, { date: dateTime(order.receipt.at), size: fileSize(order.receipt.size) })}</span>
              <ReceiptView api={api} order={order} />
            </div>
          ) : <span className="text-[var(--muted)]">{O.noReceipt}</span>}
        </Pair>
        <Pair label={O.history}>
          <ol className="flex flex-col gap-2 border-l border-[var(--border)] pl-4" data-testid="landing-order-history">
            {order.history.map((h, i) => (
              <li key={i} className="relative">
                <span aria-hidden className={`absolute -left-[21px] top-1.5 size-2.5 rounded-full ${h.status === "paid" ? "bg-[var(--success)]" : h.status === "rejected" ? "bg-[var(--danger)]" : "bg-[var(--accent)]"}`} />
                <span className="font-medium">{O.status[h.status]}</span>
                <span className="text-[var(--muted)]"> · {dateTime(h.at)} · {fmt(O.by, { who: h.by })}</span>
              </li>
            ))}
          </ol>
        </Pair>
        <div className="flex min-w-0 flex-col gap-2">
          <Text label={O.note} value={note} onChange={setNote} help={O.noteHelp} rows={3} testId="landing-order-note" />
          <div className="flex flex-wrap gap-2">
            <Button size="sm" variant="secondary" isDisabled={note === order.note || busy !== null} isPending={busy === order.status} onPress={() => void apply(order.status)}>{O.saveNote}</Button>
            {order.status !== "rejected" ? (
              <Button size="sm" variant="ghost" className="text-[var(--danger)]" isDisabled={busy !== null} onPress={() => onAsk(order, "rejected", note)}><CircleX size={15} aria-hidden /> {O.reject}</Button>
            ) : null}
            {order.status !== "cancelled" ? (
              <Button size="sm" variant="ghost" isDisabled={busy !== null} onPress={() => onAsk(order, "cancelled", note)}><Ban size={15} aria-hidden /> {O.cancel}</Button>
            ) : null}
            <Button size="sm" variant="ghost" className="ml-auto text-[var(--danger)]" onPress={() => { state.close(); onRemove(); }}><Trash2 size={15} aria-hidden /> {O.remove}</Button>
          </div>
          {order.status !== "paid" ? <p className="text-xs text-[var(--muted)]">{O.nextStep}</p> : null}
        </div>
      </div>
    </ResponsiveOverlay>
  );
}

/** Orders made on the site: what needs a look first, the receipt, and marking the payment. */
export function OrdersView({ api }: { api: LandingApi }) {
  const { data, error, reload } = useLoad(useCallback(() => api.orders(), [api]));
  const content = useLoad(useCallback(() => api.content(), [api]));
  const [filter, setFilter] = useState<Filter>("open");
  const [query, setQuery] = useState("");
  const [current, setCurrent] = useState<Order | null>(null);
  const [ask, setAsk] = useState<{ order: Order; status: "rejected" | "cancelled"; note: string } | null>(null);
  const [target, setTarget] = useState<Order | null>(null);
  const detail = useOverlayState();
  const confirm = useOverlayState();
  const del = useOverlayState();
  const orders = useMemo(() => [...(data ?? [])].sort((a, b) => Number(b.status === "review") - Number(a.status === "review") || b.created - a.created), [data]);
  const q = query.trim().toLowerCase();
  const rows = orders.filter((o) => match(o, filter) && (!q || [o.ref, o.customer.name, o.customer.company, o.customer.email, o.planName].some((s) => s.toLowerCase().includes(q))));
  const monthStart = new Date(new Date().getFullYear(), new Date().getMonth(), 1).getTime() / 1000;
  const paidMonth = orders.filter((o) => o.status === "paid" && o.updated >= monthStart);
  const currency = content.data?.pricing.currency ?? orders[0]?.currency ?? "Q";
  const brand = content.data?.brand.name ?? "Nodo";
  const open = (o: Order) => { setCurrent(o); detail.open(); };
  const decide = async () => {
    if (!ask) return;
    try {
      const saved = await api.saveOrder(ask.order.id, { status: ask.status, note: ask.note });
      toast.success(fmt(O.changed, { status: O.status[ask.status] }));
      if (current?.id === ask.order.id) setCurrent(saved ?? { ...ask.order, status: ask.status, note: ask.note });
      reload();
    } catch (e) {
      toast.danger(T.failed, { description: errorText(e) });
    }
  };
  const remove = async () => {
    if (!target) return;
    try {
      await api.removeOrder(target.id);
      toast.success(O.removed);
      reload();
    } catch (e) {
      toast.danger(T.failed, { description: errorText(e) });
    }
  };
  if (error && !data) return <ErrorView title={T.failed} problem={problemOf(error)} onRetry={reload} />;
  return (
    <section className="flex min-w-0 flex-col gap-4">
      <div className="grid min-w-0 grid-cols-2 gap-3 xl:grid-cols-4" data-testid="landing-orders-kpi">
        <KpiCard icon={<ScanEye size={16} aria-hidden />} label={O.kpi.review} value={String(orders.filter((o) => o.status === "review").length)} />
        <KpiCard icon={<Hourglass size={16} aria-hidden />} label={O.kpi.pending} value={String(orders.filter((o) => o.status === "pending").length)} />
        <KpiCard icon={<CircleCheck size={16} aria-hidden />} label={O.kpi.paid} value={String(paidMonth.length)} />
        <KpiCard icon={<Banknote size={16} aria-hidden />} label={O.kpi.income} value={money(paidMonth.reduce((a, o) => a + o.total, 0), currency)} />
      </div>
      <StickyBar label={O.search}>
        <Choice<Filter> aria-label={O.search} value={filter} onChange={setFilter} isDetached className="flex flex-wrap justify-start gap-1">
          {FILTERS.map((f) => (
            <ToggleButton key={f} id={f} data-testid={`landing-orders-${f}`}
              className={`plain flex items-center gap-1.5 rounded-lg px-3 py-1.5 text-sm ${filter === f ? "bg-[var(--accent-soft)] font-semibold text-[var(--accent-soft-foreground)]" : "text-[var(--muted)] hover:text-[var(--foreground)]"}`}>
              {O.filters[f]}<span className="tabular-nums opacity-70">{orders.filter((o) => match(o, f)).length}</span>
            </ToggleButton>
          ))}
        </Choice>
        <TextField value={query} onChange={setQuery} aria-label={O.search} className="min-w-0">
          <div className="relative">
            <Search size={16} aria-hidden className="pointer-events-none absolute left-3 top-1/2 -translate-y-1/2 text-[var(--muted)]" />
            <Input fullWidth placeholder={O.search} className="pl-9" data-testid="landing-orders-search" />
          </div>
        </TextField>
      </StickyBar>
      {!data ? <LoadingView label={T.loading} rows={4} /> : null}
      {data && orders.length === 0 ? <EmptyView icon={Receipt} title={O.empty} text={O.emptyHint} /> : null}
      {orders.length > 0 && rows.length === 0 ? <EmptyView title={O.emptyFilter} /> : null}
      {rows.length > 0 ? (
        <ul className="flex min-w-0 flex-col divide-y divide-[var(--border)] rounded-2xl border border-[var(--border)]" data-testid="landing-orders">
          {rows.map((o) => (
            <li key={o.id} className="flex min-w-0 flex-wrap items-center gap-x-3 gap-y-1.5 px-3 py-3 md:flex-nowrap" data-testid={`landing-order-${o.id}`}>
              <div className="flex min-w-0 flex-1 basis-56 flex-col">
                <Button className="plain flex max-w-full items-center gap-2 text-left hover:underline" onPress={() => open(o)}>
                  <span className="font-mono text-sm font-semibold">{o.ref}</span>
                  <span className="truncate font-semibold">{o.customer.company || o.customer.name}</span>
                </Button>
                <span className="break-words text-xs text-[var(--muted)]">{planLine(o)} · {O.methods[o.method]}</span>
                <span className="break-all text-xs text-[var(--muted)]">{o.customer.email}</span>
              </div>
              <div className="flex shrink-0 flex-wrap items-center gap-2">
                {o.receipt ? <Receipt size={15} aria-label={O.receipt} className="text-[var(--muted)]" /> : null}
                <span className="font-semibold tabular-nums">{total(o)}</span>
                <span className="text-xs tabular-nums text-[var(--muted)]">{dateTime(o.created)}</span>
                <Chip size="sm" variant="soft" color={ORDER_COLOR[o.status]}>{O.status[o.status]}</Chip>
                <RowMenu label={fmt(O.menu, { ref: o.ref })} actions={[
                  { id: "open", label: T.leads.open, icon: Eye, onAction: () => open(o) },
                  o.status !== "paid" && { id: "paid", label: O.markPaid, icon: CircleCheck, onAction: () => void api.saveOrder(o.id, { status: "paid", note: o.note }).then(() => { toast.success(fmt(O.changed, { status: O.status.paid })); reload(); }, (e) => toast.danger(T.failed, { description: errorText(e) })) },
                  { id: "remove", label: O.remove, icon: Trash2, danger: true, onAction: () => { setTarget(o); del.open(); } },
                ]} />
              </div>
            </li>
          ))}
        </ul>
      ) : null}
      {detail.isOpen && current ? (
        <OrderDetail key={`${current.id}:${current.status}`} api={api} order={current} brand={brand} state={detail}
          onChanged={(o) => { setCurrent(o); reload(); }}
          onAsk={(order, status, note) => { setAsk({ order, status, note }); confirm.open(); }}
          onRemove={() => { setTarget(current); del.open(); }} />
      ) : null}
      <Confirm state={confirm} danger={ask?.status === "rejected"}
        title={fmt(ask?.status === "rejected" ? O.rejectTitle : O.cancelTitle, { ref: ask?.order.ref ?? "" })}
        body={ask?.status === "rejected" ? O.rejectText : O.cancelText} action={ask?.status === "rejected" ? O.reject : O.cancel} onConfirm={() => void decide()} />
      <Confirm state={del} danger title={fmt(O.removeTitle, { ref: target?.ref ?? "" })} body={O.removeText} action={O.remove} onConfirm={() => void remove()} />
    </section>
  );
}
