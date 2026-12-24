import { useCallback, useMemo, useState, type ReactNode } from "react";
import { Button, Chip, Input, TextField, ToggleButton, toast, useOverlayState } from "@heroui/react";
import { buttonVariants } from "@heroui/styles";
import { Download, Eye, Inbox, Mail, MessageCircle, Phone, Search, Trash2, UserCheck } from "lucide-react";
import { LEAD_STATUSES, downloadText, leadsCsv, telLink, whatsappLink, type LandingApi } from "../../core/agent/landing";
import type { Lead, LeadStatus } from "../../core/landing/types";
import { Choice } from "../../components/Choice";
import { ResponsiveOverlay } from "../../components/ResponsiveOverlay";
import { RowMenu } from "../../components/RowMenu";
import { StickyBar } from "../../components/StickyBar";
import { EmptyView, ErrorView, LoadingView, problemOf } from "../../components/StateViews";
import { fmt } from "../../i18n/es";
import { Confirm, T, Text, dateTime, errorText, useLoad } from "./common";

const L = T.leads;
type Filter = LeadStatus | "all";
const FILTERS: Filter[] = ["new", "contacted", "closed", "all"];
export const LEAD_COLOR = { new: "accent", contacted: "warning", closed: "default" } as const;

/** Mail, call and WhatsApp buttons for a person; only the ones its data allows. */
export function ContactLinks({ email, phone, waText }: { email: string; phone: string; waText: string }) {
  const cls = `${buttonVariants({ variant: "secondary", size: "sm" })} inline-flex items-center gap-1.5`;
  const tel = telLink(phone);
  const wa = whatsappLink(phone, waText);
  return (
    <div className="flex flex-wrap gap-2">
      {email ? <a className={cls} href={`mailto:${email}`}><Mail size={15} aria-hidden /> {L.email}</a> : null}
      {tel ? <a className={cls} href={tel}><Phone size={15} aria-hidden /> {L.call}</a> : null}
      {wa ? <a className={cls} href={wa} target="_blank" rel="noreferrer"><MessageCircle size={15} aria-hidden /> {L.whatsapp}</a> : null}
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

function LeadDetail({ api, lead, brand, state, onSaved, onRemove }: {
  api: LandingApi; lead: Lead; brand: string; state: ReturnType<typeof useOverlayState>; onSaved: () => void; onRemove: () => void;
}) {
  const [status, setStatus] = useState<LeadStatus>(lead.status);
  const [note, setNote] = useState(lead.note);
  const [busy, setBusy] = useState(false);
  const save = async () => {
    setBusy(true);
    try {
      await api.saveLead(lead.id, { status, note });
      toast.success(T.saved);
      onSaved();
      state.close();
    } catch (e) {
      toast.danger(T.failed, { description: errorText(e) });
    } finally {
      setBusy(false);
    }
  };
  return (
    <ResponsiveOverlay state={state} title={fmt(L.detail, { name: lead.name || lead.email })}
      footer={<Button variant="primary" isPending={busy} isDisabled={status === lead.status && note === lead.note} onPress={() => void save()} data-testid="landing-lead-save">{T.save}</Button>}>
      <div className="flex min-w-0 flex-col gap-4" data-testid="landing-lead-detail">
        <div className="flex min-w-0 flex-col gap-1">
          <span className="break-words text-lg font-semibold">{lead.name}</span>
          {lead.company ? <span className="break-words text-sm text-[var(--muted)]">{lead.company}</span> : null}
          {lead.email ? <span className="break-all text-sm">{lead.email}</span> : null}
          {lead.phone ? <span className="text-sm tabular-nums">{lead.phone}</span> : null}
        </div>
        <ContactLinks email={lead.email} phone={lead.phone} waText={fmt(L.whatsappText, { name: lead.name.split(" ")[0] ?? "", brand })} />
        <div className="grid min-w-0 gap-3 sm:grid-cols-2">
          <Pair label={L.received}>{dateTime(lead.created)}</Pair>
          {lead.interest ? <Pair label={L.interest}>{lead.interest}</Pair> : null}
        </div>
        <Pair label={L.message}><p className="whitespace-pre-wrap">{lead.message || L.noMessage}</p></Pair>
        <div className="flex min-w-0 flex-col gap-1.5">
          <span className="text-sm font-medium">{L.setStatus}</span>
          <Choice<LeadStatus> aria-label={L.setStatus} value={status} onChange={setStatus} isDetached className="flex flex-wrap justify-start gap-1 rounded-xl border border-[var(--border)] p-1">
            {LEAD_STATUSES.map((s) => (
              <ToggleButton key={s} id={s} className={`plain rounded-lg px-3 py-1.5 text-sm ${status === s ? "bg-[var(--accent-soft)] font-semibold text-[var(--accent-soft-foreground)]" : "text-[var(--muted)] hover:text-[var(--foreground)]"}`}>
                {L.status[s]}
              </ToggleButton>
            ))}
          </Choice>
        </div>
        <Text label={L.note} value={note} onChange={setNote} help={L.noteHelp} rows={3} testId="landing-lead-note" />
        <div><Button variant="ghost" size="sm" className="text-[var(--danger)]" onPress={() => { state.close(); onRemove(); }}><Trash2 size={15} aria-hidden /> {L.remove}</Button></div>
      </div>
    </ResponsiveOverlay>
  );
}

/** The requests of the site's contact form: filter, read, answer, keep a note, export. */
export function LeadsView({ api }: { api: LandingApi }) {
  const { data, error, reload } = useLoad(useCallback(() => api.leads(), [api]));
  const content = useLoad(useCallback(() => api.content(), [api]));
  const [filter, setFilter] = useState<Filter>("new");
  const [query, setQuery] = useState("");
  const [current, setCurrent] = useState<Lead | null>(null);
  const [target, setTarget] = useState<Lead | null>(null);
  const detail = useOverlayState();
  const del = useOverlayState();
  const leads = useMemo(() => [...(data ?? [])].sort((a, b) => b.created - a.created), [data]);
  const count = (f: Filter) => (f === "all" ? leads.length : leads.filter((l) => l.status === f).length);
  const q = query.trim().toLowerCase();
  const rows = leads.filter((l) => (filter === "all" || l.status === filter)
    && (!q || [l.name, l.company, l.email, l.phone, l.interest].some((s) => s.toLowerCase().includes(q))));
  const brand = content.data?.brand.name ?? "Nodo";
  const open = (l: Lead) => { setCurrent(l); detail.open(); };
  const setStatus = async (l: Lead, status: LeadStatus) => {
    try {
      await api.saveLead(l.id, { status, note: l.note });
      toast.success(T.saved);
      reload();
    } catch (e) {
      toast.danger(T.failed, { description: errorText(e) });
    }
  };
  const remove = async () => {
    if (!target) return;
    try {
      await api.removeLead(target.id);
      toast.success(L.removed);
      reload();
    } catch (e) {
      toast.danger(T.failed, { description: errorText(e) });
    }
  };
  const exportCsv = () => downloadText(leadsCsv(rows, (s) => L.status[s]), `solicitudes-${new Date().toISOString().slice(0, 10)}.csv`);
  if (error && !data) return <ErrorView title={T.failed} problem={problemOf(error)} onRetry={reload} />;
  return (
    <section className="flex min-w-0 flex-col gap-4">
      <StickyBar label={L.search}>
        <div className="flex min-w-0 flex-wrap items-center gap-2">
          <Choice<Filter> aria-label={L.setStatus} value={filter} onChange={setFilter} isDetached className="flex flex-wrap justify-start gap-1">
            {FILTERS.map((f) => (
              <ToggleButton key={f} id={f} data-testid={`landing-leads-${f}`}
                className={`plain flex items-center gap-1.5 rounded-lg px-3 py-1.5 text-sm ${filter === f ? "bg-[var(--accent-soft)] font-semibold text-[var(--accent-soft-foreground)]" : "text-[var(--muted)] hover:text-[var(--foreground)]"}`}>
                {L.filters[f]}<span className="tabular-nums opacity-70">{count(f)}</span>
              </ToggleButton>
            ))}
          </Choice>
          <Button size="sm" variant="secondary" className="ml-auto" isDisabled={!rows.length} onPress={exportCsv}><Download size={15} aria-hidden /> {L.export}</Button>
        </div>
        <TextField value={query} onChange={setQuery} aria-label={L.search} className="min-w-0">
          <div className="relative">
            <Search size={16} aria-hidden className="pointer-events-none absolute left-3 top-1/2 -translate-y-1/2 text-[var(--muted)]" />
            <Input fullWidth placeholder={L.search} className="pl-9" data-testid="landing-leads-search" />
          </div>
        </TextField>
      </StickyBar>
      {!data ? <LoadingView label={T.loading} rows={4} /> : null}
      {data && leads.length === 0 ? <EmptyView icon={Inbox} title={L.empty} text={L.emptyHint} /> : null}
      {leads.length > 0 && rows.length === 0 ? <EmptyView title={L.emptyFilter} /> : null}
      {rows.length > 0 ? (
        <ul className="flex min-w-0 flex-col divide-y divide-[var(--border)] rounded-2xl border border-[var(--border)]" data-testid="landing-leads">
          {rows.map((l) => (
            <li key={l.id} className="flex min-w-0 flex-wrap items-start gap-x-3 gap-y-1.5 px-3 py-3 md:flex-nowrap md:items-center" data-testid={`landing-lead-${l.id}`}>
              <div className="flex min-w-0 flex-1 basis-56 flex-col">
                <Button className="plain block max-w-full truncate text-left font-semibold hover:underline" onPress={() => open(l)}>{l.name || l.email}</Button>
                <span className="break-words text-xs text-[var(--muted)]">{[l.company, l.interest].filter(Boolean).join(" · ")}</span>
                <span className="break-all text-xs text-[var(--muted)]">{[l.email, l.phone].filter(Boolean).join(" · ")}</span>
              </div>
              <p className="line-clamp-2 min-w-0 flex-1 basis-56 break-words text-sm text-[var(--muted)]">{l.message}</p>
              <div className="flex shrink-0 items-center gap-2">
                <span className="text-xs tabular-nums text-[var(--muted)]">{dateTime(l.created)}</span>
                <Chip size="sm" variant="soft" color={LEAD_COLOR[l.status]}>{L.status[l.status]}</Chip>
                <RowMenu label={fmt(L.menu, { name: l.name || l.email })} actions={[
                  { id: "open", label: L.open, icon: Eye, onAction: () => open(l) },
                  l.status === "new" && { id: "contacted", label: L.markContacted, icon: UserCheck, onAction: () => void setStatus(l, "contacted") },
                  { id: "remove", label: L.remove, icon: Trash2, danger: true, onAction: () => { setTarget(l); del.open(); } },
                ]} />
              </div>
            </li>
          ))}
        </ul>
      ) : null}
      {detail.isOpen && current ? (
        <LeadDetail key={current.id} api={api} lead={current} brand={brand} state={detail} onSaved={reload} onRemove={() => { setTarget(current); del.open(); }} />
      ) : null}
      <Confirm state={del} danger title={fmt(L.removeTitle, { name: target?.name || target?.email || "" })} body={L.removeText} action={L.remove} onConfirm={() => void remove()} />
    </section>
  );
}
