import { useCallback, useState } from "react";
import { Alert, Button, Card, Chip, Label, ToggleButton, toast, useOverlayState } from "@heroui/react";
import { Antenna, ExternalLink, Link2, Pencil, Plus, Power, QrCode, Trash2, TriangleAlert } from "lucide-react";
import { Choice } from "../../components/Choice";
import { QrImage } from "../../components/QrImage";
import { ResponsiveOverlay } from "../../components/ResponsiveOverlay";
import { RowMenu } from "../../components/RowMenu";
import { EmptyView, ErrorView, LoadingView, problemOf } from "../../components/StateViews";
import type { AgentClient } from "../../core/agent/api";
import { BONDED_DELAYS, bondedUrl, freePort, newReception, newWord, receptions, senderUrl, type Reception } from "../../core/agent/bonded";
import { rateText } from "../../core/agent/restream";
import type { AgentView, BondLink } from "../../core/agent/types";
import { fmt, t } from "../../i18n/es";
import { hrefFor } from "../../router";
import { Confirm, CopyRow, Field, useLoad } from "../radio/common";
import { TimeLine } from "./charts";
import { X, sayError } from "./common";

const B = t.bonded;

function LinkRow({ link, n }: { link: BondLink; n: number }) {
  return (
    <li className="flex flex-col gap-1.5" data-testid="bonded-link">
      <div className="flex flex-wrap items-baseline justify-between gap-x-3 text-sm">
        <span className="min-w-0 break-all"><span className="font-medium">{fmt(B.linkN, { n })}</span> <span className="text-xs text-[var(--muted)]">{link.remote.replace(/:\d+$/, "")}</span></span>
        <span className="tabular-nums">{link.active ? rateText(link.mbps * 1000) : B.idle}</span>
      </div>
      <div className="h-2 rounded bg-[var(--surface-secondary)]"><div className="h-2 rounded bg-[var(--accent-soft-foreground)] transition-[width]" style={{ width: `${link.active ? Math.max(1, link.share) : 0}%` }} /></div>
      <span className="text-xs tabular-nums text-[var(--muted)]">{fmt(B.share, { pct: Math.round(link.active ? link.share : 0) })}</span>
    </li>
  );
}

function Figure({ label, value, hint, bad }: { label: string; value: string; hint?: string; bad?: boolean }) {
  return (
    <div className="min-w-0">
      <p className="text-xs text-[var(--muted)]">{label}</p>
      <p className={`text-lg font-semibold tabular-nums ${bad ? "text-[var(--danger)]" : ""}`}>{value}</p>
      {hint ? <p className="text-xs text-[var(--muted)]">{hint}</p> : null}
    </div>
  );
}

function ReceptionCard({ r, client, reload, onEdit, onRemove, onGuide }: { r: Reception; client: AgentClient; reload: () => void; onEdit: () => void; onRemove: () => void; onGuide: () => void }) {
  const { service, status } = r.view;
  const on = service.enabled;
  const peer = r.peer;
  const links = peer?.links ?? [];
  const last = status.inputs[r.index]?.lastError ?? "";
  const error = on && !peer && !/\bEOF$/.test(last) ? last : ""; // a sender that left is not a problem of the server
  const refused = [...(r.link?.rejected ?? [])].sort((a, b) => b.last - a.last)[0];
  const recent = refused && Date.now() / 1000 - refused.last < 120 ? refused : null;
  const history = peer?.history ?? [];
  const lost = peer?.win60?.droppedPkts ?? 0;
  const toggle = async () => {
    try {
      await client.setEnabled(service.id, !on);
      reload();
    } catch (e) {
      sayError(e);
    }
  };
  return (
    <Card className="h-full" data-testid="bonded-card">
      <Card.Content className="flex h-full flex-col gap-5">
        <div className="flex items-start gap-2">
          <div className="min-w-0 flex-1">
            <h2 className="break-words text-base font-semibold">{service.name}</h2>
            <p className="text-sm text-[var(--muted)]">{fmt(B.port, { port: r.input.port })}</p>
          </div>
          <Chip size="sm" variant="soft" color={!on ? "default" : peer ? "success" : "warning"} data-testid="bonded-state">{!on ? B.off : peer ? B.receiving : B.waiting}</Chip>
          <RowMenu label={`${X.more}: ${service.name}`} actions={[
            { id: "edit", label: X.edit, icon: Pencil, onAction: onEdit },
            { id: "power", label: on ? B.turnOff : B.turnOn, icon: Power, onAction: () => void toggle() },
            { id: "service", label: B.service, icon: ExternalLink, onAction: () => { window.location.hash = hrefFor({ name: "services" }); } },
            { id: "remove", label: X.remove, icon: Trash2, danger: true, onAction: onRemove },
          ]} />
        </div>
        {peer ? (
          <>
            <div className="grid grid-cols-2 gap-4 sm:grid-cols-3">
              <Figure label={B.total} value={rateText(peer.mbps * 1000)} hint={fmt(B.lossHint, { pct: (peer.win60?.retransPct ?? 0).toLocaleString("es", { maximumFractionDigits: 1 }) })} />
              <Figure label={B.lost} value={String(lost)} hint={B.lostHint} bad={lost > 0} />
              <Figure label={B.delay} value={`${(peer.latencyMs ?? r.input.latency) / 1000} s`} hint={B.delayHint} />
            </div>
            <section className="flex flex-col gap-3">
              <h3 className="text-sm font-semibold">{B.links}</h3>
              <ul className="flex flex-col gap-3">{links.map((l, i) => <LinkRow key={l.remote} link={l} n={i + 1} />)}</ul>
              {links.filter((l) => l.active).length === 1 ? <p className="flex items-start gap-2 text-sm"><TriangleAlert size={16} aria-hidden className="mt-0.5 shrink-0 text-[var(--warning)]" /> {B.only}</p> : null}
            </section>
            {history.length > 5 ? (
              <figure className="min-w-0"><figcaption className="mb-2 text-sm font-medium">{B.history}</figcaption>
                <TimeLine name={B.history} gap={60} label={(x) => `${Math.round(x / 60)} min`} value={(v) => rateText(v * 1000)}
                  items={history.map((h, i) => ({ x: (i - history.length + 1) * 5, v: h.mbps, title: `${Math.round(((history.length - 1 - i) * 5) / 6) / 10} min` }))} /></figure>
            ) : null}
          </>
        ) : error ? <p className="break-words text-sm text-[var(--danger)]">{error}</p> : null}
        {recent ? <p className="flex items-start gap-2 text-sm"><TriangleAlert size={16} aria-hidden className="mt-0.5 shrink-0 text-[var(--warning)]" /> <span className="min-w-0 break-words">{fmt(B.rejected, { why: B.why[recent.reason] ?? recent.reason })}</span></p> : null}
        <div className="mt-auto flex flex-wrap gap-2">
          <Button variant={peer ? "secondary" : "primary"} onPress={onGuide} data-testid="bonded-how"><QrCode size={15} aria-hidden /> {B.how}</Button>
          <Button variant="secondary" onPress={() => { window.location.hash = hrefFor({ name: "restream", tab: "live" }); }}><Link2 size={15} aria-hidden /> {B.send}</Button>
        </div>
      </Card.Content>
    </Card>
  );
}

function ReceptionForm({ client, views, r, onClose, onSaved }: { client: AgentClient; views: AgentView[]; r: Reception | null; onClose: () => void; onSaved: (v: AgentView) => void }) {
  const F = B.form;
  const state = useOverlayState({ isOpen: true, onOpenChange: (open) => { if (!open) onClose(); } });
  const [name, setName] = useState(r?.view.service.name ?? "");
  const [port, setPort] = useState(String(r?.input.port ?? freePort(views)));
  const [latency, setLatency] = useState(r?.input.latency ?? 2000);
  const [tried, setTried] = useState(false);
  const [saving, setSaving] = useState(false);
  const n = Number(port);
  const others = receptions(views).filter((x) => x.view.service.id !== r?.view.service.id);
  const sameName = views.some((v) => v.service.id !== r?.view.service.id && v.service.name.trim().toLowerCase() === name.trim().toLowerCase());
  const problem = !name.trim() ? F.badName : sameName ? F.usedName : !Number.isInteger(n) || n < 1024 || n > 65535 ? F.badPort : others.some((x) => x.input.port === n) ? F.usedPort : "";
  const delays = [...new Set<number>([...BONDED_DELAYS, latency])].sort((a, b) => a - b);
  const save = async () => {
    setTried(true);
    if (problem) return;
    setSaving(true);
    try {
      let view: AgentView;
      if (r) {
        const inputs = r.view.service.inputs.map((x, i) => (i === r.index ? { ...x, url: bondedUrl({ ...r.input, port: n, latency }) } : x));
        view = await client.update({ ...r.view.service, name: name.trim(), inputs });
      } else {
        view = await client.create(newReception(name.trim(), { port: n, latency, streamid: newWord(10), passphrase: newWord(20) }));
      }
      toast.success(X.saved);
      onSaved(view);
      onClose();
    } catch (e) {
      sayError(e);
    } finally {
      setSaving(false);
    }
  };
  return (
    <ResponsiveOverlay state={state} title={r ? F.editTitle : F.addTitle} footer={<Button variant="primary" isPending={saving} onPress={() => void save()} data-testid="bonded-save">{X.save}</Button>}>
      <div className="flex flex-col gap-5" data-testid="bonded-form">
        {tried && problem ? <Alert status="danger"><Alert.Content><Alert.Description>{problem}</Alert.Description></Alert.Content></Alert> : null}
        <Field label={F.name} value={name} onChange={setName} placeholder={F.namePlaceholder} testId="bonded-name" />
        <Field label={F.port} value={port} onChange={setPort} mode="numeric" help={F.portHelp} testId="bonded-port" />
        <div className="flex flex-col gap-1.5">
          <Label>{F.delay}</Label>
          <Choice value={String(latency)} onChange={(v) => setLatency(Number(v))} aria-label={F.delay}>
            {delays.map((d) => <ToggleButton key={d} id={String(d)}>{F.delays[d] ?? `${d / 1000} s`}</ToggleButton>)}
          </Choice>
          <p className="text-xs text-[var(--muted)]">{F.delayHelp}</p>
        </div>
        {r ? null : <p className="text-sm text-[var(--muted)]">{F.keys}</p>}
      </div>
    </ResponsiveOverlay>
  );
}

function Guide({ r, host: known, onClose }: { r: Reception; host: string; onClose: () => void }) {
  const G = B.guide;
  const state = useOverlayState({ isOpen: true, onOpenChange: (open) => { if (!open) onClose(); } });
  const [host, setHost] = useState(known);
  const url = senderUrl(r.input, host.trim() || known);
  return (
    <ResponsiveOverlay state={state} size="lg" title={fmt(G.title, { name: r.view.service.name })} footer={null} cancel={X.back}>
      <div className="flex flex-col gap-5" data-testid="bonded-guide">
        <ol className="flex list-decimal flex-col gap-1.5 pl-5 text-sm">{G.steps.map((s) => <li key={s}>{s}</li>)}</ol>
        <Field label={G.host} value={host} onChange={setHost} help={G.hostHelp} testId="bonded-host" />
        <CopyRow label={G.url} value={url} testId="bonded-url" />
        <div className="self-center"><QrImage text={url} label={G.qr} /></div>
        <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
          {r.input.streamid ? <CopyRow label={G.streamid} value={r.input.streamid} /> : null}
          {r.input.passphrase ? <CopyRow label={G.passphrase} value={r.input.passphrase} /> : null}
        </div>
        <p className="text-xs text-[var(--muted)]">{G.secret}</p>
      </div>
    </ResponsiveOverlay>
  );
}

/** «Recibir»: the signals that come in by several links at once, with what each link brings. */
export function ReceiveView({ client, host }: { client: AgentClient; host: string }) {
  const { data, error, reload } = useLoad(useCallback(() => client.list(), [client]), 2000);
  const [form, setForm] = useState<{ r: Reception | null } | null>(null);
  const [guide, setGuide] = useState("");
  const [target, setTarget] = useState<Reception | null>(null);
  const del = useOverlayState();
  if (error && !data) return <ErrorView title={X.failed} problem={problemOf(error)} onRetry={reload} />;
  if (!data) return <LoadingView label={X.loading} variant="cards" />;
  const list = receptions(data);
  const shown = list.find((r) => r.view.service.id === guide);
  const remove = async () => {
    if (!target) return;
    try {
      await client.remove(target.view.service.id);
      toast.success(B.removed);
      reload();
    } catch (e) {
      sayError(e);
    }
  };
  const add = <Button variant="primary" onPress={() => setForm({ r: null })} data-testid="bonded-add"><Plus size={16} aria-hidden /> {B.add}</Button>;
  return (
    <section className="flex flex-col gap-4">
      {list.length === 0 ? <EmptyView icon={Antenna} title={B.empty} text={B.emptyHint} action={add} /> : (
        <>
          <div className="flex justify-end">{add}</div>
          <ul className="grid grid-cols-1 gap-4 lg:grid-cols-2">
            {list.map((r) => (
              <li key={r.view.service.id}>
                <ReceptionCard r={r} client={client} reload={reload} onEdit={() => setForm({ r })} onGuide={() => setGuide(r.view.service.id)} onRemove={() => { setTarget(r); del.open(); }} />
              </li>
            ))}
          </ul>
        </>
      )}
      {form ? <ReceptionForm client={client} views={data} r={form.r} onClose={() => setForm(null)} onSaved={(v) => { reload(); if (!form.r) setGuide(v.service.id); }} /> : null}
      {shown ? <Guide key={guide} r={shown} host={host} onClose={() => setGuide("")} /> : null}
      <Confirm state={del} title={fmt(B.removeTitle, { name: target?.view.service.name ?? "" })} body={B.removeBody} action={X.remove} onConfirm={() => void remove()} />
    </section>
  );
}
