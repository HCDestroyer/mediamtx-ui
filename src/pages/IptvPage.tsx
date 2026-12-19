import { useCallback, useEffect, useMemo, useRef, useState, type FormEvent, type ReactNode } from "react";
import { SubscriberLists } from "../components/SubscriberLists";
import { LogoPicker, LogosSection } from "../components/LogoGallery";
import { CatalogTransfer } from "../components/CatalogTransfer";
import { RowMenu } from "../components/RowMenu";
import { StickyBar } from "../components/StickyBar";
import { AlertDialog, Alert, Button, Card, Chip, ComboBox, Form, Input, Label, ListBox, SearchField, Select, Spinner, TextArea, TextField, toast, useOverlayState } from "@heroui/react";
import { ArrowRightLeft, Store, TriangleAlert, Repeat, ArrowDown, Bell, Info, Tv, Undo2, Package, Users, CircleCheck, Clock, Ban, Radio, Layers, MonitorSmartphone, ListVideo, Gauge, type LucideIcon, ChartColumn, ArrowUp, Baby, ChevronLeft, ChevronRight, Copy, Download, FileSpreadsheet, KeyRound, Link2, Megaphone, Network, Pause, Pencil, Play, RefreshCw, Send, Smartphone, Plus, Power, Trash2, Upload, Wallet, X } from "lucide-react";
import { AgentError, type AgentClient } from "../core/agent/api";
import { cardChannel, SLATE_TEXT_MAX, SLATE_TITLE_MAX } from "../core/agent/form";
import type { SlateBackground } from "../core/agent/types";
import {
  DELIVERIES, USERNAME_RE, byRoom, groupsCsv, canDeliver, defaultDelivery, fromDateInput, isOnline, normalizeCode, generatePassword, iptvApi, move, reviewChoice, takenServices, playerUrls, statusOf, suggestUsername, toDateInput, validPassword,
  type ArgosOutbox, type ArgosSync, type IptvPayAccount, type IptvPayment, type IptvMovement, type Delivery, type PackageGroups, type IptvApi, type IptvBouquet, type IptvDevice, type IptvSite, type IptvCategory, type IptvChannel, type IptvConfig, type IptvImportReport, type IptvReviewStream, type IptvPackage,
  type IptvAccess, type IptvSession, type IptvState, type IptvStatus, type IptvSubscriber, type IptvSummary, type BlockHit, netQuality, type IptvNetReport, type NetQuality,
  formatMoney, parseMoney, reportCsv, effectOf, type IptvReport, type IptvBilling, type PayMethod, type BillingStatus,
  messageFor, messageLive, type IptvMessage, type MessageKind, type MessageTarget, type MessagePosition, MESSAGE_POSITIONS, netAdvice, netIssues, qualityRows, appVersions, type AppRelease, type GuideState, type IptvAlerts, type QualityRow, type QualityDay, type QualityHistory, type AudienceReport, type AvailabilityReport, type LiveAudience, logoSrc, setLogoBase } from "../core/agent/iptv";
import { sameSettings } from "../core/canonical";
import { areaOf, type IptvArea } from "../components/Sidebar";
import { usePrefs } from "../store/prefs";
import { usePublishSections, useSection } from "../components/PageSections";
import { EmptyView, ErrorView, LoadingView, problemOf } from "../components/StateViews";
import { ResponsiveOverlay } from "../components/ResponsiveOverlay";
import { SwitchField } from "../components/SwitchField";
import { useActiveAgent } from "../hooks/useAgentClient";
import { fmt, t } from "../i18n/es";
import { hrefFor, useRoute } from "../router";
import { useAccount } from "../store/account";
import { useAgentInfo } from "../store/agentInfo";
import { ResellersSection } from "./ResellerViews";
import { copyText } from "../core/clipboard";

const T = t.iptv;

/** Everything the sections share, loaded once and refreshed after each change. */
interface Catalog {
  channels: IptvChannel[];
  categories: IptvCategory[];
  bouquets: IptvBouquet[];
  packages: IptvPackage[];
}

const STATUS_COLOR: Record<IptvStatus, "success" | "warning" | "danger" | "default" | "accent"> = {
  activo: "success", moroso: "warning", vencido: "danger", corte: "danger", pendiente: "accent", baja: "default",
};

function errorText(e: unknown): string {
  if (e instanceof AgentError) {
    if (e.status === 409 && /in use/i.test(e.detail ?? "")) return T.inUse;
    return (e.detail && T.agentErrors[e.detail]) || e.detail || T.failed;
  }
  return T.failed;
}

async function copy(text: string) {
  if (await copyText(text)) toast.success(T.sub.copied);
  else toast.danger(T.failed);
}

const NET_DOT: Record<NetQuality, string> = { good: "bg-[var(--success)]", fair: "bg-[var(--warning)]", bad: "bg-[var(--danger)]" };

/** One line with what the TV measured: how good its link is, in plain words first, then the numbers. */
function NetLine({ net }: { net: IptvNetReport }) {
  const N = T.dev.net;
  const q = netQuality(net);
  const dec = (v: number) => v.toLocaleString("es", { maximumFractionDigits: v >= 100 ? 0 : 1 });
  const parts = [
    net.downMbps ? `${dec(net.downMbps)} Mbps` : "",
    net.rttMs ? fmt(N.rtt, { ms: net.rttMs }) : "",
    net.jitterMs > 30 ? fmt(N.jitter, { ms: net.jitterMs }) : "",
    net.opens ? fmt(N.open, { s: dec((net.openMs ?? 0) / 1000) }) : "",
    net.watchedMin ? fmt(net.stalls ? N.stalls : N.noStalls, { n: net.stalls ?? 0, h: dec(net.watchedMin / 60) }) : "",
    net.recoveries === 1 ? N.recovery : net.recoveries ? fmt(N.recoveries, { n: net.recoveries }) : "",
    net.steady ? N.steady : "",
    net.player ? N.player[net.player] : "",
  ].filter(Boolean);
  return (
    <p className="flex flex-wrap items-center gap-x-1.5 text-xs" data-testid="iptv-dev-net">
      <span className={`size-2 rounded-full ${NET_DOT[q]}`} aria-hidden />
      <span className="font-semibold">{N.quality[q]}</span>
      <span className="text-[var(--muted)]">· {parts.join(" · ")} · {when(net.at)}</span>
    </p>
  );
}

const SUPPORT_TABS = new Set(["subscribers", "devices", "quality", "collections"]);
/** The technician's tabs: the TVs and how they look; subscribers, billing and messages stay with the front desk. */
const TECH_TABS = new Set(["devices", "quality"]);

function when(unix?: number): string {
  if (!unix) return T.never;
  return new Date(unix * 1000).toLocaleString("es", { dateStyle: "medium", timeStyle: "short" });
}

function day(unix?: number): string {
  if (!unix) return T.never;
  return new Date(unix * 1000).toLocaleDateString("es", { dateStyle: "medium" });
}

function Danger({ children }: { children: ReactNode }) {
  return <Alert status="danger"><Alert.Indicator /><Alert.Content><Alert.Description>{children}</Alert.Description></Alert.Content></Alert>;
}

/**
 * One group of a form: what it is about, a line on what for, and its fields on a grid (one column on phones, `cols`
 * from small screens up). Forms are a short stack of these, never a long run of loose fields; nothing in them scrolls
 * sideways.
 */
function FormGroup({ title, help, icon: Icon, cols = 2, testId, children }: {
  title: string; help?: string; icon?: LucideIcon; cols?: 1 | 2 | 3; testId?: string; children: ReactNode;
}) {
  return (
    <section className="flex min-w-0 flex-col gap-4 rounded-2xl border border-[var(--border)] bg-[color-mix(in_oklab,var(--surface-secondary)_40%,transparent)] p-4 sm:p-5" data-testid={testId}>
      <header className="flex items-start gap-3">
        {Icon ? <span className="grid size-8 shrink-0 place-items-center rounded-lg bg-[var(--surface)] text-[var(--muted)]"><Icon size={16} aria-hidden /></span> : null}
        <div className="min-w-0">
          <h3 className="text-sm font-semibold leading-8">{title}</h3>
          {help ? <p className="-mt-1 text-xs text-[var(--muted)]">{help}</p> : null}
        </div>
      </header>
      <div className={`grid min-w-0 gap-4 ${cols === 3 ? "sm:grid-cols-3" : cols === 2 ? "sm:grid-cols-2" : ""}`}>{children}</div>
    </section>
  );
}

/**
 * A form of several groups shows one group at a time behind a bar of its parts (icon, name, and a mark where something
 * needs fixing), instead of one long view. The bar wraps on a narrow screen; nothing scrolls sideways.
 */
function FormSteps({ steps, label, compact }: { label: string; compact?: boolean; steps: Array<{ id: string; title: string; icon: LucideIcon; invalid?: boolean; content: ReactNode } | false | null> }) {
  const list = steps.filter((s): s is { id: string; title: string; icon: LucideIcon; invalid?: boolean; content: ReactNode } => Boolean(s));
  const [on, setOn] = useState(list[0]?.id ?? "");
  const shown = list.find((s) => s.id === on) ?? list[0];
  return (
    <div className="flex min-w-0 flex-col gap-4">
      <nav aria-label={label} className={`gap-1 rounded-2xl border border-[var(--border)] bg-[var(--surface-secondary)] p-1 ${compact ? "grid auto-cols-fr grid-flow-col" : "flex flex-wrap"}`}>
        {list.map((s) => {
          const sel = s.id === shown?.id;
          return (
            <button key={s.id} type="button" onClick={() => setOn(s.id)} aria-current={sel ? "step" : undefined} data-testid={`form-step-${s.id}`}
              className={`flex min-w-0 items-center justify-center rounded-xl py-2 font-semibold ${compact ? "flex-col gap-0.5 px-1 text-xs sm:flex-row sm:gap-2 sm:px-2 sm:text-sm" : "flex-1 basis-32 gap-2 px-3 text-sm"} outline-none transition-colors focus-visible:ring-2 focus-visible:ring-[var(--focus)] ${sel
                ? "bg-[var(--surface)] text-[var(--foreground)] shadow-sm" : "text-[var(--muted)] hover:text-[var(--foreground)]"}`}>
              <s.icon size={15} aria-hidden className="shrink-0" />
              <span className="truncate">{s.title}</span>
              {s.invalid ? <span role="img" aria-label={t.common.needsAttention} className="size-2 shrink-0 rounded-full bg-[var(--danger)]" /> : null}
            </button>
          );
        })}
      </nav>
      {shown?.content}
    </div>
  );
}

function Field({ label, value, onChange, help, mode = "text", disabled, placeholder, type, testId }: {
  label: string; value: string; onChange: (v: string) => void; help?: string; mode?: "text" | "numeric"; disabled?: boolean; placeholder?: string; type?: string; testId?: string;
}) {
  return (
    <TextField value={value} onChange={onChange} isDisabled={disabled}>
      <Label>{label}</Label>
      <Input fullWidth inputMode={mode} type={type} autoCapitalize="none" autoCorrect="off" spellCheck={false} placeholder={placeholder} data-testid={testId} />
      {help ? <p className="text-xs text-[var(--muted)]">{help}</p> : null}
    </TextField>
  );
}

// PaymentCard edits how subscribers pay: a line of instructions, the accounts, and the QR (text or the bank's picture).
function PaymentCard({ value, onChange, disabled }: { value: IptvPayment; onChange: (p: IptvPayment) => void; disabled: boolean }) {
  const file = useRef<HTMLInputElement>(null);
  const accounts = value.accounts ?? [];
  const setAccount = (i: number, a: Partial<IptvPayAccount>) => onChange({ ...value, accounts: accounts.map((x, k) => (k === i ? { ...x, ...a } : x)) });
  const pick = (f: File | undefined) => {
    if (!f) return;
    if (!/^image\/(png|jpeg|webp)$/.test(f.type)) {
      toast.danger(T.set.payQrType);
      return;
    }
    if (f.size > 110 * 1024) {
      toast.danger(T.set.payQrTooBig);
      return;
    }
    const r = new FileReader();
    r.onload = () => onChange({ ...value, qrImage: String(r.result) });
    r.readAsDataURL(f);
  };
  return (
    <Card>
      <Card.Header>
        <Card.Title>{T.set.payTitle}</Card.Title>
        <Card.Description>{T.set.payHelp}</Card.Description>
      </Card.Header>
      <Card.Content className="flex flex-col gap-3">
        <Field label={T.set.payInstr} help={T.set.payInstrHelp} value={value.instructions ?? ""} onChange={(v) => onChange({ ...value, instructions: v })} disabled={disabled} testId="iptv-pay-instr" />
        <div className="flex flex-col gap-2">
          <Label>{T.set.payAccounts}</Label>
          {accounts.map((a, i) => (
            <div key={i} className="grid items-end gap-2 sm:grid-cols-[minmax(0,1fr)_7rem_minmax(0,1fr)_minmax(0,1fr)_auto] [&_input]:min-w-0">
              <Field label={T.set.payBank} value={a.bank} onChange={(v) => setAccount(i, { bank: v })} disabled={disabled} />
              <Field label={T.set.payKind} value={a.kind ?? ""} onChange={(v) => setAccount(i, { kind: v })} disabled={disabled} />
              <Field label={T.set.payNumber} value={a.number} onChange={(v) => setAccount(i, { number: v })} disabled={disabled} testId={`iptv-pay-number-${i}`} />
              <Field label={T.set.payHolder} value={a.holder ?? ""} onChange={(v) => setAccount(i, { holder: v })} disabled={disabled} />
              <Button isIconOnly size="sm" variant="ghost" aria-label={T.set.payRemove} isDisabled={disabled} onPress={() => onChange({ ...value, accounts: accounts.filter((_, k) => k !== i) })}><Trash2 size={14} /></Button>
            </div>
          ))}
          {accounts.length < 6 ? (
            <Button size="sm" variant="secondary" className="self-start" isDisabled={disabled} onPress={() => onChange({ ...value, accounts: [...accounts, { bank: "", number: "" }] })} data-testid="iptv-pay-add">
              <Plus size={14} aria-hidden /> {T.set.payAdd}
            </Button>
          ) : null}
        </div>
        <Field label={T.set.payQr} help={T.set.payQrHelp} value={value.qr ?? ""} onChange={(v) => onChange({ ...value, qr: v })} disabled={disabled} placeholder="https://" testId="iptv-pay-qr" />
        <div className="flex flex-col gap-2">
          <Label>{T.set.payQrImage}</Label>
          <p className="text-xs text-[var(--muted)]">{T.set.payQrImageHelp}</p>
          <div className="flex flex-wrap items-center gap-3">
            {value.qrImage ? <img src={value.qrImage} alt={T.set.payQrImage} className="size-24 rounded bg-white object-contain p-1" /> : null}
            <input ref={file} type="file" accept="image/png,image/jpeg,image/webp" className="hidden" onChange={(e) => { pick(e.target.files?.[0]); e.target.value = ""; }} />
            <Button size="sm" variant="secondary" isDisabled={disabled} onPress={() => file.current?.click()}><Upload size={14} aria-hidden /> {T.set.payQrPick}</Button>
            {value.qrImage ? <Button size="sm" variant="ghost" isDisabled={disabled} onPress={() => onChange({ ...value, qrImage: "" })}><Trash2 size={14} aria-hidden /> {T.set.payQrRemove}</Button> : null}
          </div>
        </div>
      </Card.Content>
    </Card>
  );
}

/** Lists longer than this get a search box: typing narrows them (accents and case ignored). */
const PICK_SEARCH_FROM = 8;

function Pick({ label, value, onChange, options, disabled }: { label: string; value: string; onChange: (v: string) => void; options: Array<[string, string]>; disabled?: boolean }) {
  // What is typed in the search box; null shows the chosen name. Entering the box empties it, so typing starts a search
  // and the whole list shows; leaving it puts the chosen name back.
  const [query, setQuery] = useState<string | null>(null);
  if (options.length > PICK_SEARCH_FROM) {
    const chosen = options.find(([id]) => id === value)?.[1] ?? "";
    return (
      <ComboBox selectedKey={value} onSelectionChange={(k) => { if (k !== null) onChange(String(k)); setQuery(null); }}
        inputValue={query ?? chosen} onInputChange={(v) => setQuery(v)}
        aria-label={label} isDisabled={disabled} menuTrigger="focus" allowsEmptyCollection>
        <Label>{label}</Label>
        <ComboBox.InputGroup>
          <Input placeholder={chosen || T.form.searchList} onFocus={() => setQuery("")} onBlur={() => setQuery(null)} />
          <ComboBox.Trigger />
        </ComboBox.InputGroup>
        <ComboBox.Popover>
          <ListBox renderEmptyState={() => <p className="px-3 py-2 text-sm text-[var(--muted)]">{T.form.searchNone}</p>}>
            {options.map(([id, text]) => <ListBox.Item key={id} id={id} textValue={text}>{text}</ListBox.Item>)}
          </ListBox>
        </ComboBox.Popover>
      </ComboBox>
    );
  }
  return (
    <Select selectedKey={value} onSelectionChange={(k) => onChange(String(k))} aria-label={label} isDisabled={disabled}>
      <Label>{label}</Label>
      <Select.Trigger><Select.Value /><Select.Indicator /></Select.Trigger>
      <Select.Popover>
        <ListBox>{options.map(([id, text]) => <ListBox.Item key={id} id={id} textValue={text}>{text}</ListBox.Item>)}</ListBox>
      </Select.Popover>
    </Select>
  );
}

/** A list of checkboxes; native inputs keep it light for long channel lists. */
function Checks<K extends string | number>({ label, items, selected, onChange, disabled, empty }: {
  label: string; items: Array<{ id: K; text: string; hint?: string }>; selected: K[]; onChange: (v: K[]) => void; disabled?: boolean; empty?: string;
}) {
  const set = new Set(selected);
  return (
    <fieldset className="flex flex-col gap-1" disabled={disabled}>
      <legend className="mb-1 text-sm font-medium">{label}</legend>
      {items.length === 0 ? <p className="text-xs text-[var(--muted)]">{empty ?? T.none}</p> : null}
      <div className="grid max-h-56 gap-1 overflow-y-auto sm:grid-cols-2">
        {items.map((it) => (
          <label key={String(it.id)} className="flex items-center gap-2 rounded px-1 py-0.5 text-sm hover:bg-[var(--surface-secondary)]">
            <input
              type="checkbox"
              className="size-4 accent-[var(--accent)]"
              checked={set.has(it.id)}
              onChange={(e) => onChange(e.target.checked ? [...selected, it.id] : selected.filter((x) => x !== it.id))}
            />
            <span className="truncate">{it.text}</span>
            {it.hint ? <span className="ml-auto text-xs text-[var(--muted)]">{it.hint}</span> : null}
          </label>
        ))}
      </div>
    </fieldset>
  );
}

function Confirm({ state, title, body, action, onConfirm, danger = true }: {
  state: ReturnType<typeof useOverlayState>; title: string; body: ReactNode; action: string; onConfirm: () => Promise<void>; danger?: boolean;
}) {
  const [pending, setPending] = useState(false);
  return (
    <AlertDialog isOpen={state.isOpen} onOpenChange={state.setOpen}>
      <AlertDialog.Backdrop>
        <AlertDialog.Container>
          <AlertDialog.Dialog>
            <AlertDialog.Header><AlertDialog.Heading>{title}</AlertDialog.Heading></AlertDialog.Header>
            <AlertDialog.Body>{body}</AlertDialog.Body>
            <AlertDialog.Footer>
              <Button variant="secondary" onPress={state.close}>{T.cancel}</Button>
              <Button variant={danger ? "danger" : "primary"} isPending={pending} onPress={async () => {
                setPending(true);
                try {
                  await onConfirm();
                } catch (e) {
                  toast.danger(errorText(e));
                }
                setPending(false);
                state.close();
              }}>{action}</Button>
            </AlertDialog.Footer>
          </AlertDialog.Dialog>
        </AlertDialog.Container>
      </AlertDialog.Backdrop>
    </AlertDialog>
  );
}

// ---------------------------------------------------------------------------------------------------------------
// Subscribers

interface SubForm {
  name: string; username: string; password: string; contact: string; zone: string; note: string;
  packageId: string; bouquets: number[]; screens: string; expires: string; state: IptvState; overdue: boolean; kind: "hogar" | "sitio"; access: IptvAccess;
  devMode: string; devDelivery: string; devFallback: string;
}

const blankSub = (packages: IptvPackage[]): SubForm => ({
  name: "", username: "", password: generatePassword(), contact: "", zone: "", note: "",
  packageId: String(packages.find((p) => p.active && !p.argosPlanId)?.id ?? packages.find((p) => p.active)?.id ?? 0), bouquets: [], screens: "", expires: "", state: "activo", overdue: false, kind: "hogar", access: "", devMode: "", devDelivery: "", devFallback: "",
});

const subForm = (s: IptvSubscriber): SubForm => ({
  name: s.name ?? "", username: s.username, password: "", contact: s.contact ?? "", zone: s.zone ?? "", note: s.note ?? "",
  packageId: String(s.packageId ?? 0), bouquets: s.bouquets ?? [], screens: s.screens ? String(s.screens) : "", expires: toDateInput(s.expiresAt),
  state: s.state, overdue: s.overdue, kind: s.kind, access: s.access ?? "",
  devMode: s.deviceDefaults?.mode ?? "", devDelivery: s.deviceDefaults?.delivery ?? "", devFallback: s.deviceDefaults?.fallback ?? "",
});

function SubscriberForm({ state, api, catalog, editing, taken, onDone }: {
  state: ReturnType<typeof useOverlayState>; api: IptvApi; catalog: Catalog; editing: IptvSubscriber | null; taken: (u: string) => boolean;
  onDone: (created?: { username: string; password: string }) => void;
}) {
  const isNew = !editing;
  const linked = Boolean(editing?.argosServiceId);
  const [f, setF] = useState<SubForm>(() => (editing ? subForm(editing) : blankSub(catalog.packages)));
  const [touchedUser, setTouchedUser] = useState(false);
  const [error, setError] = useState("");
  const [pending, setPending] = useState(false);
  const set = <K extends keyof SubForm>(k: K) => (v: SubForm[K]) => setF((p) => ({ ...p, [k]: v }));

  const userOk = !isNew || USERNAME_RE.test(f.username);
  const passOk = !isNew || validPassword(f.password);
  const packages: Array<[string, string]> = [["0", T.none], ...catalog.packages.filter((p) => !p.argosPlanId || String(p.id) === f.packageId).map((p): [string, string] => [String(p.id), `${p.name} · ${p.screens} ${T.sub.screens.toLowerCase()}`])];

  const submit = async (event: FormEvent) => {
    event.preventDefault();
    setPending(true);
    setError("");
    const body = {
      name: f.name.trim(), contact: f.contact.trim(), zone: f.zone.trim(), note: f.note.trim(), kind: f.kind,
      packageId: Number(f.packageId) || 0, bouquets: f.bouquets, screens: Number.parseInt(f.screens, 10) || 0,
      expiresAt: fromDateInput(f.expires), state: f.state, overdue: f.overdue, access: f.access,
      deviceDefaults: { mode: (f.devMode || undefined) as "stb" | "app" | undefined, delivery: f.devDelivery || undefined, fallback: (f.devDelivery && f.devFallback) || undefined },
    };
    try {
      if (editing) {
        await api.updateSubscriber({ ...editing, ...body });
        toast.success(T.saved);
        onDone();
      } else {
        await api.createSubscriber({ ...body, username: f.username.trim().toLowerCase(), password: f.password });
        toast.success(T.sub.created);
        onDone({ username: f.username.trim().toLowerCase(), password: f.password });
      }
      state.close();
    } catch (e) {
      setError(errorText(e));
      setPending(false);
    }
  };

  return (
    <ResponsiveOverlay
      state={state}
      title={isNew ? T.sub.add : `${T.edit}: ${editing?.username}`}
      size="xl"
      footer={<Button variant="primary" type="submit" form="iptv-sub" isPending={pending} isDisabled={!userOk || !passOk}>{T.save}</Button>}
    >
      <Form id="iptv-sub" onSubmit={submit} className="flex flex-col gap-4" validationBehavior="aria">
        {error ? <Danger>{error}</Danger> : null}
        {linked ? <Alert status="accent"><Alert.Indicator /><Alert.Content><Alert.Description>{T.argosOwned}</Alert.Description></Alert.Content></Alert> : null}
        <FormSteps label={T.form.parts} steps={[
          { id: "who", title: T.form.subWho, icon: Users, content: (<>
        <FormGroup title={T.form.subWho} help={T.form.subWhoHelp} icon={Users}>
          <Field label={T.sub.name} value={f.name} disabled={linked} testId="iptv-sub-name" onChange={(v) => {
            setF((p) => ({ ...p, name: v, ...(isNew && !touchedUser ? { username: v.trim() ? suggestUsername(v, taken) : "" } : {}) }));
          }} />
          <Field label={T.sub.contact} value={f.contact} onChange={set("contact")} disabled={linked} />
          <Field label={T.sub.zone} value={f.zone} onChange={set("zone")} disabled={linked} />
          <Pick label={T.sub.kind} value={f.kind} onChange={(v) => set("kind")(v as "hogar" | "sitio")} disabled={linked}
            options={[["hogar", T.sub.kindHome], ["sitio", T.sub.kindSite]]} />
        </FormGroup>
        <TextField value={f.note} onChange={set("note")}>
          <Label>{T.sub.note}</Label>
          <TextArea rows={2} />
        </TextField>
          </>) },
          isNew && { id: "access", title: T.form.subAccess, icon: KeyRound, invalid: (f.username !== "" && !userOk) || !passOk, content: (
          <FormGroup title={T.form.subAccess} help={T.form.subAccessHelp} icon={KeyRound}>
              <TextField value={f.username} onChange={(v) => { setTouchedUser(true); set("username")(v.toLowerCase()); }} isInvalid={f.username !== "" && !userOk}>
                <Label>{T.sub.username}</Label>
                <Input fullWidth autoCapitalize="none" autoCorrect="off" spellCheck={false} data-testid="iptv-sub-user" />
                <p className="text-xs text-[var(--muted)]">{T.sub.usernameHelp}</p>
              </TextField>
              <TextField value={f.password} onChange={set("password")} isInvalid={!passOk} className="min-w-0">
                <Label>{T.sub.password}</Label>
                <div className="flex min-w-0 gap-2">
                  <Input fullWidth autoCapitalize="none" autoCorrect="off" spellCheck={false} className="min-w-0 font-mono" data-testid="iptv-sub-pass" />
                  <Button variant="secondary" className="shrink-0" onPress={() => set("password")(generatePassword())}>{T.sub.generate}</Button>
                </div>
                <p className="text-xs text-[var(--muted)]">{T.sub.passwordHelp}</p>
              </TextField>
          </FormGroup>
          ) },
          { id: "service", title: T.form.subService, icon: Tv, content: (
        <FormGroup title={T.form.subService} help={T.form.subServiceHelp} icon={Tv}>
          <Pick label={T.sub.package} value={f.packageId} onChange={set("packageId")} options={packages} disabled={linked} />
          <Pick label={T.sub.state} value={f.state} onChange={(v) => set("state")(v as IptvState)} disabled={linked}
            options={(["activo", "pendiente", "corte", "baja"] as const).map((s): [string, string] => [s, T.state[s]])} />
          <Field label={T.sub.screens} help={T.sub.screensHelp} value={f.screens} onChange={set("screens")} mode="numeric" disabled={linked} />
          <Field label={T.sub.expires} help={T.sub.expiresHelp} value={f.expires} onChange={set("expires")} type="date" disabled={linked} />
          {!linked ? <div className="sm:col-span-2"><SwitchField label={T.sub.overdue} isSelected={f.overdue} onChange={set("overdue")} /></div> : null}
          {!linked ? (
            <div className="sm:col-span-2">
              <Checks label={T.sub.extraBouquets} items={catalog.bouquets.map((b) => ({ id: b.id, text: b.name, hint: fmt(T.pkg.channels, { n: b.channels.length }) }))}
                selected={f.bouquets} onChange={set("bouquets")} />
              <p className="mt-1 text-xs text-[var(--muted)]">{T.sub.extraHelp}</p>
            </div>
          ) : null}
        </FormGroup>
          ) },
          { id: "net", title: T.form.subNet, icon: Network, content: (
        <FormGroup title={T.form.subNet} help={T.sub.defaultsHelp} icon={Network} testId="iptv-sub-defaults">
          <div className="sm:col-span-2">
            <Pick label={T.sub.access} value={f.access} onChange={(v) => set("access")(v as IptvAccess)}
              options={[["", T.sub.accessAuto], ["fibra", T.sub.accessFiber], ["inalambrico", T.sub.accessWireless]]} />
            <p className="mt-1 text-xs text-[var(--muted)]">{T.sub.accessHelp}</p>
          </div>
            <Pick label={T.dev.mode} value={f.devMode} onChange={set("devMode")}
              options={[["", T.sub.defaultAuto], ["stb", T.dev.modes.stb], ["app", T.dev.modes.app]]} />
            <Pick label={T.dev.delivery} value={f.devDelivery} onChange={set("devDelivery")}
              options={[["", T.sub.defaultAuto], ...(["multicast", "http-ts", "hls"] as const).map((d): [string, string] => [d, T.dev.deliveries[d]])]} />
            <Pick label={T.dev.fallback} value={f.devFallback} onChange={set("devFallback")} disabled={!f.devDelivery}
              options={[["", T.sub.defaultAuto], ...(["multicast", "http-ts", "hls"] as const).filter((d) => d !== f.devDelivery).map((d): [string, string] => [d, T.dev.deliveries[d]])]} />
        </FormGroup>
          ) },
        ]} />
      </Form>
    </ResponsiveOverlay>
  );
}

// HandOverForm gives a line to a reseller or back to the operator. Full and paused resellers show but cannot be picked.
function HandOverForm({ state, api, sub, onDone }: { state: ReturnType<typeof useOverlayState>; api: IptvApi; sub: IptvSubscriber; onDone: () => void }) {
  const [choices, setChoices] = useState<Awaited<ReturnType<IptvApi["resellerChoices"]>> | null>(null);
  const [owner, setOwner] = useState(sub.owner ?? "");
  const [error, setError] = useState("");
  const [pending, setPending] = useState(false);
  useEffect(() => {
    api.resellerChoices().then(setChoices).catch((e) => setError(errorText(e)));
  }, [api]);
  const label = (r: NonNullable<typeof choices>[number]) => {
    const name = r.name ? `${r.name} (${r.username})` : r.username;
    if (r.disabled) return fmt(T.sub.handOverOff, { name });
    if (r.maxLines > 0 && r.lines >= r.maxLines && r.username !== sub.owner) return fmt(T.sub.handOverFull, { name, n: r.lines, max: r.maxLines });
    return name;
  };
  const blocked = (r: NonNullable<typeof choices>[number]) => r.username !== sub.owner && (r.disabled || (r.maxLines > 0 && r.lines >= r.maxLines));
  const picked = choices?.find((r) => r.username === owner);
  return (
    <ResponsiveOverlay state={state} title={fmt(T.sub.handOverTitle, { name: sub.username })}
      footer={<Button variant="primary" isPending={pending} isDisabled={owner === (sub.owner ?? "") || (picked ? blocked(picked) : false)} onPress={async () => {
        setPending(true);
        try {
          await api.handOver(sub.id, owner);
          toast.success(fmt(T.sub.handOverDone, { line: sub.username, who: owner || T.sub.handOverOperator }));
          onDone();
          state.close();
        } catch (e) {
          setError(errorText(e));
          setPending(false);
        }
      }}>{T.save}</Button>}>
      <div className="flex flex-col gap-3">
        <p className="text-sm text-[var(--muted)]">{T.sub.handOverHelp}</p>
        {error ? <Danger>{error}</Danger> : null}
        {choices && choices.length === 0 ? <p className="text-sm">{T.sub.handOverNone}</p> : null}
        <Pick label={T.sub.handOverWho} value={owner} onChange={setOwner} disabled={!choices}
          options={[["", T.sub.handOverOperator], ...(choices ?? []).map((r): [string, string] => [r.username, label(r)])]} />
      </div>
    </ResponsiveOverlay>
  );
}

function PasswordForm({ state, api, sub, onDone }: { state: ReturnType<typeof useOverlayState>; api: IptvApi; sub: IptvSubscriber; onDone: (password: string) => void }) {
  const [password, setPassword] = useState(generatePassword());
  const [error, setError] = useState("");
  const [pending, setPending] = useState(false);
  return (
    <ResponsiveOverlay state={state} title={`${T.sub.changePassword}: ${sub.username}`}
      footer={<Button variant="primary" isPending={pending} isDisabled={!validPassword(password)} onPress={async () => {
        setPending(true);
        try {
          await api.setPassword(sub.id, password);
          toast.success(T.sub.passwordChanged);
          onDone(password);
          state.close();
        } catch (e) {
          setError(errorText(e));
          setPending(false);
        }
      }}>{T.save}</Button>}>
      <div className="flex flex-col gap-3">
        {error ? <Danger>{error}</Danger> : null}
        <div className="flex items-end gap-2">
          <TextField value={password} onChange={setPassword} isInvalid={!validPassword(password)} className="flex-1">
            <Label>{T.sub.password}</Label>
            <Input autoCapitalize="none" autoCorrect="off" spellCheck={false} className="font-mono" />
            <p className="text-xs text-[var(--muted)]">{T.sub.passwordHelp}</p>
          </TextField>
          <Button variant="secondary" className="mb-5" onPress={() => setPassword(generatePassword())}>{T.sub.generate}</Button>
        </div>
      </div>
    </ResponsiveOverlay>
  );
}

/** Ties a subscriber of Nodo to an Argos service; Argos answers with its data and owns it from then on. */
function LinkForm({ state, api, sub, onDone }: { state: ReturnType<typeof useOverlayState>; api: IptvApi; sub: IptvSubscriber; onDone: () => void }) {
  const [service, setService] = useState("");
  const [error, setError] = useState("");
  const [pending, setPending] = useState(false);
  return (
    <ResponsiveOverlay state={state} title={fmt(T.sub.linkTitle, { name: sub.name || sub.username })}
      footer={<Button variant="primary" isPending={pending} isDisabled={!service.trim()} onPress={async () => {
        setPending(true);
        try {
          const v = await api.linkSubscriber(sub.id, service.trim());
          toast.success(fmt(T.sub.linked, { service: v.argosServiceId ?? service.trim() }));
          onDone();
          state.close();
        } catch (e) {
          setError(errorText(e));
          setPending(false);
        }
      }}>{T.sub.linkAction}</Button>}>
      <div className="flex flex-col gap-3">
        <p className="text-sm text-[var(--muted)]">{T.sub.linkHelp}</p>
        {error ? <Danger>{error}</Danger> : null}
        <TextField value={service} onChange={setService} autoFocus>
          <Label>{T.sub.linkService}</Label>
          <Input autoCapitalize="none" autoCorrect="off" spellCheck={false} className="font-mono" />
          <p className="text-xs text-[var(--muted)]">{T.sub.linkServiceHelp}</p>
        </TextField>
      </div>
    </ResponsiveOverlay>
  );
}

function AccessCard({ state, text }: { state: ReturnType<typeof useOverlayState>; text: string }) {
  return (
    <ResponsiveOverlay state={state} title={T.sub.shownOnce} footer={<Button variant="primary" onPress={() => void copy(text)}><Copy size={14} aria-hidden /> {T.sub.copyData}</Button>}>
      <div className="flex flex-col gap-2">
        <pre className="whitespace-pre-wrap break-all rounded bg-[var(--surface-secondary)] p-3 font-mono text-xs" data-testid="iptv-access">{text}</pre>
        <p className="text-xs text-[var(--muted)]">{T.sub.shownOnceHelp}</p>
      </div>
    </ResponsiveOverlay>
  );
}

/** The most subscribers the list asks the server for (its own ceiling); search narrows the rest. */
const SUB_FETCH = 5000;
const PAGE_SIZES = [25, 50, 100] as const;
type SubColumn = "username" | "state" | "plan" | "expires" | "zone" | "seen";
const SUB_COLUMNS: Array<{ id: SubColumn; className: string }> = [
  { id: "username", className: "" },
  { id: "state", className: "w-32" },
  { id: "plan", className: "" },
  { id: "expires", className: "w-28" },
  { id: "zone", className: "hidden w-32 xl:table-cell" },
  { id: "seen", className: "hidden w-40 xl:table-cell" },
];
const STATUS_ORDER = Object.keys(STATUS_COLOR) as Array<keyof typeof STATUS_COLOR>;

/** Page controls under a list: where we are, page size, and previous/next. Wraps on a phone. */
function Pager({ page, pages, total, size, onPage, onSize, label = T.sub.pages, testId = "iptv-sub-pager" }: {
  page: number; pages: number; total: number; size: number; onPage: (p: number) => void; onSize: (n: number) => void; label?: string; testId?: string;
}) {
  const from = total ? page * size + 1 : 0;
  const to = Math.min(total, (page + 1) * size);
  return (
    <nav aria-label={label} className="flex flex-wrap items-center gap-x-4 gap-y-2 text-sm" data-testid={testId}>
      <span className="text-[var(--muted)] tabular-nums">{fmt(T.sub.range, { from, to, total })}</span>
      <label className="flex items-center gap-2 text-[var(--muted)]">
        {T.sub.perPage}
        <select value={size} onChange={(e) => onSize(Number(e.target.value))}
          className="rounded-lg border border-[var(--border)] bg-[var(--surface)] px-2 py-1 text-[var(--foreground)]">
          {PAGE_SIZES.map((n) => <option key={n} value={n}>{n}</option>)}
        </select>
      </label>
      <div className="ml-auto flex items-center gap-1">
        <Button size="sm" variant="ghost" isDisabled={page <= 0} onPress={() => onPage(page - 1)} aria-label={T.sub.prev}><ChevronLeft size={16} aria-hidden /><span className="max-sm:sr-only">{T.sub.prev}</span></Button>
        <span className="px-1 tabular-nums">{fmt(T.sub.pageOf, { n: page + 1, pages })}</span>
        <Button size="sm" variant="ghost" isDisabled={page >= pages - 1} onPress={() => onPage(page + 1)} aria-label={T.sub.next}><span className="max-sm:sr-only">{T.sub.next}</span><ChevronRight size={16} aria-hidden /></Button>
      </div>
    </nav>
  );
}

function SubscribersSection({ api, catalog, config, host, onChange }: { api: IptvApi; catalog: Catalog; config: IptvConfig | null; host: string; onChange: () => void }) {
  const [list, setList] = useState<IptvSubscriber[] | null>(null);
  const [query, setQuery] = useState("");
  const [stateFilter, setStateFilter] = useState("all");
  // #/iptv/subscribers?owner=<reseller> opens the list already filtered (from Revendedores → «Ver sus líneas»).
  const [ownerFilter, setOwnerFilter] = useState(() => new URLSearchParams(window.location.hash.split("?")[1] ?? "").get("owner") ?? "");
  // The resellers, for the owner filter; support and tech cannot list them, and then the filter stays hidden.
  const [resellers, setResellers] = useState<Array<{ username: string; name?: string }>>([]);
  useEffect(() => {
    api.resellerChoices().then(setResellers, () => setResellers([]));
  }, [api]);
  const [failed, setFailed] = useState<ReturnType<typeof problemOf> | null>(null);
  const [editing, setEditing] = useState<IptvSubscriber | null>(null);
  const [target, setTarget] = useState<IptvSubscriber | null>(null);
  const [access, setAccess] = useState("");
  const formState = useOverlayState();
  const passState = useOverlayState();
  const askState = useOverlayState();
  const linkState = useOverlayState();
  const removeState = useOverlayState();
  const accessState = useOverlayState();
  const billState = useOverlayState();
  const sheetState = useOverlayState();
  const listsState = useOverlayState();
  const ownerState = useOverlayState();
  // Handing lines to resellers is the operator's (the agent refuses the others anyway).
  const subAccount = useAccount();
  const canHandOver = subAccount.status !== "ready" || subAccount.user?.role === "admin" || subAccount.user?.role === "operator";

  const load = useCallback(async () => {
    try {
      setList(await api.subscribers(query.trim(), stateFilter === "all" ? "" : stateFilter, SUB_FETCH, ownerFilter));
      setFailed(null);
    } catch (e) {
      setFailed(problemOf(e));
    }
  }, [api, query, stateFilter, ownerFilter]);

  useEffect(() => {
    const timer = window.setTimeout(() => void load(), 250);
    return () => window.clearTimeout(timer);
  }, [load]);

  const pkgName = (id?: number) => catalog.packages.find((p) => p.id === id)?.name;
  const accessText = (username: string, password: string) => {
    const u = playerUrls(config?.listen ?? "", host, username, password);
    return fmt(T.sub.accessText, { server: u.server, user: username, pass: password, m3u: u.m3u, epg: u.epg });
  };
  const names = useMemo(() => new Set((list ?? []).map((s) => s.username)), [list]);
  const [sort, setSort] = useState<{ by: SubColumn; desc: boolean }>({ by: "username", desc: false });
  const [page, setPage] = useState(0);
  const [size, setSize] = useState<number>(PAGE_SIZES[0]);
  const listTop = useRef<HTMLDivElement>(null);
  const goPage = (p: number) => {
    setPage(p);
    // A new page starts at its first row, under the sticky search bar.
    requestAnimationFrame(() => listTop.current?.scrollIntoView({ block: "start", behavior: "smooth" }));
  };
  useEffect(() => setPage(0), [query, stateFilter, size, sort]);
  const sorted = useMemo(() => {
    const key = (s: IptvSubscriber): string | number => {
      switch (sort.by) {
        case "state": return STATUS_ORDER.indexOf(statusOf(s));
        case "plan": return (pkgName(s.packageId) ?? "").toLowerCase();
        case "expires": return s.expiresAt || Number.MAX_SAFE_INTEGER;
        case "zone": return (s.zone ?? "").toLowerCase();
        case "seen": return s.lastSeen || 0;
        default: return s.username.toLowerCase();
      }
    };
    const out = [...(list ?? [])].sort((a, b) => {
      const x = key(a), y = key(b);
      const c = typeof x === "number" && typeof y === "number" ? x - y : String(x).localeCompare(String(y), "es", { numeric: true });
      return c || a.username.localeCompare(b.username, "es", { numeric: true });
    });
    return sort.desc ? out.reverse() : out;
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [list, sort, catalog.packages]);
  const pages = Math.max(1, Math.ceil(sorted.length / size));
  const at = Math.min(page, pages - 1);
  const rows = sorted.slice(at * size, at * size + size);
  const rowActions = (s: IptvSubscriber) => (
    <div className="flex shrink-0 items-center gap-1">
      {!s.argosServiceId ? (
        <Button size="sm" variant="secondary" aria-label={`${T.bill.open}: ${s.username}`} onPress={() => { setTarget(s); billState.open(); }}><Wallet size={14} aria-hidden /><span className="max-2xl:sr-only">{T.bill.open}</span></Button>
      ) : null}
      <Button isIconOnly size="sm" variant="ghost" aria-label={`${T.edit}: ${s.username}`} onPress={() => { setEditing(s); formState.open(); }}><Pencil size={14} /></Button>
      <RowMenu label={fmt(T.moreFor, { name: s.username })} actions={[
        { id: "sheet", label: T.sheet.title, icon: Users, onAction: () => { setTarget(s); sheetState.open(); } },
        { id: "lists", label: T.lists.open, icon: Download, onAction: () => { setTarget(s); listsState.open(); } },
        !s.argosServiceId
          ? { id: "pass", label: T.sub.changePassword, icon: KeyRound, onAction: () => { setTarget(s); passState.open(); } }
          : { id: "ask", label: T.sub.askArgos, icon: KeyRound, onAction: () => { setTarget(s); askState.open(); } },
        !s.argosServiceId && s.kind !== "sitio" && { id: "link", label: T.sub.link, icon: Link2, onAction: () => { setTarget(s); linkState.open(); } },
        canHandOver && !s.argosServiceId && { id: "owner", label: T.sub.handOver, icon: ArrowRightLeft, onAction: () => { setTarget(s); ownerState.open(); } },
        !s.argosServiceId && { id: "remove", label: T.remove, icon: Trash2, danger: true, onAction: () => { setTarget(s); removeState.open(); } },
      ]} />
    </div>
  );

  return (
    <div className="flex flex-col gap-3">
      <StickyBar label={T.sub.search}>
      <div className="flex flex-wrap items-end gap-2">
        <SearchField value={query} onChange={setQuery} aria-label={T.sub.search} className="min-w-0 flex-1 basis-56">
          <SearchField.Group>
            <SearchField.SearchIcon />
            <SearchField.Input placeholder={T.sub.search} />
            <SearchField.ClearButton />
          </SearchField.Group>
        </SearchField>
        <div className="w-44">
          <Pick label={T.sub.state} value={stateFilter} onChange={setStateFilter}
            options={[["all", T.sub.allStates], ...(["activo", "pendiente", "corte", "baja"] as const).map((s): [string, string] => [s, T.state[s]])]} />
        </div>
        {resellers.length > 0 ? (
          <div className="w-52">
            <Pick label={T.sub.holder} value={ownerFilter} onChange={setOwnerFilter}
              options={[["", T.sub.holderAll], ["@operador", T.sub.holderOwn], ["@revendedores", T.sub.holderResellers],
                ...resellers.map((r): [string, string] => [r.username, r.name ? `${r.name} (${r.username})` : r.username])]} />
          </div>
        ) : null}
        <Button variant="primary" onPress={() => { setEditing(null); formState.open(); }}><Plus size={16} aria-hidden /> {T.sub.add}</Button>
      </div>
      </StickyBar>

      {failed && list === null ? <ErrorView title={T.sub.loadFailed} problem={failed} onRetry={load} autoRetry={15} /> : null}
      {failed && list !== null ? <Danger>{T.sub.stale}</Danger> : null}
      {list === null && !failed ? <LoadingView label={T.sub.loading} rows={4} /> : null}
      {list && list.length === 0 ? (
        query || stateFilter !== "all"
          ? <EmptyView title={T.sub.emptySearch} text={T.sub.emptySearchHint} />
          : <EmptyView title={T.sub.empty} text={T.sub.emptyHint} action={<Button variant="primary" onPress={() => { setEditing(null); formState.open(); }}><Plus size={16} aria-hidden /> {T.sub.add}</Button>} />
      ) : null}

      {list && list.length > 0 ? (
        <>
          <div ref={listTop} className="scroll-mt-40" aria-hidden />
          {/* Wide screens: a table with sortable columns. */}
          <div className="hidden overflow-hidden rounded-2xl border border-[var(--border)] md:block">
            <table className="w-full table-fixed text-sm" data-testid="iptv-subscribers">
              <thead className="bg-[var(--surface-secondary)] text-left text-xs text-[var(--muted)]">
                <tr>
                  {SUB_COLUMNS.map((c) => (
                    <th key={c.id} scope="col" className={`px-3 py-2 font-semibold ${c.className}`}
                      aria-sort={sort.by === c.id ? (sort.desc ? "descending" : "ascending") : undefined}>
                      <button type="button" className="inline-flex max-w-full items-center gap-1 rounded hover:text-[var(--foreground)] focus-visible:outline focus-visible:outline-2 focus-visible:outline-[var(--focus)]"
                        onClick={() => setSort((v) => ({ by: c.id, desc: v.by === c.id ? !v.desc : false }))}>
                        <span className="truncate">{T.sub.cols[c.id]}</span>
                        {sort.by === c.id ? (sort.desc ? <ArrowDown size={12} aria-hidden /> : <ArrowUp size={12} aria-hidden />) : null}
                      </button>
                    </th>
                  ))}
                  <th scope="col" className="w-32 px-3 py-2 2xl:w-40"><span className="sr-only">{T.sub.cols.actions}</span></th>
                </tr>
              </thead>
              <tbody>
                {rows.map((s) => {
                  const status = statusOf(s);
                  return (
                    <tr key={s.id} className="border-t border-[var(--border)] align-middle hover:bg-[var(--surface-secondary)]/50" data-testid={`iptv-sub-${s.username}`}>
                      <td className="px-3 py-2">
                        <button type="button" className="block max-w-full truncate font-semibold hover:underline" data-testid={`iptv-sub-open-${s.username}`}
                          aria-label={fmt(T.sheet.open, { name: s.name || s.username })} onClick={() => { setTarget(s); sheetState.open(); }}>{s.username}</button>
                        {s.name ? <span className="block truncate text-xs text-[var(--muted)]" title={s.name}>{s.name}</span> : null}
                      </td>
                      <td className="px-3 py-2">
                        <div className="flex flex-wrap gap-1">
                          <Chip size="sm" variant="soft" color={STATUS_COLOR[status]}>{T.status[status]}</Chip>
                          {s.argosServiceId ? <Chip size="sm" variant="soft">{T.argos}</Chip> : null}
                          {s.owner ? <Chip size="sm" variant="soft" color="accent">{fmt(T.sub.ownerChip, { name: s.owner })}</Chip> : null}
                          {s.trial ? <Chip size="sm" variant="soft">{T.sub.trialChip}</Chip> : null}
                          {s.access === "inalambrico" ? <Chip size="sm" variant="soft" color="warning">{T.sub.accessWireless}</Chip> : null}
                        </div>
                      </td>
                      <td className="truncate px-3 py-2" title={pkgName(s.packageId)}>{pkgName(s.packageId) ?? <span className="text-[var(--muted)]">—</span>}</td>
                      <td className="whitespace-nowrap px-3 py-2">{s.expiresAt ? day(s.expiresAt) : <span className="text-[var(--muted)]">{T.sheet.never}</span>}</td>
                      <td className="hidden truncate px-3 py-2 xl:table-cell" title={s.zone}>{s.zone || <span className="text-[var(--muted)]">—</span>}</td>
                      <td className="hidden px-3 py-2 text-xs text-[var(--muted)] xl:table-cell">
                        <span className="block truncate">{s.lastSeen ? when(s.lastSeen) : T.sub.firstLogin}</span>
                        {s.lastIp ? <span className="block truncate">{s.lastIp}</span> : null}
                      </td>
                      <td className="px-3 py-2"><div className="flex justify-end">{rowActions(s)}</div></td>
                    </tr>
                  );
                })}
              </tbody>
            </table>
          </div>

          {/* Phones: the same rows, stacked, so nothing scrolls sideways. */}
          <ul className="flex flex-col divide-y divide-[var(--border)] rounded-2xl border border-[var(--border)] md:hidden" data-testid="iptv-subscribers-compact">
            {rows.map((s) => {
              const status = statusOf(s);
              return (
                <li key={s.id} className="flex items-start gap-2 px-3 py-2.5">
                  <div className="min-w-0 flex-1">
                    <div className="flex flex-wrap items-center gap-x-2 gap-y-1">
                      <button type="button" className="min-w-0 truncate font-semibold hover:underline"
                        aria-label={fmt(T.sheet.open, { name: s.name || s.username })} onClick={() => { setTarget(s); sheetState.open(); }}>{s.username}</button>
                      <Chip size="sm" variant="soft" color={STATUS_COLOR[status]}>{T.status[status]}</Chip>
                      {s.owner ? <Chip size="sm" variant="soft" color="accent">{fmt(T.sub.ownerChip, { name: s.owner })}</Chip> : null}
                    </div>
                    <p className="break-words text-xs text-[var(--muted)]">
                      {[s.name, pkgName(s.packageId), s.expiresAt ? `${T.sub.expires} ${day(s.expiresAt)}` : "", s.zone].filter(Boolean).join(" · ")}
                    </p>
                    <p className="text-xs text-[var(--muted)]">{s.lastSeen ? fmt(T.sub.lastSeen, { when: when(s.lastSeen) }) : T.sub.firstLogin}</p>
                  </div>
                  {rowActions(s)}
                </li>
              );
            })}
          </ul>

          <Pager page={at} pages={pages} total={sorted.length} size={size} onPage={goPage} onSize={setSize} />
          {list.length >= SUB_FETCH ? <p className="text-xs text-[var(--muted)]">{fmt(T.sub.truncated, { n: SUB_FETCH })}</p> : null}
        </>
      ) : null}

      {listsState.isOpen && target ? <SubscriberLists state={listsState} api={api} id={target.id} name={target.username} /> : null}
      {formState.isOpen ? (
        <SubscriberForm key={editing?.id ?? "new"} state={formState} api={api} catalog={catalog} editing={editing} taken={(u) => names.has(u)}
          onDone={(created) => {
            void load();
            onChange();
            if (created) {
              setAccess(accessText(created.username, created.password));
              accessState.open();
            }
          }} />
      ) : null}
      {ownerState.isOpen && target ? <HandOverForm key={target.id} state={ownerState} api={api} sub={target} onDone={() => void load()} /> : null}
      {passState.isOpen && target ? (
        <PasswordForm key={target.id} state={passState} api={api} sub={target} onDone={(password) => {
          setAccess(accessText(target.username, password));
          accessState.open();
        }} />
      ) : null}
      {accessState.isOpen ? <AccessCard state={accessState} text={access} /> : null}
      {billState.isOpen && target ? (
        <BillingDialog key={`bill-${target.id}`} state={billState} api={api} sub={target} pkg={catalog.packages.find((p) => p.id === target.packageId)}
          currency={config?.payment?.currency || "GTQ"} onChange={() => { void load(); onChange(); }} />
      ) : null}
      {sheetState.isOpen && target ? (
        <SubscriberSheet key={`sheet-${target.id}`} state={sheetState} api={api} sub={target} pkg={catalog.packages.find((p) => p.id === target.packageId)}
          currency={config?.payment?.currency || "GTQ"}
          channelName={(id) => catalog.channels.find((c) => c.serviceId === id)?.name ?? id}
          onAction={(a) => {
            if (a === "bill") billState.open();
            else if (a === "edit") { setEditing(target); formState.open(); }
            else if (a === "password") passState.open();
            else if (a === "askArgos") askState.open();
            else if (a === "link") linkState.open();
            else if (a === "remove") removeState.open();
            else void copy(playerUrls(config?.listen ?? "", host, target.username, "CONTRASEÑA").m3u);
          }} />
      ) : null}
      {target && linkState.isOpen ? <LinkForm key={`link-${target.id}`} state={linkState} api={api} sub={target} onDone={() => { void load(); onChange(); }} /> : null}
      <Confirm state={askState} title={T.sub.askArgosTitle} body={fmt(T.sub.askArgosBody, { name: target?.name || target?.username || "" })} action={T.sub.askArgosAction} danger={false}
        onConfirm={async () => {
          if (!target) return;
          await api.askArgosPassword(target.id);
          toast.success(T.sub.askArgosSent);
        }} />
      <Confirm state={removeState} title={T.sub.removeTitle} body={fmt(T.sub.removeBody, { name: target?.name || target?.username || "" })} action={T.remove}
        onConfirm={async () => {
          if (!target) return;
          await api.deleteSubscriber(target.id);
          toast.success(T.removed);
          void load();
          onChange();
        }} />
    </div>
  );
}

// ---------------------------------------------------------------------------------------------------------------
// Subscriber sheet: everything about one subscriber in one place, for the desk that answers the phone.

/** One movement of a subscriber's account, with the balance it left (positive: what the subscriber owes). */
type StatementLine = IptvMovement & { after: number };

/** The account as a bank statement: newest first, each line with the balance it left, from the balance now backwards. */
function statementLines(bill: IptvBilling): StatementLine[] {
  let after = bill.balance;
  return [...bill.movements].sort((a, b) => b.at - a.at || b.id - a.id).map((m) => {
    const line = { ...m, after };
    after -= effectOf(m);
    return line;
  });
}

function MovementAmount({ m, money }: { m: IptvMovement; money: (c: number) => string }) {
  const credit = m.kind === "pago" || m.amount < 0;
  return <span className={`shrink-0 whitespace-nowrap tabular-nums ${credit ? "text-[var(--success)]" : ""}`}>{credit ? "−" : "+"}{money(Math.abs(m.amount))}</span>;
}

function SheetFact({ label, value }: { label: string; value: string }) {
  return (
    <div className="min-w-0">
      <dt className="text-xs text-[var(--muted)]">{label}</dt>
      <dd className="truncate text-sm font-medium" title={value}>{value}</dd>
    </div>
  );
}

function SheetEmpty({ children }: { children: ReactNode }) {
  return <p className="rounded-xl bg-[var(--surface-secondary)] px-3 py-3 text-sm text-[var(--muted)]">{children}</p>;
}

/**
 * A subscriber's file: a summary, then one view per subject (statement, payments, TV devices, activity), so a long
 * history never pushes the rest out of sight.
 */
function SubscriberSheet({ state, api, sub, pkg, currency, channelName = (id) => id, onAction }: {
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

// ---------------------------------------------------------------------------------------------------------------
// Billing (subscribers Nodo bills itself)

const BILL_COLOR: Record<BillingStatus, "success" | "warning" | "danger"> = { al_dia: "success", moroso: "warning", corte: "danger" };
const PAY_METHODS: PayMethod[] = ["efectivo", "deposito", "transferencia", "tarjeta", "otro"];

function BillingDialog({ state, api, sub, pkg, currency, onChange }: {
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

/** An adjustment may be negative (a discount): "-50" is -5000 cents. */
function parseSigned(text: string): number | null {
  const v = text.trim();
  const negative = v.startsWith("-");
  const cents = parseMoney(negative ? v.slice(1) : v);
  return cents === null ? null : negative ? -cents : cents;
}

// ---------------------------------------------------------------------------------------------------------------
// Packages

function PackageForm({ state, api, catalog, editing, onDone }: {
  state: ReturnType<typeof useOverlayState>; api: IptvApi; catalog: Catalog; editing: IptvPackage | null; onDone: () => void;
}) {
  const readOnly = Boolean(editing?.argosPlanId);
  const [name, setName] = useState(editing?.name ?? "");
  const [screens, setScreens] = useState(String(editing?.screens ?? 2));
  const [devices, setDevices] = useState(editing?.maxDevices ? String(editing.maxDevices) : "");
  const [bouquets, setBouquets] = useState<number[]>(editing?.bouquets ?? []);
  const [active, setActive] = useState(editing?.active ?? true);
  const [start, setStart] = useState(editing?.startChannel ?? "");
  const [always, setAlways] = useState(Boolean(editing?.startAlways));
  const [price, setPrice] = useState(editing?.price ? (editing.price / 100).toFixed(2) : "");
  const [error, setError] = useState("");
  const [pending, setPending] = useState(false);

  const submit = async (event: FormEvent) => {
    event.preventDefault();
    const cents = price.trim() ? parseMoney(price) : 0;
    if (cents === null) {
      setError(T.bill.badAmount);
      return;
    }
    setPending(true);
    try {
      // An Argos package keeps its plan as Argos sent it: only the start channel, which is Nodo's, is saved.
      const saved = readOnly && editing ? editing
        : await api.savePackage({ ...(editing ? { id: editing.id } : {}), name: name.trim(), screens: Number.parseInt(screens, 10) || 1, maxDevices: Number.parseInt(devices, 10) || 0, bouquets, active });
      if (start !== (editing?.startChannel ?? "") || (Boolean(start) && always) !== Boolean(editing?.startAlways)) {
        await api.setPackageStart(saved.id, start, Boolean(start) && always);
      }
      if (!readOnly && cents !== (editing?.price ?? 0)) await api.setPackagePrice(saved.id, cents);
      toast.success(T.saved);
      onDone();
      state.close();
    } catch (e) {
      setError(errorText(e));
      setPending(false);
    }
  };

  return (
    <ResponsiveOverlay state={state} title={editing ? `${T.edit}: ${editing.name}` : T.pkg.add} size="xl"
      footer={<Button variant="primary" type="submit" form="iptv-pkg" isPending={pending} isDisabled={!name.trim()}>{T.save}</Button>}>
      <Form id="iptv-pkg" onSubmit={submit} className="flex flex-col gap-4" validationBehavior="aria">
        {error ? <Danger>{error}</Danger> : null}
        {readOnly ? <Alert status="accent"><Alert.Indicator /><Alert.Content><Alert.Description>{fmt(T.pkg.fromArgos, { id: editing?.argosPlanId ?? "" })}</Alert.Description></Alert.Content></Alert> : null}
        <FormSteps label={T.form.parts} steps={[
          { id: "data", title: T.form.pkgData, icon: Package, content: (
        <FormGroup title={T.form.pkgData} help={T.form.pkgDataHelp} icon={Package}>
          <Field label={T.pkg.name} value={name} onChange={setName} disabled={readOnly} testId="iptv-pkg-name" />
          {!readOnly ? <Field label={T.pkg.price} help={T.pkg.priceHelp} value={price} onChange={setPrice} mode="numeric" placeholder="0.00" testId="iptv-pkg-price" /> : null}
          <div className="sm:col-span-2">
            <SwitchField label={T.pkg.active} isSelected={active} onChange={setActive} isDisabled={readOnly} disabledReason={readOnly ? T.argos : undefined} />
          </div>
        </FormGroup>
          ) },
          { id: "screens", title: T.form.pkgScreens, icon: MonitorSmartphone, content: (
        <FormGroup title={T.form.pkgScreens} help={T.form.pkgScreensHelp} icon={MonitorSmartphone}>
          <Field label={T.pkg.screens} value={screens} onChange={setScreens} mode="numeric" disabled={readOnly} />
          <Field label={T.pkg.devices} help={T.pkg.devicesHelp} value={devices} onChange={setDevices} mode="numeric" disabled={readOnly} />
        </FormGroup>
          ) },
          { id: "channels", title: T.pkg.bouquets, icon: Layers, content: (
        <FormGroup title={T.pkg.bouquets} help={T.form.pkgChannelsHelp} icon={Layers} cols={1}>
          <Checks label={T.pkg.bouquets} disabled={readOnly} items={catalog.bouquets.map((b) => ({ id: b.id, text: b.name, hint: fmt(T.pkg.channels, { n: b.channels.length }) }))}
            selected={bouquets} onChange={setBouquets} empty={T.bq.empty} />
        </FormGroup>
          ) },
          { id: "start", title: T.form.pkgStart, icon: Tv, content: (
        <FormGroup title={T.pkg.startTitle} help={T.pkg.startHelp} icon={Tv} cols={1} testId="iptv-pkg-start">
          <Pick label={T.pkg.startChannel} value={start} onChange={setStart}
            options={[["", T.pkg.startViewer], ...catalog.channels.filter((c) => !c.hidden).map((c): [string, string] => [c.serviceId, c.name])]} />
          <SwitchField label={T.pkg.startAlways} help={T.pkg.startAlwaysHelp} isSelected={Boolean(start) && always} onChange={setAlways} isDisabled={!start} />
        </FormGroup>
          ) },
        ]} />
      </Form>
    </ResponsiveOverlay>
  );
}

/** The groups a package's IGMP profile on the OLT must allow. */
function OltGroups({ state, api, pkg }: { state: ReturnType<typeof useOverlayState>; api: IptvApi; pkg: IptvPackage }) {
  const [data, setData] = useState<PackageGroups | null>(null);
  const [error, setError] = useState("");
  useEffect(() => {
    void api.packageGroups(pkg.id).then(setData).catch((e) => setError(errorText(e)));
  }, [api, pkg.id]);
  const download = () => {
    if (!data) return;
    const url = URL.createObjectURL(new Blob([groupsCsv(data)], { type: "text/csv;charset=utf-8" }));
    const a = document.createElement("a");
    a.href = url;
    a.download = `grupos-${pkg.name.toLowerCase().replace(/[^a-z0-9]+/g, "-")}.csv`;
    a.click();
    URL.revokeObjectURL(url);
  };
  return (
    <ResponsiveOverlay state={state} title={fmt(T.pkg.oltTitle, { name: pkg.name })} size="lg"
      footer={data && data.groups.length > 0 ? <Button variant="secondary" onPress={download}><Download size={14} aria-hidden /> {T.pkg.oltCsv}</Button> : null}>
      <div className="flex flex-col gap-4" data-testid="iptv-olt">
        <p className="text-sm text-[var(--muted)]">{T.pkg.oltHelp}</p>
        {error ? <Danger>{error}</Danger> : null}
        {!data && !error ? <div className="grid place-items-center py-6"><Spinner /></div> : null}
        {data && data.groups.length === 0 ? <Alert status="warning"><Alert.Indicator /><Alert.Content><Alert.Description>{T.pkg.oltNone}</Alert.Description></Alert.Content></Alert> : null}
        {data && data.groups.length > 0 ? (
          <>
            <div className="flex flex-col gap-1">
              <div className="flex items-center justify-between">
                <span className="text-sm font-medium">{T.pkg.oltRanges}</span>
                <Button size="sm" variant="ghost" onPress={() => void copy(data.ranges.join("\n"))}><Copy size={12} aria-hidden /> {T.pkg.oltCopy}</Button>
              </div>
              <pre className="rounded-lg bg-[var(--surface-secondary)] p-3 font-mono text-xs" data-testid="iptv-olt-ranges">{data.ranges.join("\n")}</pre>
            </div>
            <div className="flex flex-col gap-1">
              <span className="text-sm font-medium">{T.pkg.oltChannels} ({data.groups.length})</span>
              <ul className="max-h-64 overflow-y-auto text-sm">
                {data.groups.map((g) => (
                  <li key={g.channel} className="flex gap-3 border-b border-[var(--border)] py-1 last:border-0">
                    <span className="min-w-0 flex-1 truncate">{g.name}</span>
                    <span className="font-mono text-xs">{g.rtp ? "rtp" : "udp"}://{g.ip}:{g.port}</span>
                  </li>
                ))}
              </ul>
            </div>
          </>
        ) : null}
        {data && data.groups.length > 0 ? (
          <div className="flex flex-col gap-1" data-testid="iptv-olt-max">
            <span className="text-sm font-medium">{fmt(T.pkg.oltMax, { n: data.maxGroups })}</span>
            <span className="text-xs text-[var(--muted)]">{T.pkg.oltMaxHelp}</span>
            {data.exceptions.length > 0 ? (
              <>
                <span className="mt-2 text-sm font-medium">{fmt(T.pkg.oltExceptions, { n: data.exceptions.length })}</span>
                <ul className="max-h-32 overflow-y-auto text-sm">
                  {data.exceptions.map((e) => (
                    <li key={e.username} className="flex gap-3 border-b border-[var(--border)] py-1 last:border-0">
                      <span className="min-w-0 flex-1 truncate">{e.name || e.username}</span>
                      <span className="font-mono text-xs">{e.screens}</span>
                    </li>
                  ))}
                </ul>
              </>
            ) : null}
          </div>
        ) : null}
        {data && data.missing.length > 0 ? (
          <Alert status="warning"><Alert.Indicator /><Alert.Content><Alert.Description>{fmt(T.pkg.oltMissing, { names: data.missing.join(", ") })}</Alert.Description></Alert.Content></Alert>
        ) : null}
      </div>
    </ResponsiveOverlay>
  );
}

function PackagesSection({ api, catalog, onChange }: { api: IptvApi; catalog: Catalog; onChange: () => void }) {
  const [editing, setEditing] = useState<IptvPackage | null>(null);
  const [target, setTarget] = useState<IptvPackage | null>(null);
  const [olt, setOlt] = useState<IptvPackage | null>(null);
  const formState = useOverlayState();
  const removeState = useOverlayState();
  const oltState = useOverlayState();
  const count = (p: IptvPackage) => new Set(p.bouquets.flatMap((id) => catalog.bouquets.find((b) => b.id === id)?.channels ?? [])).size;
  return (
    <div className="flex flex-col gap-4">
      <ListBar count={fmt(T.pkg.count, { n: catalog.packages.length })}
        action={<Button variant="primary" onPress={() => { setEditing(null); formState.open(); }}><Plus size={16} aria-hidden /> {T.pkg.add}</Button>} />
      {catalog.packages.length === 0 ? <p className="py-6 text-center text-sm text-[var(--muted)]">{T.pkg.empty}</p> : null}
      <ul className="grid gap-3 sm:grid-cols-2 xl:grid-cols-3" data-testid="iptv-packages">
        {catalog.packages.map((p) => {
          const bqs = p.bouquets.map((id) => catalog.bouquets.find((b) => b.id === id)).filter((b): b is IptvBouquet => Boolean(b));
          return (
            <li key={p.id}>
              <div className={`flex h-full flex-col rounded-2xl border bg-[var(--surface)] p-5 ${p.active ? "border-[var(--border)]" : "border-dashed border-[var(--border)] opacity-75"}`}>
                <div className="flex flex-wrap items-center gap-2">
                  <p className="min-w-0 flex-1 truncate text-lg font-bold">{p.name}</p>
                  {p.argosPlanId ? <Chip size="sm" variant="soft">{T.argos}</Chip> : null}
                  {!p.active ? <Chip size="sm" variant="soft" color="default">{T.pkg.inactive}</Chip> : null}
                </div>
                <p className="mt-3 flex items-baseline gap-1.5">
                  <span className="text-4xl font-black leading-none tabular-nums">{count(p)}</span>
                  <span className="text-sm text-[var(--muted)]">{T.pkg.channelsWord}</span>
                </p>
                <ul className="mt-4 flex flex-col gap-2 text-sm">
                  <li className="flex items-center gap-2"><Smartphone size={15} aria-hidden className="text-[var(--muted)]" />{fmt(T.pkg.screensAtOnce, { n: p.screens })}</li>
                  <li className="flex items-start gap-2">
                    <Layers size={15} aria-hidden className="mt-0.5 shrink-0 text-[var(--muted)]" />
                    <span className="flex flex-wrap gap-1">
                      {bqs.length ? bqs.map((b) => <span key={b.id} className="rounded-full bg-[var(--surface-secondary)] px-2 py-0.5 text-xs font-medium">{b.name}</span>) : <span className="text-[var(--muted)]">{T.none}</span>}
                    </span>
                  </li>
                </ul>
                <div className="mt-auto flex flex-wrap gap-1 border-t border-[var(--border)] pt-3 [margin-top:max(1rem,auto)]">
                  <Button size="sm" variant="ghost" onPress={() => { setEditing(p); formState.open(); }} aria-label={`${T.edit}: ${p.name}`}><Pencil size={14} aria-hidden /> {T.edit}</Button>
                  <span className="ml-auto">
                    <RowMenu label={fmt(T.moreFor, { name: p.name })} actions={[
                      { id: "olt", label: T.pkg.olt, icon: Network, onAction: () => { setOlt(p); oltState.open(); } },
                      !p.argosPlanId && { id: "remove", label: T.remove, icon: Trash2, danger: true, onAction: () => { setTarget(p); removeState.open(); } },
                    ]} />
                  </span>
                </div>
              </div>
            </li>
          );
        })}
      </ul>
      {oltState.isOpen && olt ? <OltGroups key={olt.id} state={oltState} api={api} pkg={olt} /> : null}
      {formState.isOpen ? <PackageForm key={editing?.id ?? "new"} state={formState} api={api} catalog={catalog} editing={editing} onDone={onChange} /> : null}
      <Confirm state={removeState} title={T.pkg.removeTitle} body={target?.name ?? ""} action={T.remove} onConfirm={async () => {
        if (!target) return;
        await api.deletePackage(target.id);
        toast.success(T.removed);
        onChange();
      }} />
    </div>
  );
}

// ---------------------------------------------------------------------------------------------------------------
// Bouquets

function BouquetForm({ state, api, catalog, editing, onDone }: {
  state: ReturnType<typeof useOverlayState>; api: IptvApi; catalog: Catalog; editing: IptvBouquet | null; onDone: () => void;
}) {
  const [name, setName] = useState(editing?.name ?? "");
  const [chans, setChans] = useState<string[]>(editing?.channels ?? []);
  const [filter, setFilter] = useState("");
  const [error, setError] = useState("");
  const [pending, setPending] = useState(false);
  const nameOf = (id: string) => catalog.channels.find((c) => c.serviceId === id)?.name ?? id;
  const inBouquet = new Set(chans);
  const available = catalog.channels.filter((c) => !inBouquet.has(c.serviceId) && (!filter || c.name.toLowerCase().includes(filter.toLowerCase())));

  const submit = async (event: FormEvent) => {
    event.preventDefault();
    setPending(true);
    try {
      await api.saveBouquet({ ...(editing ? { id: editing.id, sort: editing.sort } : {}), name: name.trim(), channels: chans });
      toast.success(T.saved);
      onDone();
      state.close();
    } catch (e) {
      setError(errorText(e));
      setPending(false);
    }
  };

  return (
    <ResponsiveOverlay state={state} title={editing ? `${T.edit}: ${editing.name}` : T.bq.add} size="lg"
      footer={<Button variant="primary" type="submit" form="iptv-bq" isPending={pending} isDisabled={!name.trim()}>{T.save}</Button>}>
      <Form id="iptv-bq" onSubmit={submit} className="flex flex-col gap-4" validationBehavior="aria">
        {error ? <Danger>{error}</Danger> : null}
        <Field label={T.bq.name} value={name} onChange={setName} testId="iptv-bq-name" />
        <div className="grid gap-4 sm:grid-cols-2">
          <div className="flex flex-col gap-1">
            <p className="text-sm font-medium">{T.bq.channels} ({chans.length})</p>
            <ol className="flex max-h-72 flex-col gap-0.5 overflow-y-auto rounded border border-[var(--border)] p-1" data-testid="iptv-bq-selected">
              {chans.map((id, i) => (
                <li key={id} className="flex items-center gap-1 text-sm">
                  <span className="w-6 text-right text-xs tabular-nums text-[var(--muted)]">{i + 1}</span>
                  <span className="min-w-0 flex-1 truncate">{nameOf(id)}</span>
                  <Button isIconOnly size="sm" variant="ghost" aria-label={`${T.bq.up}: ${nameOf(id)}`} isDisabled={i === 0} onPress={() => setChans(move(chans, i, -1))}><ArrowUp size={12} /></Button>
                  <Button isIconOnly size="sm" variant="ghost" aria-label={`${T.bq.down}: ${nameOf(id)}`} isDisabled={i === chans.length - 1} onPress={() => setChans(move(chans, i, 1))}><ArrowDown size={12} /></Button>
                  <Button isIconOnly size="sm" variant="ghost" aria-label={`${T.remove}: ${nameOf(id)}`} onPress={() => setChans(chans.filter((x) => x !== id))}><Trash2 size={12} /></Button>
                </li>
              ))}
            </ol>
          </div>
          <div className="flex flex-col gap-1">
            <div className="flex items-center justify-between">
              <p className="text-sm font-medium">{T.bq.available}</p>
              <Button size="sm" variant="ghost" isDisabled={available.length === 0} onPress={() => setChans([...chans, ...available.map((c) => c.serviceId)])}>{T.bq.all}</Button>
            </div>
            <Input aria-label={T.bq.filter} placeholder={T.bq.filter} value={filter} onChange={(e) => setFilter(e.target.value)} />
            <ul className="flex max-h-64 flex-col gap-0.5 overflow-y-auto rounded border border-[var(--border)] p-1">
              {available.map((c) => (
                <li key={c.serviceId}>
                  <button type="button" className="flex w-full items-center gap-2 rounded px-1 py-0.5 text-left text-sm hover:bg-[var(--surface-secondary)]"
                    onClick={() => setChans([...chans, c.serviceId])}>
                    <Plus size={12} aria-hidden />
                    <span className="truncate">{c.name}</span>
                    {c.hidden ? <span className="ml-auto text-xs text-[var(--muted)]">{T.ch.hidden}</span> : null}
                  </button>
                </li>
              ))}
            </ul>
          </div>
        </div>
      </Form>
    </ResponsiveOverlay>
  );
}

function BouquetsSection({ api, catalog, onChange }: { api: IptvApi; catalog: Catalog; onChange: () => void }) {
  const [editing, setEditing] = useState<IptvBouquet | null>(null);
  const [target, setTarget] = useState<IptvBouquet | null>(null);
  const formState = useOverlayState();
  const removeState = useOverlayState();
  return (
    <div className="flex flex-col gap-4">
      <ListBar count={fmt(T.bq.count, { n: catalog.bouquets.length })}
        action={<Button variant="primary" onPress={() => { setEditing(null); formState.open(); }}><Plus size={16} aria-hidden /> {T.bq.add}</Button>} />
      {catalog.bouquets.length === 0 ? <p className="py-6 text-center text-sm text-[var(--muted)]">{T.bq.empty}</p> : null}
      <ul className="grid gap-3 sm:grid-cols-2 xl:grid-cols-3" data-testid="iptv-bouquets">
        {catalog.bouquets.map((b) => {
          const chans = b.channels.map((id) => catalog.channels.find((c) => c.serviceId === id)).filter((c): c is IptvChannel => Boolean(c));
          const inPackages = catalog.packages.filter((p) => p.bouquets.includes(b.id));
          return (
            <li key={b.id}>
              <div className="flex h-full flex-col gap-4 rounded-2xl border border-[var(--border)] bg-[var(--surface)] p-5 transition-colors hover:border-[color-mix(in_oklab,var(--accent)_50%,var(--border))]">
                <div className="flex items-start gap-2">
                  <div className="min-w-0 flex-1">
                    <p className="truncate text-lg font-bold">{b.name}</p>
                    <p className="text-sm text-[var(--muted)]">{fmt(T.pkg.channels, { n: b.channels.length })}</p>
                  </div>
                  <Button isIconOnly size="sm" variant="ghost" aria-label={`${T.edit}: ${b.name}`} onPress={() => { setEditing(b); formState.open(); }}><Pencil size={14} /></Button>
                  <RowMenu label={fmt(T.moreFor, { name: b.name })} actions={[
                    { id: "remove", label: T.remove, icon: Trash2, danger: true, onAction: () => { setTarget(b); removeState.open(); } },
                  ]} />
                </div>
                <div className="flex items-center">
                  <div className="flex -space-x-2">
                    {chans.slice(0, 7).map((c) => <ChannelAvatar key={c.serviceId} name={c.name} logo={c.logo} size={34} ring />)}
                  </div>
                  {chans.length > 7 ? <span className="ml-2 text-xs font-semibold text-[var(--muted)]">+{chans.length - 7}</span> : null}
                </div>
                <p className="mt-auto text-xs text-[var(--muted)]">
                  {inPackages.length ? fmt(T.bq.inPackages, { names: inPackages.map((p) => p.name).join(", ") }) : T.bq.inNoPackage}
                </p>
              </div>
            </li>
          );
        })}
      </ul>
      {formState.isOpen ? <BouquetForm key={editing?.id ?? "new"} state={formState} api={api} catalog={catalog} editing={editing} onDone={onChange} /> : null}
      <Confirm state={removeState} title={T.bq.removeTitle} body={target?.name ?? ""} action={T.remove} onConfirm={async () => {
        if (!target) return;
        await api.deleteBouquet(target.id);
        toast.success(T.removed);
        onChange();
      }} />
    </div>
  );
}

// ---------------------------------------------------------------------------------------------------------------
// Quality of the TVs (QoE), from each TV's network report

const QUALITY_BG = { bad: "bg-[var(--danger)]", fair: "bg-[var(--warning)]", good: "bg-[var(--success)]" } as const;
const QUALITY_ORDER = ["bad", "fair", "good"] as const; // bad on the baseline: the part to compare day to day

/** The colour key for the quality charts: a dot and its words, never colour alone. */
function QualityLegend() {
  return (
    <ul className="flex flex-wrap gap-x-4 gap-y-1 text-xs text-[var(--muted)]">
      {QUALITY_ORDER.map((q) => (
        <li key={q} className="flex items-center gap-1.5"><span className={`size-2.5 rounded-sm ${QUALITY_BG[q]}`} aria-hidden />{T.dev.net.quality[q]}</li>
      ))}
    </ul>
  );
}

/** Segments of a stacked bar, 2px apart; empty ones are left out. */
function QualitySegments({ c, vertical }: { c: { good: number; fair: number; bad: number }; vertical: boolean }) {
  return (
    <>
      {QUALITY_ORDER.filter((q) => c[q] > 0).map((q) => (
        <span key={q} className={`${QUALITY_BG[q]} ${vertical ? "w-full" : "h-full"}`} style={{ flex: `${c[q]} 0 0` }} />
      ))}
    </>
  );
}

const dayLabel = (day: string, opts: Intl.DateTimeFormatOptions) => new Date(`${day}T12:00:00`).toLocaleDateString("es", opts);

/** The days of the history as stacked columns, with the counts of a day on hover or focus. */
function QualityDays({ days }: { days: QualityDay[] }) {
  const Q = T.dev.quality;
  const [hover, setHover] = useState<number | null>(null);
  const top = Math.max(1, ...days.map((d) => d.good + d.fair + d.bad));
  const shown = hover === null ? null : days[hover]!;
  const every = days.length > 31 ? 7 : days.length > 14 ? 2 : 1;
  return (
    <div className="flex flex-col gap-2">
      <p className="text-right text-[10px] tabular-nums text-[var(--muted)]" aria-hidden>{fmt(Q.dayTotal, { n: top })}</p>
      <div className="relative -mt-1.5 h-36" onMouseLeave={() => setHover(null)}>
        <div className="absolute inset-x-0 top-0 border-t border-dashed border-[var(--border)]" aria-hidden />
        <div className="absolute inset-0 flex items-end gap-1 border-b border-[var(--border)]">
          {days.map((d, i) => {
            const total = d.good + d.fair + d.bad;
            return (
              <button
                key={d.day}
                type="button"
                className="flex h-full min-w-0 flex-1 items-end rounded-sm outline-offset-2 focus-visible:outline-2"
                onMouseEnter={() => setHover(i)}
                onFocus={() => setHover(i)}
                onBlur={() => setHover(null)}
                aria-label={`${dayLabel(d.day, { weekday: "long", day: "numeric", month: "long" })}: ${QUALITY_ORDER.map((q) => `${d[q]} ${T.dev.net.quality[q]}`).join(", ")}`}
              >
                {total > 0 ? (
                  <span className={`flex w-full flex-col-reverse gap-[2px] overflow-hidden rounded-t ${hover === i ? "opacity-100" : hover === null ? "" : "opacity-60"}`} style={{ height: `${(total / top) * 100}%` }}>
                    <QualitySegments c={d} vertical />
                  </span>
                ) : null}
              </button>
            );
          })}
        </div>
        {shown ? (
          <div
            className="pointer-events-none absolute z-10 -translate-x-1/2 rounded-lg border border-[var(--border)] bg-[var(--surface)] px-3 py-2 text-xs shadow-lg"
            style={{ left: `${((hover! + 0.5) / days.length) * 100}%`, bottom: "100%", minWidth: "12rem" }}
            role="status"
          >
            <p className="font-semibold">{dayLabel(shown.day, { weekday: "short", day: "numeric", month: "short" })}</p>
            {QUALITY_ORDER.map((q) => (
              <p key={q} className="flex items-center gap-1.5"><span className={`size-2 rounded-sm ${QUALITY_BG[q]}`} aria-hidden /><span className="flex-1 whitespace-nowrap">{T.dev.net.quality[q]}</span><span className="tabular-nums">{shown[q]}</span></p>
            ))}
          </div>
        ) : null}
      </div>
      <div className="flex gap-1 text-center text-[10px] tabular-nums text-[var(--muted)]" aria-hidden>
        {days.map((d, i) => (
          <span key={d.day} className="min-w-0 flex-1 truncate">{i === days.length - 1 ? Q.today : i % every === (days.length - 1) % every ? dayLabel(d.day, { day: "numeric" }) : ""}</span>
        ))}
      </div>
    </div>
  );
}

/** The quality history: the days as columns and the zones, the most troubled first, each with a table view. */
const hoursText = (h: number) => (h < 1 ? `${Math.round(h * 60)} min` : `${h.toLocaleString("es", { maximumFractionDigits: h < 10 ? 1 : 0 })} ${T.audience.hoursShort}`);

/** Who watches now, refreshed every 10 seconds: everyone, the homes, and each channel with how it is received. */
function LiveAudienceCard({ api }: { api: IptvApi }) {
  const A = T.audience;
  const [live, setLive] = useState<LiveAudience | null>(null);
  useEffect(() => {
    let on = true;
    const load = () => api.liveAudience().then((v) => on && setLive(v), () => undefined);
    void load();
    const timer = window.setInterval(load, 10_000);
    return () => { on = false; window.clearInterval(timer); };
  }, [api]);
  if (!live) return null;
  const top = Math.max(1, ...live.channels.map((c) => c.viewers));
  const many = live.channels.filter((c, i) => i < 10 || c.viewers > 1);
  const rest = live.channels.length - many.length;
  const label = (kind: string) => (A.kinds as Record<string, string>)[kind] ?? kind;
  // One way of watching: just its name; several: how many each.
  const kinds = (k: Record<string, number>) => {
    const list = Object.entries(k).sort((a, b) => b[1] - a[1]);
    return list.length === 1 ? label(list[0]![0]) : list.map(([kind, n]) => `${n} ${label(kind)}`).join(" · ");
  };
  return (
    <section className="flex flex-col gap-3 rounded-2xl border border-[var(--border)] bg-[var(--surface)] p-4 sm:p-5" data-testid="iptv-audience-now">
      <div className="flex flex-wrap items-baseline justify-between gap-2">
        <h3 className="flex items-center gap-2 font-semibold">
          <span className="relative flex size-2.5" aria-hidden>
            {live.viewers ? <span className="absolute inline-flex size-full animate-ping rounded-full bg-[var(--success)] opacity-60" /> : null}
            <span className={`relative inline-flex size-2.5 rounded-full ${live.viewers ? "bg-[var(--success)]" : "bg-[var(--muted)]"}`} />
          </span>
          {A.now}
        </h3>
        <span className="text-xs text-[var(--muted)]">{A.nowHelp}</span>
      </div>
      {live.viewers === 0 ? <p className="text-sm text-[var(--muted)]">{A.nowNobody}</p> : (
        <div className="grid gap-4 sm:grid-cols-[10rem_1fr]">
          <div>
            <p className="text-4xl font-bold tabular-nums" aria-live="polite">{live.viewers}</p>
            <p className="text-sm text-[var(--muted)]">{live.viewers === 1 ? A.nowViewer : A.nowViewers} · {live.subscribers === 1 ? A.nowHome : fmt(A.nowHomes, { n: live.subscribers })}</p>
          </div>
          <ul className="flex flex-col gap-2">
            {many.map((c) => (
              <li key={c.channel} className="grid grid-cols-[minmax(0,10rem)_1fr_auto] items-center gap-3 text-sm">
                <span className="truncate font-medium" title={c.name}>{c.name}</span>
                <span className="h-2 rounded-full bg-[var(--surface-secondary)]" aria-hidden>
                  <span className="block h-full rounded-full bg-[var(--accent)] transition-[width] duration-500" style={{ width: `${Math.max(4, (c.viewers / top) * 100)}%` }} />
                </span>
                <span className="text-right text-xs tabular-nums text-[var(--muted)]" title={kinds(c.kinds)}><span className="font-semibold text-[var(--foreground)]">{c.viewers}</span> · {kinds(c.kinds)}</span>
              </li>
            ))}
            {rest > 0 ? <li className="text-xs text-[var(--muted)]">{fmt(A.nowMore, { n: rest })}</li> : null}
          </ul>
        </div>
      )}
    </section>
  );
}

/** Who watched what: hours by channel, the most at once, the hours of the day, and the channels nobody watched. */
function AudienceSection({ api }: { api: IptvApi }) {
  const A = T.audience;
  const [days, setDays] = useState("7");
  const [rep, setRep] = useState<AudienceReport | null>(null);
  const [failed, setFailed] = useState<ReturnType<typeof problemOf> | null>(null);
  const [hour, setHour] = useState<number | null>(null);
  const load = useCallback(async () => {
    try {
      setRep(await api.audience(Number(days)));
      setFailed(null);
    } catch (e) {
      setFailed(problemOf(e));
    }
  }, [api, days]);
  useEffect(() => { setRep(null); void load(); }, [load]);

  if (rep === null) return failed ? <ErrorView title={T.loadFailed} problem={failed} onRetry={load} /> : <LoadingView rows={4} />;
  const top = Math.max(0.001, ...rep.channels.map((c) => c.hours));
  const hourTop = Math.max(0.001, ...rep.byHour);
  const shown = rep.channels.slice(0, 15);
  return (
    <div className="flex flex-col gap-4" data-testid="iptv-audience">
      <LiveAudienceCard api={api} />
      {/* The report's period, with where its count starts, heads what follows. */}
      <div className="flex flex-wrap items-end justify-between gap-3 rounded-2xl border border-[var(--border)] bg-[var(--surface)] p-4">
        <div className="min-w-0">
          <h3 className="font-semibold">{A.report}</h3>
          <p className="text-xs text-[var(--muted)]">{rep.since ? fmt(A.since, { day: dayLabel(rep.since, { day: "numeric", month: "long" }) }) : A.reportHelp}</p>
        </div>
        <div className="w-44"><Pick label={A.period} value={days} onChange={setDays} options={["7", "30", "90"].map((n) => [n, fmt(A.days, { n })])} /></div>
      </div>
      {rep.channels.length === 0 ? <EmptyView icon={ChartColumn} title={A.empty} text={A.emptyHelp} /> : (
        <>
          <div className="grid gap-3 [grid-template-columns:repeat(auto-fill,minmax(11rem,1fr))]">
            <div className="flex min-w-0 items-center gap-3 rounded-2xl border border-[var(--border)] bg-[var(--surface)] px-3.5 py-3">
              <span className="grid size-10 shrink-0 place-items-center rounded-xl bg-[var(--surface-secondary)] text-[var(--muted)]"><Clock size={18} aria-hidden /></span>
              <span className="flex min-w-0 flex-col">
                <span className="text-2xl font-bold leading-tight tabular-nums">{hoursText(rep.hours)}</span>
                <span className="truncate text-xs text-[var(--muted)]">{A.hours}</span>
              </span>
            </div>
            <Kpi icon={Users} label={A.peak} value={rep.peak} tone="accent" />
            <Kpi icon={Radio} label={A.watched} value={rep.channels.length} />
            <Kpi icon={TriangleAlert} label={A.unwatched} value={rep.unwatched.length} tone="warning" />
          </div>
          <div className="grid gap-4 lg:grid-cols-[3fr_2fr]">
            <section className="flex flex-col gap-3 rounded-2xl border border-[var(--border)] bg-[var(--surface)] p-4 sm:p-5">
              <div>
                <h3 className="font-semibold">{A.top}</h3>
                <p className="text-xs text-[var(--muted)]">{A.topHelp}</p>
              </div>
              <ol className="flex flex-col gap-2.5" data-testid="iptv-audience-top">
                {shown.map((c, i) => (
                  <li key={c.channel} className="flex flex-col gap-1">
                    <div className="flex items-baseline justify-between gap-2 text-sm">
                      <span className="truncate"><span className="mr-2 tabular-nums text-[var(--muted)]">{i + 1}</span><span className="font-medium">{c.name}</span></span>
                      <span className="shrink-0 text-xs tabular-nums text-[var(--muted)]">
                        {hoursText(c.hours)} · {Math.round(c.share * 100)} % · {fmt(A.peakLine, { n: c.peak })}
                      </span>
                    </div>
                    <div className="h-2 rounded-full bg-[var(--surface-secondary)]" aria-hidden>
                      <div className="h-full rounded-full bg-[var(--accent)]" style={{ width: `${Math.max(2, (c.hours / top) * 100)}%` }} />
                    </div>
                  </li>
                ))}
              </ol>
              <details className="text-xs">
                <summary className="cursor-pointer text-[var(--muted)]">{A.asTable}</summary>
                <table className="mt-2 w-full tabular-nums">
                  <thead className="text-left text-[var(--muted)]"><tr><th className="font-medium">{A.channel}</th><th className="text-right font-medium">{A.hours}</th><th className="text-right font-medium">{A.share}</th><th className="text-right font-medium">{A.peak}</th></tr></thead>
                  <tbody>{rep.channels.map((c) => <tr key={c.channel}><td>{c.name}</td><td className="text-right">{hoursText(c.hours)}</td><td className="text-right">{Math.round(c.share * 100)} %</td><td className="text-right">{c.peak}</td></tr>)}</tbody>
                </table>
              </details>
            </section>
            <div className="flex flex-col gap-4">
              <section className="flex flex-col gap-3 rounded-2xl border border-[var(--border)] bg-[var(--surface)] p-4 sm:p-5">
                <div>
                  <h3 className="font-semibold">{A.byHour}</h3>
                  <p className="text-xs text-[var(--muted)]">{A.byHourHelp}</p>
                </div>
                <div className="relative h-28" onMouseLeave={() => setHour(null)} data-testid="iptv-audience-hours">
                  <div className="absolute inset-0 flex items-end gap-[2px] border-b border-[var(--border)]">
                    {rep.byHour.map((v, h) => (
                      <button
                        key={h}
                        type="button"
                        className="flex h-full min-w-0 flex-1 items-end outline-offset-2 focus-visible:outline-2"
                        onMouseEnter={() => setHour(h)}
                        onFocus={() => setHour(h)}
                        onBlur={() => setHour(null)}
                        aria-label={fmt(A.hourTip, { h, n: v.toLocaleString("es", { maximumFractionDigits: 1 }) })}
                      >
                        {v > 0 ? <span className={`w-full rounded-t bg-[var(--accent)] ${hour === null || hour === h ? "" : "opacity-50"}`} style={{ height: `${Math.max(3, (v / hourTop) * 100)}%` }} /> : null}
                      </button>
                    ))}
                  </div>
                  {hour !== null ? (
                    <div className="pointer-events-none absolute z-10 -translate-x-1/2 rounded-lg border border-[var(--border)] bg-[var(--surface)] px-3 py-1.5 text-xs shadow-lg" style={{ left: `${((hour + 0.5) / 24) * 100}%`, bottom: "100%" }} role="status">
                      {fmt(A.hourTip, { h: hour, n: rep.byHour[hour]!.toLocaleString("es", { maximumFractionDigits: 1 }) })}
                    </div>
                  ) : null}
                </div>
                <div className="flex justify-between text-[10px] tabular-nums text-[var(--muted)]" aria-hidden>{[0, 6, 12, 18, 23].map((h) => <span key={h}>{h}:00</span>)}</div>
              </section>
              {rep.unwatched.length ? (
                <section className="flex flex-col gap-2 rounded-2xl border border-[var(--border)] bg-[var(--surface)] p-4 sm:p-5" data-testid="iptv-audience-unwatched">
                  <h3 className="font-semibold">{A.noneWatched}</h3>
                  <p className="text-xs text-[var(--muted)]">{A.noneWatchedHelp}</p>
                  <ul className="flex flex-wrap gap-1.5">{rep.unwatched.map((n) => <li key={n} className="rounded-full border border-[var(--border)] px-2.5 py-0.5 text-xs">{n}</li>)}</ul>
                </section>
              ) : null}
            </div>
          </div>
        </>
      )}
    </div>
  );
}

function QualityHistoryView({ api }: { api: IptvApi }) {
  const Q = T.dev.quality;
  const [days, setDays] = useState("14");
  const [h, setH] = useState<QualityHistory | null>(null);
  useEffect(() => {
    let live = true;
    api.qualityHistory(Number(days)).then((v) => live && setH(v), () => live && setH({ days: [], zones: [] }));
    return () => { live = false; };
  }, [api, days]);
  if (!h) return <LoadingView rows={2} />;
  const empty = h.days.every((d) => d.good + d.fair + d.bad === 0);
  return (
    <>
    {h.worse?.length ? (
      <section className="flex gap-3 rounded-xl border border-[var(--danger)] bg-[color-mix(in_srgb,var(--danger)_8%,transparent)] p-4" role="alert" data-testid="iptv-quality-worse">
        <TriangleAlert className="mt-0.5 size-5 shrink-0 text-[var(--danger)]" aria-hidden />
        <div className="flex flex-col gap-1 text-sm">
          <h3 className="font-semibold">{Q.worseTitle}</h3>
          {h.worse.map((z) => (
            <p key={z.zone}>{fmt(Q.worseLine, { zone: z.zone, bad: z.badTvs, tvs: z.tvs, before: Math.round(z.before * 100) })}</p>
          ))}
          <p className="text-[var(--muted)]">{Q.worseHelp}</p>
        </div>
      </section>
    ) : null}
    <section className="flex flex-col gap-3 rounded-2xl border border-[var(--border)] bg-[var(--surface)] p-4 sm:p-5" data-testid="iptv-quality-history">
      <div className="flex flex-wrap items-end justify-between gap-3">
        <div>
          <h3 className="font-semibold">{Q.history}</h3>
          <p className="text-xs text-[var(--muted)]">{Q.historyHelp}</p>
        </div>
        <div className="w-36"><Pick label={Q.period} value={days} onChange={setDays} options={["7", "14", "30", "60"].map((n) => [n, fmt(Q.days, { n })])} /></div>
      </div>
      {empty ? <p className="text-sm text-[var(--muted)]">{Q.noHistory}</p> : (
        <>
          <QualityLegend />
          <div className="grid gap-6 lg:grid-cols-[3fr_2fr]">
            <div className="flex flex-col gap-2">
              <QualityDays days={h.days} />
              <details className="text-xs">
                <summary className="cursor-pointer text-[var(--muted)]">{Q.asTable}</summary>
                <table className="mt-2 w-full tabular-nums">
                  <thead className="text-left text-[var(--muted)]"><tr><th className="font-medium">{Q.day}</th>{QUALITY_ORDER.map((q) => <th key={q} className="text-right font-medium">{T.dev.net.quality[q]}</th>)}</tr></thead>
                  <tbody>{h.days.map((d) => <tr key={d.day}><td>{dayLabel(d.day, { weekday: "short", day: "numeric", month: "short" })}</td>{QUALITY_ORDER.map((q) => <td key={q} className="text-right">{d[q]}</td>)}</tr>)}</tbody>
                </table>
              </details>
            </div>
            <div className="flex flex-col gap-2">
              <div>
                <h4 className="text-sm font-semibold">{Q.zones}</h4>
                <p className="text-xs text-[var(--muted)]">{Q.zonesHelp}</p>
              </div>
              <ul className="flex flex-col gap-2.5" data-testid="iptv-quality-zones">
                {h.zones.map((z) => (
                  <li key={z.zone} className="flex flex-col gap-1">
                    <div className="flex items-baseline justify-between gap-2 text-sm">
                      <span className="truncate font-medium">{z.zone || Q.noZone}</span>
                      <span className="shrink-0 text-xs tabular-nums text-[var(--muted)]">
                        {[z.bad ? `${z.bad} ${T.dev.net.quality.bad.toLowerCase()}` : "", z.fair ? `${z.fair} ${T.dev.net.quality.fair.toLowerCase()}` : "", fmt(Q.zoneTvs, { n: z.tvs })].filter(Boolean).join(" · ")}
                      </span>
                    </div>
                    <span className="flex h-2 w-full gap-[2px] overflow-hidden rounded" aria-hidden><QualitySegments c={z} vertical={false} /></span>
                  </li>
                ))}
              </ul>
            </div>
          </div>
        </>
      )}
    </section>
    </>
  );
}

/** The first letter in capitals: a list of issues read as a sentence. */
const sentence = (s: string) => s.charAt(0).toUpperCase() + s.slice(1);

function QualitySection({ api }: { api: IptvApi }) {
  const Q = T.dev.quality;
  const [devices, setDevices] = useState<IptvDevice[] | null>(null);
  const [failed, setFailed] = useState<ReturnType<typeof problemOf> | null>(null);
  const [link, setLink] = useState("");
  const load = useCallback(async () => {
    try {
      setDevices(await api.devices());
      setFailed(null);
    } catch (e) {
      setFailed(problemOf(e));
    }
  }, [api]);
  useEffect(() => {
    void load();
    const timer = window.setInterval(() => void load(), 60_000);
    return () => window.clearInterval(timer);
  }, [load]);

  if (devices === null) return failed ? <ErrorView title={T.loadFailed} problem={failed} onRetry={load} /> : <LoadingView rows={4} />;
  const all = qualityRows(devices);
  const rows = all.filter((r) => !link || (link === "inalambrico") === (r.device.link === "inalambrico"));
  const count = (q: QualityRow["quality"]) => rows.filter((r) => r.quality === q).length;
  const QUALITY_TONE = { bad: "danger", fair: "warning", good: "success", none: undefined } as const;
  return (
    <div className="flex flex-col gap-4">
      <p className="max-w-2xl text-sm text-[var(--muted)]">{Q.intro}</p>
      <div className="flex flex-wrap items-end gap-3">
        <div className="grid flex-1 gap-2 [grid-template-columns:repeat(auto-fill,minmax(7.5rem,1fr))]" data-testid="iptv-quality-kpis">
          {(["bad", "fair", "good", "none"] as const).map((q) => (
            <Kpi key={q} label={q === "none" ? Q.none : T.dev.net.quality[q]} value={count(q)} tone={QUALITY_TONE[q]} />
          ))}
        </div>
        <div className="w-48"><Pick label={Q.link} value={link} onChange={setLink} options={[["", Q.all], ["fibra", Q.fibra], ["inalambrico", Q.wireless]]} /></div>
      </div>
      <QualityHistoryView api={api} />
      {rows.length === 0 ? <EmptyView icon={Network} title={Q.empty} /> : (
        <ul className="flex flex-col gap-2" data-testid="iptv-quality">
          {rows.map(({ device: d, quality, stale }) => {
            const wireless = d.link === "inalambrico";
            const issues = d.net ? netIssues(d.net) : [];
            const advice = d.net ? Q.advice[netAdvice(d.net, wireless)] : "";
            return (
              <li key={d.id} className="rounded-xl border border-[var(--border)] px-4 py-3">
                <div className="flex flex-wrap items-center gap-2 text-sm">
                  <span className="font-semibold">{d.subscriberName || d.username || d.label || d.code}</span>
                  <span className="min-w-0 max-w-full truncate text-xs text-[var(--muted)]" title={d.model}>
                    {[d.room ? fmt(T.dev.roomShort, { room: d.room }) : d.label, T.dev.kinds[d.kind] ?? d.kind, d.model].filter(Boolean).join(" · ")}
                  </span>
                  <Chip size="sm" variant="soft">{wireless ? Q.wireless : Q.fibra}</Chip>
                  {stale ? <Chip size="sm" variant="soft" color="default">{Q.stale}</Chip> : null}
                </div>
                {d.net ? <NetLine net={d.net} /> : <p className="text-xs text-[var(--muted)]">{Q.noneHelp}</p>}
                {quality !== "good" && issues.length ? (
                  <p className="mt-1 text-sm"><span className="font-medium">{sentence(issues.map((i) => Q.issues[i]).join(", "))}.</span> {advice}</p>
                ) : null}
              </li>
            );
          })}
        </ul>
      )}
    </div>
  );
}

// ---------------------------------------------------------------------------------------------------------------
// Messages on the TVs

/** A unix time as the value of a datetime-local input, and back (0 when empty). */
const toLocalInput = (unix?: number) => {
  if (!unix) return "";
  const d = new Date(unix * 1000);
  const p = (n: number) => String(n).padStart(2, "0");
  return `${d.getFullYear()}-${p(d.getMonth() + 1)}-${p(d.getDate())}T${p(d.getHours())}:${p(d.getMinutes())}`;
};
const fromLocalInput = (v: string) => (v ? Math.floor(new Date(v).getTime() / 1000) || 0 : 0);

function messageState(m: IptvMessage, now = new Date()): "on" | "scheduled" | "paused" | "ended" {
  const u = now.getTime() / 1000;
  if (!m.active) return "paused";
  if ((m.ends && u >= m.ends) || (m.kind === "evento" && u > (m.eventAt ?? 0) + 3600)) return "ended";
  return messageLive(m, now) ? "on" : "scheduled";
}

const MESSAGE_COLOR = { on: "success", scheduled: "accent", paused: "default", ended: "default" } as const;

/** The TV screen in small: nine places to pick (the sides, the corners, the middle), the one picked lit as the TV
 * will show it. Arrow keys move between them, as in a radio group. */
function PlacePicker({ value, onChange }: { value: MessagePosition; onChange: (v: MessagePosition) => void }) {
  const M = T.msg;
  const cells = useRef<Array<HTMLButtonElement | null>>([]);
  const move = (event: React.KeyboardEvent, i: number) => {
    const step = { ArrowLeft: -1, ArrowRight: 1, ArrowUp: -3, ArrowDown: 3 }[event.key];
    if (step === undefined) return;
    const next = i + step;
    if (next < 0 || next > 8 || (Math.abs(step) === 1 && Math.floor(next / 3) !== Math.floor(i / 3))) return;
    const p = MESSAGE_POSITIONS[next];
    if (!p) return;
    event.preventDefault();
    onChange(p);
    cells.current[next]?.focus();
  };
  return (
    <div className="flex flex-col gap-2">
      <Label id="iptv-msg-place-label">{M.position}</Label>
      <div role="radiogroup" aria-labelledby="iptv-msg-place-label" data-testid="iptv-msg-place"
        className="grid aspect-video w-full max-w-[15rem] grid-cols-3 grid-rows-3 gap-1.5 rounded-xl border-[6px] border-[var(--foreground)] bg-[var(--surface-secondary)] p-1.5">
        {MESSAGE_POSITIONS.map((p, i) => {
          const on = value === p;
          return (
            <button key={p} ref={(el) => { cells.current[i] = el; }} type="button" role="radio" aria-checked={on} aria-label={M.positions[p]}
              title={M.positions[p]} tabIndex={on ? 0 : -1} onClick={() => onChange(p)} onKeyDown={(e) => move(e, i)}
              className={`rounded-md outline-offset-2 transition-colors focus-visible:outline-2 focus-visible:outline-[var(--accent)] ${on ? "bg-[var(--accent)]" : "bg-[var(--surface)] hover:bg-[color-mix(in_oklab,var(--accent)_25%,var(--surface))]"}`} />
          );
        })}
      </div>
      <p className="text-xs text-[var(--muted)]"><span className="font-medium text-[var(--foreground)]">{M.positions[value]}</span> · {M.positionHelp}</p>
    </div>
  );
}

function MessageForm({ state, api, catalog, editing, onDone }: {
  state: ReturnType<typeof useOverlayState>; api: IptvApi; catalog: Catalog; editing: IptvMessage | null; onDone: () => void;
}) {
  const M = T.msg;
  const [kind, setKind] = useState<MessageKind>(editing?.kind ?? "recordatorio");
  const [title, setTitle] = useState(editing?.title ?? "");
  const [text, setText] = useState(editing?.text ?? "");
  const [channel, setChannel] = useState(editing?.channel ?? "");
  const [eventAt, setEventAt] = useState(toLocalInput(editing?.eventAt));
  const [target, setTarget] = useState<MessageTarget>(editing?.target ?? "todos");
  const [value, setValue] = useState(editing?.targetValue ?? "");
  const [startAt, setStartAt] = useState(Boolean(editing?.starts)); // false: it begins as soon as it is saved
  const [starts, setStarts] = useState(toLocalInput(editing?.starts));
  const [seconds, setSeconds] = useState(editing?.seconds ? String(editing.seconds) : "");
  const [place, setPlace] = useState<MessagePosition | "">(editing?.position ?? "");
  const [ends, setEnds] = useState(toLocalInput(editing?.ends));
  const [from, setFrom] = useState(editing?.from ?? "");
  const [to, setTo] = useState(editing?.to ?? "");
  const [perDay, setPerDay] = useState(String(editing?.maxPerDay || 1));
  const [once, setOnce] = useState(Boolean(editing?.once));
  const [kids, setKids] = useState(Boolean(editing?.kids));
  const [active, setActive] = useState(editing?.active ?? true);
  const [error, setError] = useState("");
  const [pending, setPending] = useState(false);
  // The picture: what is shown (the saved one, or the one just picked) and whether it changed.
  const [image, setImage] = useState("");
  const [imageChanged, setImageChanged] = useState(false);
  const imageInput = useRef<HTMLInputElement>(null);
  useEffect(() => {
    if (editing?.image) api.messageImage(editing.id).then(setImage, () => undefined);
  }, [api, editing]);
  const pickImage = (f?: File) => {
    if (!f) return;
    if (f.size > 8 << 20) {
      setError(M.imageTooBig);
      return;
    }
    const reader = new FileReader();
    reader.onload = () => { setImage(String(reader.result)); setImageChanged(true); setError(""); };
    reader.readAsDataURL(f);
  };

  const submit = async (event: FormEvent) => {
    event.preventDefault();
    if (kind === "evento" && (!channel || !eventAt)) {
      setError(M.needEvent);
      return;
    }
    if (startAt && !starts) {
      setError(M.needStart);
      return;
    }
    const secs = seconds.trim() ? Number.parseInt(seconds, 10) : 0;
    if (kind === "banner" && seconds.trim() && !(secs >= 3 && secs <= 600)) {
      setError(M.secondsBad);
      return;
    }
    setPending(true);
    try {
      const saved = await api.saveMessage({
        ...(editing ? { id: editing.id } : {}), kind, title: title.trim(), text: text.trim(), target, targetValue: target === "todos" ? "" : value.trim(),
        channel: kind === "evento" ? channel : "", eventAt: kind === "evento" ? fromLocalInput(eventAt) : 0,
        starts: startAt ? fromLocalInput(starts) : 0, ends: fromLocalInput(ends), from, to,
        seconds: kind === "banner" ? secs : 0, position: kind === "banner" || kind === "recordatorio" ? place || undefined : undefined, maxPerDay: once ? 1 : Number.parseInt(perDay, 10) || 1, once, kids, active,
      });
      if (imageChanged) {
        try {
          if (image) await api.saveMessageImage(saved.id, image);
          else if (editing?.image) await api.deleteMessageImage(saved.id);
        } catch (e) {
          toast.danger(fmt(M.imageSaveFailed, { error: errorText(e) }));
        }
      }
      toast.success(T.saved);
      onDone();
      state.close();
    } catch (e) {
      setError(errorText(e));
      setPending(false);
    }
  };

  return (
    <ResponsiveOverlay state={state} title={editing ? `${T.edit}: ${editing.title}` : M.add} size="xl"
      footer={<Button variant="primary" type="submit" form="iptv-msg" isPending={pending} isDisabled={!title.trim() || (target !== "todos" && !value.trim())}>{T.save}</Button>}>
      <Form id="iptv-msg" onSubmit={submit} className="flex flex-col gap-4" validationBehavior="aria">
        {error ? <Danger>{error}</Danger> : null}
        <FormSteps label={T.form.parts} steps={[
          { id: "content", title: M.partContent, icon: Megaphone, invalid: kind === "evento" && (!channel || !eventAt), content: (<>
            <FormGroup title={M.partContent} help={M.kindHelp[kind]} icon={Megaphone} cols={1}>
              <Pick label={M.kind} value={kind} onChange={(v) => setKind(v as MessageKind)} options={(Object.keys(M.kinds) as MessageKind[]).map((k) => [k, M.kinds[k]])} />
              <Field label={M.title} value={title} onChange={setTitle} testId="iptv-msg-title" />
              <TextField value={text} onChange={setText}>
                <Label>{M.text}</Label>
                <TextArea rows={2} data-testid="iptv-msg-text" />
                <p className="text-xs text-[var(--muted)]">{M.textHelp}</p>
              </TextField>
            </FormGroup>
            {kind === "evento" ? (
              <FormGroup title={M.partEvent} help={M.partEventHelp} icon={Radio}>
                <Pick label={M.channel} value={channel} onChange={setChannel} options={[["", T.none], ...catalog.channels.filter((c) => !c.hidden).map((c): [string, string] => [c.serviceId, c.name])]} />
                <Field label={M.eventAt} type="datetime-local" value={eventAt} onChange={setEventAt} testId="iptv-msg-event" />
              </FormGroup>
            ) : null}
            {kind !== "banner" ? (
              <FormGroup title={M.image} help={M.imageHelp} icon={Upload} cols={1} testId="iptv-msg-image">
                <div className="flex flex-wrap items-center gap-3">
                  {image ? <img src={image} alt={M.image} className="h-24 max-w-[12rem] rounded-lg object-cover" /> : null}
                  <input ref={imageInput} type="file" accept="image/png,image/jpeg,image/webp" className="hidden" onChange={(e) => { pickImage(e.target.files?.[0]); e.target.value = ""; }} />
                  <Button size="sm" variant="secondary" onPress={() => imageInput.current?.click()}><Upload size={14} aria-hidden /> {M.imagePick}</Button>
                  {image ? <Button size="sm" variant="ghost" onPress={() => { setImage(""); setImageChanged(true); }}><Trash2 size={14} aria-hidden /> {M.imageRemove}</Button> : null}
                </div>
              </FormGroup>
            ) : null}
          </>) },
          (kind === "banner" || kind === "recordatorio") && { id: "screen", title: M.partScreen, icon: Tv, content: (
            <FormGroup title={M.partScreen} help={kind === "banner" ? M.partScreenHelpBanner : M.partScreenHelpReminder} icon={Tv}>
              <PlacePicker value={place || (kind === "banner" ? "abajo" : "centro")} onChange={setPlace} />
              {kind === "banner" ? (
                <div className="flex flex-col gap-1">
                  <Field label={M.seconds} mode="numeric" value={seconds} onChange={setSeconds} testId="iptv-msg-seconds" />
                  <p className="text-xs text-[var(--muted)]">{M.secondsHelp}</p>
                </div>
              ) : null}
            </FormGroup>
          ) },
          { id: "target", title: M.target, icon: Users, invalid: target !== "todos" && !value.trim(), content: (
            <FormGroup title={M.target} help={M.partTargetHelp} icon={Users}>
              <Pick label={M.targetPick} value={target} onChange={(v) => { setTarget(v as MessageTarget); setValue(""); }} options={(Object.keys(M.targets) as MessageTarget[]).map((k) => [k, M.targets[k]])} />
              {target === "paquete" ? <Pick label={M.targets.paquete} value={value} onChange={setValue} options={[["", T.none], ...catalog.packages.map((p): [string, string] => [String(p.id), p.name])]} /> : null}
              {target === "estado" ? <Pick label={M.targets.estado} value={value} onChange={setValue} options={[["", T.none], ...(Object.keys(M.states) as Array<keyof typeof M.states>).map((k): [string, string] => [k, M.states[k]])]} /> : null}
              {target === "zona" ? <Field label={M.zone} value={value} onChange={setValue} /> : null}
              {target === "abonado" ? <Field label={M.subscriber} value={value} onChange={setValue} testId="iptv-msg-sub" /> : null}
              <div className="sm:col-span-2"><SwitchField label={M.kids} help={M.kidsHelp} isSelected={kids} onChange={setKids} /></div>
            </FormGroup>
          ) },
          { id: "when", title: M.when, icon: Clock, invalid: startAt && !starts, content: (<>
            <FormGroup title={M.repeat} help={once ? M.onceHelp : M.repeatHelp} icon={Repeat} cols={1}>
              <Pick label={M.repeat} value={once ? "once" : "daily"} onChange={(v) => setOnce(v === "once")} options={[["once", M.repeatOnce], ["daily", M.repeatDaily]]} />
            </FormGroup>
            <FormGroup title={M.partDates} help={once ? M.datesHelpOnce : M.datesHelp} icon={Clock}>
              <Pick label={M.startMode} value={startAt ? "at" : "now"} onChange={(v) => setStartAt(v === "at")} options={[["now", M.startNow], ["at", M.startAt]]} />
              {startAt ? <Field label={M.starts} type="datetime-local" value={starts} onChange={setStarts} testId="iptv-msg-starts" /> : <span className="hidden sm:block" />}
              <Field label={M.ends} type="datetime-local" value={ends} onChange={setEnds} />
            </FormGroup>
            <FormGroup title={once ? M.partOnce : M.partHours} help={M.hoursHelp} icon={Bell} cols={once ? 2 : 3}>
              <Field label={M.from} type="time" value={from} onChange={setFrom} />
              <Field label={M.to} type="time" value={to} onChange={setTo} />
              {once ? null : <Field label={M.perDay} mode="numeric" value={perDay} onChange={setPerDay} />}
            </FormGroup>
            <SwitchField label={M.active} isSelected={active} onChange={setActive} />
          </>) },
        ]} />
      </Form>
    </ResponsiveOverlay>
  );
}

function MessagesSection({ api, catalog }: { api: IptvApi; catalog: Catalog }) {
  const M = T.msg;
  const [list, setList] = useState<IptvMessage[] | null>(null);
  const [failed, setFailed] = useState<ReturnType<typeof problemOf> | null>(null);
  const [editing, setEditing] = useState<IptvMessage | null>(null);
  const [target, setTarget] = useState<IptvMessage | null>(null);
  const formState = useOverlayState();
  const removeState = useOverlayState();
  const load = useCallback(async () => {
    try {
      setList(await api.messages());
      setFailed(null);
    } catch (e) {
      setFailed(problemOf(e));
    }
  }, [api]);
  useEffect(() => { void load(); }, [load]);

  const whom = (m: IptvMessage) => {
    const v = m.targetValue ?? "";
    switch (m.target) {
      case "todos": return M.everybody;
      case "paquete": return `${M.targets.paquete}: ${catalog.packages.find((p) => String(p.id) === v)?.name ?? v}`;
      case "estado": return M.states[v as keyof typeof M.states] ?? v;
      case "zona": return `${M.zone}: ${v}`;
      case "abonado": return `${M.subscriber}: ${v}`;
    }
  };
  const toggle = async (m: IptvMessage) => {
    try {
      await api.saveMessage({ ...m, active: !m.active });
      void load();
    } catch (e) {
      toast.danger(errorText(e));
    }
  };

  if (list === null) return failed ? <ErrorView title={T.loadFailed} problem={failed} onRetry={load} /> : <LoadingView rows={3} />;
  return (
    <div className="flex flex-col gap-3">
      <div className="flex flex-wrap items-start gap-3">
        <p className="max-w-2xl flex-1 text-sm text-[var(--muted)]">{M.intro}</p>
        <Button variant="primary" onPress={() => { setEditing(null); formState.open(); }}><Plus size={16} aria-hidden /> {M.add}</Button>
      </div>
      {list.length === 0 ? <EmptyView icon={Megaphone} title={T.tabs.messages} text={M.empty} /> : null}
      <ul className="grid gap-2 sm:grid-cols-2" data-testid="iptv-messages">
        {list.map((m) => {
          const st = messageState(m);
          return (
            <li key={m.id}>
              <Card>
                <Card.Content className="flex flex-col gap-1 text-left">
                  <div className="flex items-center gap-2">
                    <Chip size="sm" variant="soft" color={MESSAGE_COLOR[st]}>{M[st]}</Chip>
                    <span className="min-w-0 flex-1 truncate text-xs text-[var(--muted)]">{M.kinds[m.kind]}{m.once ? ` · ${M.onceTag}` : ""}{m.image ? ` · ${M.image.toLowerCase()}` : ""}</span>
                    <Button isIconOnly size="sm" variant="ghost" aria-label={`${m.active ? M.pause : M.resume}: ${m.title}`} onPress={() => void toggle(m)}>{m.active ? <Pause size={14} /> : <Play size={14} />}</Button>
                    <Button isIconOnly size="sm" variant="ghost" aria-label={`${T.edit}: ${m.title}`} onPress={() => { setEditing(m); formState.open(); }}><Pencil size={14} /></Button>
                    <Button isIconOnly size="sm" variant="ghost" aria-label={`${T.remove}: ${m.title}`} onPress={() => { setTarget(m); removeState.open(); }}><Trash2 size={14} /></Button>
                  </div>
                  <div className="min-w-0">
                    <p className="font-semibold">{m.title}</p>
                    {m.text ? <p className="line-clamp-2 text-sm text-[var(--muted)]">{m.text}</p> : null}
                    <p className="mt-1 text-xs text-[var(--muted)]">
                      {whom(m)}
                      {m.kind === "evento" && m.eventAt ? ` · ${catalog.channels.find((c) => c.serviceId === m.channel)?.name ?? m.channel} · ${when(m.eventAt)}` : ""}
                      {m.from ? ` · ${m.from}–${m.to}` : ""}
                      {m.ends ? ` · ${M.ends.toLowerCase()} ${day(m.ends)}` : ""}
                      {m.position ? ` · ${M.positions[m.position]}` : ""}
                      {m.seconds ? ` · ${fmt(M.secondsShort, { n: m.seconds })}` : ""}
                    </p>
                    <p className="text-xs text-[var(--muted)]">{m.once ? fmt(m.reach === 1 ? M.statsOnceOne : M.statsOnce, { n: m.reach ?? 0, closed: m.closed }) : fmt(m.kind === "evento" ? M.stats : M.statsPlain, { shown: m.shown, closed: m.closed, watched: m.watched })}</p>
                  </div>
                </Card.Content>
              </Card>
            </li>
          );
        })}
      </ul>
      {formState.isOpen ? <MessageForm key={editing?.id ?? "new"} state={formState} api={api} catalog={catalog} editing={editing} onDone={() => void load()} /> : null}
      <Confirm state={removeState} title={M.removeTitle} body={target?.title ?? ""} action={T.remove} onConfirm={async () => {
        if (!target) return;
        await api.deleteMessage(target.id);
        toast.success(T.removed);
        void load();
      }} />
    </div>
  );
}

// ---------------------------------------------------------------------------------------------------------------
// Channels and categories

function ChannelForm({ state, api, catalog, channel, onDone }: { state: ReturnType<typeof useOverlayState>; api: IptvApi; catalog: Catalog; channel: IptvChannel; onDone: () => void }) {
  const [streamId, setStreamId] = useState(String(channel.streamId || ""));
  const [category, setCategory] = useState(String(channel.categoryId ?? 0));
  const [epg, setEpg] = useState(channel.epgId ?? "");
  const [logo, setLogo] = useState(channel.logo ?? "");
  const [error, setError] = useState("");
  const [pending, setPending] = useState(false);
  return (
    <ResponsiveOverlay state={state} title={`${T.ch.edit}: ${channel.name}`}
      footer={<Button variant="primary" isPending={pending} onPress={async () => {
        setPending(true);
        try {
          await api.saveChannel({ serviceId: channel.serviceId, streamId: Number.parseInt(streamId, 10) || 0, categoryId: Number(category) || 0, epgId: epg.trim(), logo: logo.trim() });
          toast.success(T.saved);
          onDone();
          state.close();
        } catch (e) {
          setError(errorText(e));
          setPending(false);
        }
      }}>{T.save}</Button>}>
      <div className="flex flex-col gap-4">
        {error ? <Danger>{error}</Danger> : null}
        <FormGroup title={T.form.channelData} help={T.form.channelDataHelp} icon={Tv} cols={1}>
          <div className="flex min-w-0 items-center gap-3">
            <ChannelAvatar name={channel.name} logo={logo.trim() || undefined} size={48} />
            <div className="min-w-0 flex-1"><p className="font-semibold">{channel.name}</p><p className="text-xs text-[var(--muted)]">{channel.serviceId}</p></div>
          </div>
          <LogoPicker api={api} name={channel.name} value={logo} onChange={setLogo} />
          <Field label={T.ch.streamId} help={T.ch.streamIdHelp} value={streamId} onChange={setStreamId} mode="numeric" />
        </FormGroup>
        <FormGroup title={T.form.channelGuide} help={T.form.channelGuideHelp} icon={ListVideo}>
          <Pick label={T.ch.category} value={category} onChange={setCategory} options={[["0", T.ch.noCategory], ...catalog.categories.map((c): [string, string] => [String(c.id), c.name])]} />
          <Field label={T.ch.epg} value={epg} onChange={setEpg} />
        </FormGroup>
      </div>
    </ResponsiveOverlay>
  );
}

/**
 * Addresses and players kept out of the subscribers' server, one per line, with how often each rule turned someone
 * away since the agent started (so a rule that never fires can go).
 */
function BlocksCard({ api, value, onChange, disabled }: { api: IptvApi; value: { ips?: string[]; agents?: string[] }; onChange: (v: { ips?: string[]; agents?: string[] }) => void; disabled: boolean }) {
  const B = T.set.blocks;
  const [hits, setHits] = useState<BlockHit[]>([]);
  useEffect(() => {
    let alive = true;
    const load = () => api.blockHits().then((h) => { if (alive) setHits(h); }, () => {});
    load();
    const id = setInterval(load, 15000);
    return () => { alive = false; clearInterval(id); };
  }, [api]);
  const area = (label: string, help: string, list: string[] | undefined, set: (v: string[]) => void, placeholder: string, testId: string) => (
    <TextField value={(list ?? []).join("\n")} onChange={(v) => set(v.split("\n"))} isDisabled={disabled}>
      <Label>{label}</Label>
      <TextArea fullWidth rows={5} placeholder={placeholder} className="font-mono text-sm" data-testid={testId} />
      <p className="text-xs text-[var(--muted)]">{help}</p>
    </TextField>
  );
  return (
    <Card>
      <Card.Header>
        <Card.Title>{B.title}</Card.Title>
        <Card.Description>{B.help}</Card.Description>
      </Card.Header>
      <Card.Content className="flex min-w-0 flex-col gap-4">
        <div className="grid gap-4 md:grid-cols-2">
          {area(B.ips, B.ipsHelp, value.ips, (ips) => onChange({ ...value, ips }), "203.0.113.7\n198.51.100.0/24", "iptv-block-ips")}
          {area(B.agents, B.agentsHelp, value.agents, (agents) => onChange({ ...value, agents }), "TiviMate\nokhttp", "iptv-block-agents")}
        </div>
        <section className="flex min-w-0 flex-col gap-2 rounded-2xl border border-[var(--border)] bg-[var(--surface-secondary)] p-3">
          <h3 className="px-1 text-sm font-semibold">{B.hits}</h3>
          {hits.length ? (
            <ul className="flex flex-col gap-1.5">
              {hits.map((h) => (
                <li key={`${h.kind}:${h.rule}`} className="flex min-w-0 flex-wrap items-center gap-x-3 gap-y-1 rounded-xl bg-[var(--surface)] px-3 py-2 text-sm">
                  <Chip size="sm" variant="soft">{h.kind === "ip" ? B.kindIp : B.kindAgent}</Chip>
                  <span className="min-w-0 flex-1 truncate font-mono">{h.rule}</span>
                  <span className="tabular-nums text-[var(--muted)]">{h.hits === 1 ? B.hitOnce : fmt(B.hitCount, { n: h.hits })}</span>
                  <span className="text-xs text-[var(--muted)]">{fmt(B.last, { when: new Date(h.last * 1000).toLocaleString("es") })}{h.from && h.kind === "agent" ? ` · ${h.from}` : ""}</span>
                </li>
              ))}
            </ul>
          ) : <p className="px-1 text-sm text-[var(--muted)]">{B.noHits}</p>}
        </section>
      </Card.Content>
    </Card>
  );
}

/**
 * The listener's extra ports, typed as a list ("80, 25461"), each shown with whether it opened: a port another
 * program holds says so instead of failing in silence.
 */
function PortsField({ api, listen, value, onChange, disabled }: { api: IptvApi; listen: string; value: number[]; onChange: (v: number[]) => void; disabled: boolean }) {
  const P = T.set.ports;
  const [text, setText] = useState(value.join(", "));
  const [states, setStates] = useState<NonNullable<IptvSummary["ports"]>>([]);
  useEffect(() => { api.summary().then((s) => setStates(s.ports ?? []), () => setStates([])); }, [api, listen, value.join(",")]);
  const parsed = text.split(/[\s,;]+/).filter(Boolean);
  const bad = parsed.filter((p) => !/^\d{1,5}$/.test(p) || Number(p) < 1 || Number(p) > 65535);
  const main = Number(listen.split(":").pop() || 0);
  const dup = parsed.some((p) => Number(p) === main);
  const set = (v: string) => {
    setText(v);
    const nums = v.split(/[\s,;]+/).filter((p) => /^\d{1,5}$/.test(p)).map(Number).filter((n) => n >= 1 && n <= 65535 && n !== main);
    onChange([...new Set(nums)].sort((a, b) => a - b));
  };
  return (
    <div className="flex min-w-0 flex-col gap-2" data-testid="iptv-ports">
      <TextField value={text} onChange={set} isDisabled={disabled} isInvalid={bad.length > 0 || dup}>
        <Label>{P.label}</Label>
        <Input fullWidth placeholder="80, 25461" inputMode="numeric" className="font-mono" />
        <p className="text-xs text-[var(--muted)]">{bad.length ? fmt(P.bad, { ports: bad.join(", ") }) : dup ? P.dup : P.help}</p>
      </TextField>
      {states.length ? (
        <ul className="flex flex-wrap gap-1.5">
          {states.map((s) => (
            <li key={s.port}>
              <Chip size="sm" variant="soft" color={s.up ? "success" : "danger"}>
                <span className="font-mono tabular-nums">{s.port}</span>
                {s.main ? ` · ${P.main}` : ""}{s.up ? ` · ${P.up}` : ` · ${P.down}`}
              </Chip>
            </li>
          ))}
        </ul>
      ) : null}
      {states.some((s) => !s.up) ? <p className="text-xs text-[var(--danger)]">{P.downHelp}</p> : null}
    </div>
  );
}

/** Minutes as words: 45 min, 2 h 10 min, 1 d 3 h. */
function minutesText(min: number): string {
  if (min < 60) return `${min} min`;
  if (min < 24 * 60) return `${Math.floor(min / 60)} h${min % 60 ? ` ${min % 60} min` : ""}`;
  const h = Math.floor(min / 60);
  return `${Math.floor(h / 24)} d${h % 24 ? ` ${h % 24} h` : ""}`;
}

const pctText = (v: number) => (v * 100).toLocaleString("es", { maximumFractionDigits: v >= 0.999 && v < 1 ? 2 : 1 });

/** Which channels lost their signal in the last days, how long and how often, with a square per day. */
function SignalCard({ api }: { api: IptvApi }) {
  const S = T.ch.signal;
  const [days, setDays] = useState("7");
  const [rep, setRep] = useState<AvailabilityReport | null>(null);
  const [all, setAll] = useState(false);
  useEffect(() => {
    let live = true;
    api.availability(Number(days)).then((v) => live && setRep(v), () => live && setRep({ days: Number(days), from: "", available: 0, channels: [] }));
    return () => { live = false; };
  }, [api, days]);
  if (!rep) return null;
  const lost = rep.channels.filter((c) => c.down > 0);
  const counted = rep.channels.some((c) => c.up + c.down > 0);
  const shown = all ? lost : lost.slice(0, 6);
  const dayClass = (d: { up: number; down: number }) =>
    d.up + d.down === 0 ? "bg-[var(--surface-secondary)]" : d.down === 0 ? "bg-[var(--success)]" : d.down < 30 ? "bg-[var(--warning)]" : "bg-[var(--danger)]";
  const dayState = (d: { up: number; down: number }) => (d.up + d.down === 0 ? S.noRun : d.down === 0 ? S.fine : fmt(S.lost, { time: minutesText(d.down) }));
  return (
    <section className="mb-4 flex flex-col gap-3 rounded-2xl border border-[var(--border)] bg-[var(--surface)] p-4 sm:p-5" data-testid="iptv-signal">
      <div className="flex flex-wrap items-end justify-between gap-3">
        <div>
          <h3 className="font-semibold">{S.title}</h3>
          <p className="max-w-xl text-xs text-[var(--muted)]">{S.help}</p>
        </div>
        <div className="w-40"><Pick label={T.audience.period} value={days} onChange={setDays} options={["7", "30"].map((n) => [n, fmt(T.audience.days, { n })])} /></div>
      </div>
      {!counted ? <p className="text-sm text-[var(--muted)]">{S.noData}</p> : lost.length === 0 ? (
        <p className="flex items-center gap-2 text-sm"><span className="size-2.5 rounded-full bg-[var(--success)]" aria-hidden />{S.allGood}</p>
      ) : (
        <>
          <p className="text-sm">{fmt(S.summary, { n: lost.length, pct: pctText(rep.available) })}</p>
          <ul className="flex flex-col gap-2.5">
            {shown.map((c) => (
              <li key={c.channel} className="flex flex-wrap items-center justify-between gap-x-4 gap-y-1">
                <div className="min-w-0">
                  <p className="truncate text-sm font-medium">{c.name}</p>
                  <p className="text-xs tabular-nums text-[var(--muted)]">{fmt(S.line, { time: minutesText(c.down), cuts: c.cuts === 1 ? S.cut : fmt(S.cuts, { n: c.cuts }), pct: pctText(c.available) })}</p>
                </div>
                <div className="flex gap-[3px]" role="img" aria-label={c.days.map((d) => fmt(S.dayTip, { day: dayLabel(d.day, { weekday: "short", day: "numeric" }), state: dayState(d) })).join(". ")}>
                  {c.days.map((d) => <span key={d.day} title={fmt(S.dayTip, { day: dayLabel(d.day, { weekday: "short", day: "numeric", month: "short" }), state: dayState(d) })} className={`h-4 rounded-[3px] ${rep.days > 7 ? "w-1.5" : "w-4"} ${dayClass(d)}`} />)}
                </div>
              </li>
            ))}
          </ul>
          {lost.length > shown.length ? <button type="button" className="self-start text-xs underline" onClick={() => setAll(true)}>{fmt(S.more, { n: lost.length - shown.length })}</button> : null}
          <div className="flex flex-wrap gap-x-4 gap-y-1 text-[11px] text-[var(--muted)]">
            {([["bg-[var(--success)]", S.legendFine], ["bg-[var(--warning)]", S.legendSome], ["bg-[var(--danger)]", S.legendMuch], ["bg-[var(--surface-secondary)]", S.legendNone]] as const).map(([c, l]) => (
              <span key={l} className="flex items-center gap-1.5"><span className={`size-2.5 rounded-[3px] ${c}`} aria-hidden />{l}</span>
            ))}
          </div>
        </>
      )}
    </section>
  );
}

function ChannelsSection({ api, catalog, onChange }: { api: IptvApi; catalog: Catalog; onChange: () => void }) {
  const [editing, setEditing] = useState<IptvChannel | null>(null);
  const [query, setQuery] = useState("");
  const [cat, setCat] = useState<number | "all">("all");
  const formState = useOverlayState();
  const catName = (id?: number) => catalog.categories.find((c) => c.id === id)?.name;
  if (catalog.channels.length === 0) return <p className="py-6 text-center text-sm text-[var(--muted)]">{T.ch.empty} <a className="underline" href={hrefFor({ name: "services" })}>{t.nav.services}</a></p>;
  const q = query.trim().toLowerCase();
  const shown = catalog.channels.filter((c) => (cat === "all" || c.categoryId === cat)
    && (!q || c.name.toLowerCase().includes(q) || String(c.number ?? "").includes(q) || (c.epgId ?? "").toLowerCase().includes(q)));
  const used = catalog.categories.filter((c) => catalog.channels.some((ch) => ch.categoryId === c.id));
  const chip = (on: boolean) => `whitespace-nowrap rounded-full border px-3 py-1.5 text-xs font-semibold outline-none transition-colors focus-visible:ring-2 focus-visible:ring-[var(--focus)] ${on
    ? "border-[var(--accent)] bg-[var(--accent)] text-[var(--accent-foreground)]" : "border-[var(--border)] text-[var(--muted)] hover:text-[var(--foreground)]"}`;
  return (
    <>
      <SignalCard api={api} />
      <div className="flex flex-col gap-3">
        <StickyBar label={T.ch.search}>
          <SearchField value={query} onChange={setQuery} aria-label={T.ch.search} className="w-full sm:max-w-sm">
            <SearchField.Group>
              <SearchField.SearchIcon />
              <SearchField.Input placeholder={T.ch.search} />
              <SearchField.ClearButton />
            </SearchField.Group>
          </SearchField>
          <div role="group" aria-label={T.ch.category} className="flex flex-wrap gap-1.5">
            <button type="button" className={chip(cat === "all")} aria-pressed={cat === "all"} onClick={() => setCat("all")}>{T.ch.allCats} · {catalog.channels.length}</button>
            {used.map((c) => (
              <button key={c.id} type="button" className={chip(cat === c.id)} aria-pressed={cat === c.id} onClick={() => setCat(cat === c.id ? "all" : c.id)}>
                {c.name} · {catalog.channels.filter((ch) => ch.categoryId === c.id).length}
              </button>
            ))}
          </div>
        </StickyBar>
        {shown.length === 0 ? <p className="py-8 text-center text-sm text-[var(--muted)]">{T.ch.noMatch}</p> : (
          <ul className="divide-y divide-[var(--border)] overflow-hidden rounded-2xl border border-[var(--border)] bg-[var(--surface)]" data-testid="iptv-channels">
            {shown.map((c) => (
              <li key={c.serviceId} className="flex items-center gap-3 px-3 py-2.5 transition-colors hover:bg-[var(--surface-secondary)] sm:px-4">
                <span className="w-8 shrink-0 text-right font-mono text-sm font-semibold tabular-nums text-[var(--muted)]">{c.number ?? "—"}</span>
                <ChannelAvatar name={c.name} logo={c.logo} />
                <div className="min-w-0 flex-1">
                  <div className="flex flex-wrap items-center gap-2">
                    <span className="truncate font-semibold">{c.name}</span>
                    {c.hidden ? <Chip size="sm" variant="soft" color="default">{T.ch.hidden}</Chip> : null}
                    {!c.running ? <Chip size="sm" variant="soft" color="warning">{T.ch.stopped}</Chip> : null}
                  </div>
                  <p className="truncate text-xs text-[var(--muted)]">
                    {T.ch.streamId} <span className="font-mono">{c.streamId || "—"}</span> · {c.epgId ? <>{T.ch.epg} <span className="font-mono">{c.epgId}</span></> : <span className="text-[var(--warning)]">{T.ch.noEpg}</span>}
                  </p>
                </div>
                {catName(c.categoryId) ? <span className="hidden rounded-full bg-[var(--surface-secondary)] px-2.5 py-1 text-xs font-medium sm:inline">{catName(c.categoryId)}</span> : null}
                <Button isIconOnly size="sm" variant="ghost" aria-label={`${T.ch.edit}: ${c.name}`} onPress={() => { setEditing(c); formState.open(); }}><Pencil size={14} /></Button>
              </li>
            ))}
          </ul>
        )}
      </div>
      {formState.isOpen && editing ? <ChannelForm key={editing.serviceId} state={formState} api={api} catalog={catalog} channel={editing} onDone={onChange} /> : null}
    </>
  );
}

/**
 * The channels of one category: each can leave it, and a search adds more. A channel has one category, so adding
 * one from another category moves it (the list says where each one is now).
 */
function CategoryChannels({ api, catalog, category, onChange }: { api: IptvApi; catalog: Catalog; category: IptvCategory; onChange: () => void }) {
  const [busy, setBusy] = useState<string | null>(null);
  const [query, setQuery] = useState("");
  const inside = catalog.channels.filter((ch) => ch.categoryId === category.id);
  const outside = catalog.channels.filter((ch) => ch.categoryId !== category.id);
  const catName = new Map(catalog.categories.map((c) => [c.id, c.name]));
  const put = async (ch: IptvChannel, categoryId: number | undefined) => {
    setBusy(ch.serviceId);
    try {
      await api.saveChannel({ serviceId: ch.serviceId, streamId: ch.streamId, categoryId, epgId: ch.epgId, logo: ch.logo });
      toast.success(categoryId ? fmt(T.cat.added, { channel: ch.name, category: category.name }) : fmt(T.cat.removed, { channel: ch.name }));
      onChange();
    } catch (e) {
      toast.danger(errorText(e));
    } finally {
      setBusy(null);
    }
  };
  return (
    <div className="flex flex-col gap-2 border-t border-[var(--border)] bg-[var(--surface-secondary)] px-3 py-3 sm:px-4" data-testid={`iptv-cat-channels-${category.id}`}>
      <ComboBox selectedKey={null} inputValue={query} onInputChange={setQuery} aria-label={fmt(T.cat.addChannel, { name: category.name })}
        isDisabled={busy !== null || outside.length === 0} menuTrigger="focus" allowsEmptyCollection
        onSelectionChange={(k) => { const ch = outside.find((c) => c.serviceId === k); setQuery(""); if (ch) void put(ch, category.id); }}>
        <ComboBox.InputGroup>
          <Input placeholder={outside.length ? T.cat.addChannelHint : T.cat.allIn} className="bg-[var(--surface)]" data-testid={`iptv-cat-add-${category.id}`} />
          <ComboBox.Trigger />
        </ComboBox.InputGroup>
        <ComboBox.Popover>
          <ListBox renderEmptyState={() => <p className="px-3 py-2 text-sm text-[var(--muted)]">{T.form.searchNone}</p>}>
            {outside.map((ch) => (
              <ListBox.Item key={ch.serviceId} id={ch.serviceId} textValue={ch.name}>
                <span className="flex min-w-0 flex-wrap items-baseline gap-x-2">
                  <span className="break-words">{ch.name}</span>
                  {ch.categoryId && catName.get(ch.categoryId) ? <span className="text-xs text-[var(--muted)]">{fmt(T.cat.nowIn, { name: catName.get(ch.categoryId)! })}</span> : null}
                </span>
              </ListBox.Item>
            ))}
          </ListBox>
        </ComboBox.Popover>
      </ComboBox>
      {inside.length === 0 ? <p className="text-sm text-[var(--muted)]">{T.cat.noChannels}</p> : (
        <ul className="flex flex-wrap gap-1.5">
          {inside.map((ch) => (
            <li key={ch.serviceId} className="flex max-w-full items-center gap-1 rounded-full border border-[var(--border)] bg-[var(--surface)] py-0.5 pl-3 pr-1 text-sm">
              <span className="min-w-0 break-words">{ch.name}</span>
              {busy === ch.serviceId ? <Spinner size="sm" className="mx-1" /> : (
                <Button isIconOnly size="sm" variant="ghost" className="size-6 min-w-6" aria-label={fmt(T.cat.removeChannel, { channel: ch.name })}
                  isDisabled={busy !== null} onPress={() => void put(ch, undefined)}><X size={12} /></Button>
              )}
            </li>
          ))}
        </ul>
      )}
    </div>
  );
}

function CategoriesSection({ api, catalog, onChange }: { api: IptvApi; catalog: Catalog; onChange: () => void }) {
  const [name, setName] = useState("");
  const [names, setNames] = useState<Record<number, string>>({});
  const [open, setOpen] = useState<number | null>(null);
  const run = async (f: () => Promise<unknown>) => {
    try {
      await f();
      toast.success(T.saved);
      onChange();
    } catch (e) {
      toast.danger(errorText(e));
    }
  };
  // Moves a category one place up (-1) or down (1) and numbers them all again from 1, saving only those that
  // changed: two categories with the same number never block a move.
  const moveCat = (i: number, dir: -1 | 1) => {
    const order = [...catalog.categories];
    const [c] = order.splice(i, 1);
    if (!c) return;
    order.splice(i + dir, 0, c);
    void run(async () => {
      for (const [k, cat] of order.entries()) if (cat.sort !== k + 1) await api.saveCategory({ ...cat, sort: k + 1 });
    });
  };
  return (
    <div className="mx-auto flex w-full max-w-3xl flex-col gap-4">
      <ListBar count={fmt(T.cat.count, { n: catalog.categories.length })} />
      <section className="overflow-hidden rounded-2xl border border-[var(--border)] bg-[var(--surface)] shadow-[0_1px_2px_rgba(0,0,0,0.04)]">
        <form className="flex flex-col gap-3 border-b border-[var(--border)] bg-[var(--surface-secondary)] p-4 sm:flex-row sm:items-end"
          onSubmit={(e) => { e.preventDefault(); if (name.trim()) void run(async () => { await api.saveCategory({ name: name.trim(), sort: catalog.categories.length + 1 }); setName(""); }); }}>
          <div className="min-w-0 flex-1">
            <TextField value={name} onChange={setName}>
              <Label>{T.cat.placeholder}</Label>
              <Input fullWidth variant="secondary" className="bg-[var(--surface)]" autoCapitalize="none" autoCorrect="off" data-testid="iptv-cat-name" />
            </TextField>
          </div>
          <Button type="submit" variant="primary" isDisabled={!name.trim()}><Plus size={16} aria-hidden /> {T.cat.add}</Button>
        </form>
        {catalog.categories.length === 0 ? <p className="p-6 text-center text-sm text-[var(--muted)]">{T.cat.empty}</p> : null}
        <ul className="divide-y divide-[var(--border)]" data-testid="iptv-categories">
          {catalog.categories.map((c, i) => {
            const n = catalog.channels.filter((ch) => ch.categoryId === c.id).length;
            return (
              <li key={c.id}>
              <div className="flex min-w-0 items-center gap-2 px-3 py-2.5 sm:gap-3 sm:px-4">
                <span className="w-6 shrink-0 text-right text-xs font-semibold tabular-nums text-[var(--muted)]">{i + 1}</span>
                <Input aria-label={T.cat.rename} value={names[c.id] ?? c.name} onChange={(e) => setNames({ ...names, [c.id]: e.target.value })} variant="secondary"
                  onBlur={() => { const v = (names[c.id] ?? c.name).trim(); if (v && v !== c.name) void run(() => api.saveCategory({ ...c, name: v })); }} className="min-w-0 flex-1 font-medium" />
                <Button size="sm" variant={open === c.id ? "secondary" : "ghost"} className="shrink-0 tabular-nums" aria-expanded={open === c.id}
                  aria-label={fmt(T.cat.channelsOf, { name: c.name })} data-testid={`iptv-cat-open-${c.id}`} onPress={() => setOpen(open === c.id ? null : c.id)}>
                  <ListVideo size={14} aria-hidden /><span className="hidden sm:inline">{fmt(T.pkg.channels, { n })}</span><span className="sm:hidden">{n}</span>
                </Button>
                <Button size="sm" className={`shrink-0 sm:min-w-32 ${c.kids ? "bg-[color-mix(in_oklab,var(--accent)_16%,transparent)] text-[var(--accent)]" : ""}`}
                  variant={c.kids ? "secondary" : "ghost"} aria-pressed={!!c.kids} aria-label={fmt(T.cat.kidsLabel, { name: c.name })}
                  data-testid={`iptv-cat-kids-${c.id}`} onPress={() => void run(() => api.saveCategory({ ...c, kids: !c.kids }))}>
                  <Baby size={14} /><span className="hidden sm:inline">{c.kids ? T.cat.kidsOn : T.cat.kids}</span>
                </Button>
                <Button isIconOnly size="sm" variant="ghost" aria-label={`${T.bq.up}: ${c.name}`} isDisabled={i === 0} onPress={() => moveCat(i, -1)}><ArrowUp size={12} /></Button>
                <Button isIconOnly size="sm" variant="ghost" aria-label={`${T.bq.down}: ${c.name}`} isDisabled={i === catalog.categories.length - 1}
                  data-testid={`iptv-cat-down-${c.id}`} onPress={() => moveCat(i, 1)}><ArrowDown size={12} /></Button>
                <Button isIconOnly size="sm" variant="ghost" aria-label={`${T.remove}: ${c.name}`} onPress={() => void run(() => api.deleteCategory(c.id))}><Trash2 size={14} /></Button>
              </div>
              {open === c.id ? <CategoryChannels api={api} catalog={catalog} category={c} onChange={onChange} /> : null}
              </li>
            );
          })}
        </ul>
        {catalog.categories.length > 0 ? (
          <p className="flex items-start gap-2 border-t border-[var(--border)] bg-[var(--surface-secondary)] px-4 py-3 text-xs text-[var(--muted)]">
            <Baby size={14} aria-hidden className="mt-0.5 shrink-0" />{T.cat.kidsHelp}
          </p>
        ) : null}
      </section>
    </div>
  );
}

// ---------------------------------------------------------------------------------------------------------------
// Sessions

/** YYYY-MM of a date, and the month n months away. */
const monthOf = (d: Date) => `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, "0")}`;
function shiftMonth(month: string, n: number): string {
  const [y, m] = month.split("-").map(Number);
  return monthOf(new Date(y!, m! - 1 + n, 1));
}

/**
 * The month's collections: what came in (and by which means), what was charged, and what is owed now; the lines
 * below and a spreadsheet to take away. Only for the subscribers Nodo bills: Argos invoices the linked ones.
 */
function CollectionsSection({ api }: { api: IptvApi }) {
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

const D = T.dev;

function DeviceForm({ state, api, catalog, device, onDone }: {
  state: ReturnType<typeof useOverlayState>; api: IptvApi; catalog: Catalog; device: IptvDevice; onDone: () => void;
}) {
  const [subs, setSubs] = useState<IptvSubscriber[]>([]);
  const [query, setQuery] = useState("");
  const [subscriberId, setSubscriberId] = useState(String(device.subscriberId ?? ""));
  const [mode, setMode] = useState<"stb" | "app">(device.mode);
  const [label, setLabel] = useState(device.label ?? "");
  const usable = DELIVERIES.filter((d) => canDeliver(device, d));
  const [delivery, setDelivery] = useState<string>(device.delivery || defaultDelivery(device));
  const [fallback, setFallback] = useState<string>(device.fallback || "");
  const [start, setStart] = useState(device.startChannel ?? "");
  const [kids, setKids] = useState(device.kids);
  const [room, setRoom] = useState(device.room ?? "");
  const [error, setError] = useState("");
  const [pending, setPending] = useState(false);
  useEffect(() => {
    void api.subscribers("", "", 2000).then(setSubs).catch(() => setSubs([]));
  }, [api]);
  const chosen = subs.find((s) => String(s.id) === subscriberId);
  const isSite = chosen?.kind === "sitio";
  const wireless = chosen?.access === "inalambrico" || (chosen?.access !== "fibra" && device.link === "inalambrico");
  const q = query.trim().toLowerCase();
  const shown = subs.filter((s) => s.state !== "baja" && (!q || s.username.includes(q) || (s.name ?? "").toLowerCase().includes(q) || String(s.id) === subscriberId)).slice(0, 200);

  const submit = async (event: FormEvent) => {
    event.preventDefault();
    setPending(true);
    try {
      await api.configureDevice(device.id, {
        subscriberId: Number(subscriberId), mode, label: label.trim(), delivery: delivery as Delivery,
        fallback: (fallback === delivery ? "" : fallback) as Delivery | "", startChannel: start, kids, ...(isSite ? { room: room.trim() } : {}),
      });
      toast.success(T.saved);
      onDone();
      state.close();
    } catch (e) {
      setError(errorText(e));
      setPending(false);
    }
  };
  const title = fmt(device.state === "pendiente" ? D.enableTitle : D.editTitle, { code: device.code });
  return (
    <ResponsiveOverlay state={state} title={title} size="lg"
      footer={<Button variant="primary" type="submit" form="iptv-dev" isPending={pending} isDisabled={!Number(subscriberId)} data-testid="iptv-dev-save">{device.state === "pendiente" ? D.enable : T.save}</Button>}>
      <Form id="iptv-dev" onSubmit={submit} className="flex flex-col gap-4" validationBehavior="aria">
        {error ? <Danger>{error}</Danger> : null}
        <p className="text-sm text-[var(--muted)]">
          {D.kinds[device.kind] ?? device.kind}{device.model ? ` · ${device.model}` : ""}{device.mac ? ` · ${device.mac}` : ""}
        </p>
        <div className="grid gap-3 sm:grid-cols-2">
          <Field label={D.subscriber} value={query} onChange={setQuery} placeholder={T.sub.search} testId="iptv-dev-sub-search" />
          <Pick label={D.chooseSubscriber} value={subscriberId} onChange={setSubscriberId}
            options={shown.map((s) => [String(s.id), s.name ? `${s.name} (${s.username})` : s.username])} />
          {isSite ? <Field label={D.room} help={D.roomHelp} value={room} onChange={setRoom} testId="iptv-dev-room" /> : null}
          <Field label={D.label} help={D.labelHelp} value={label} onChange={setLabel} testId="iptv-dev-label" />
          <Pick label={D.mode} value={mode} onChange={(v) => setMode(v as "stb" | "app")} options={[["stb", D.modes.stb], ["app", D.modes.app]]} />
          <Pick label={D.delivery} value={delivery} onChange={setDelivery} options={usable.map((d) => [d, D.deliveries[d]])} />
          <Pick label={D.fallback} value={fallback} onChange={setFallback}
            options={[["", D.noFallback], ...usable.filter((d) => d !== delivery).map((d): [string, string] => [d, D.deliveries[d]])]} />
          <Pick label={D.startChannel} value={start} onChange={setStart}
            options={[["", D.firstChannel], ...catalog.channels.filter((c) => !c.hidden).map((c): [string, string] => [c.serviceId, c.name])]} />
        </div>
        <p className="text-xs text-[var(--muted)]">{D.deliveryHelp}</p>
        {wireless && (delivery === "multicast" || fallback === "multicast") ? (
          <Alert status="warning" data-testid="iptv-dev-wireless-warn"><Alert.Indicator /><Alert.Content><Alert.Description>{D.wirelessMcast}</Alert.Description></Alert.Content></Alert>
        ) : null}
        <SwitchField label={D.kids} isSelected={kids} onChange={setKids} />
      </Form>
    </ResponsiveOverlay>
  );
}

function TestChips({ device }: { device: IptvDevice }) {
  const tests = Object.entries(device.tests ?? {}) as Array<[Delivery, boolean]>;
  if (tests.length === 0) return <Chip size="sm" variant="soft" color="default">{D.untested}</Chip>;
  return (
    <>
      {tests.map(([k, ok]) => <Chip key={k} size="sm" variant="soft" color={ok ? "success" : "danger"}>{ok ? "✓" : "✗"} {D.deliveries[k] ?? k}</Chip>)}
    </>
  );
}

function PresetForm({ state, api, onDone }: { state: ReturnType<typeof useOverlayState>; api: IptvApi; onDone: () => void }) {
  const [subs, setSubs] = useState<IptvSubscriber[]>([]);
  const [mac, setMac] = useState("");
  const [subscriberId, setSubscriberId] = useState("");
  const [label, setLabel] = useState("");
  const [csv, setCsv] = useState("");
  const [report, setReport] = useState<{ added: number; errors: string[] } | null>(null);
  const [error, setError] = useState("");
  const [pending, setPending] = useState(false);
  useEffect(() => {
    void api.subscribers("", "activo", 2000).then(setSubs).catch(() => setSubs([]));
  }, [api]);
  const submit = async (event: FormEvent) => {
    event.preventDefault();
    setPending(true);
    setError("");
    try {
      if (csv.trim()) {
        const r = await api.importDevices(csv);
        setReport(r);
        toast.success(fmt(D.imported, { n: r.added }));
        onDone();
        if (r.errors.length === 0) state.close();
      } else {
        await api.presetDevice(mac, { subscriberId: Number(subscriberId), label: label.trim() });
        toast.success(T.saved);
        onDone();
        state.close();
      }
    } catch (e) {
      setError(errorText(e));
    }
    setPending(false);
  };
  return (
    <ResponsiveOverlay state={state} title={D.presetTitle} size="lg"
      footer={<Button variant="primary" type="submit" form="iptv-preset" isPending={pending} isDisabled={!csv.trim() && (!mac.trim() || !Number(subscriberId))}>{csv.trim() ? D.import : T.save}</Button>}>
      <Form id="iptv-preset" onSubmit={submit} className="flex flex-col gap-4" validationBehavior="aria">
        {error ? <Danger>{error}</Danger> : null}
        <p className="text-sm text-[var(--muted)]">{D.presetHelp}</p>
        <div className="grid gap-3 sm:grid-cols-3">
          <Field label={D.mac} value={mac} onChange={setMac} placeholder="AA:BB:CC:DD:EE:FF" testId="iptv-preset-mac" disabled={Boolean(csv.trim())} />
          <Pick label={D.subscriber} value={subscriberId} onChange={setSubscriberId} disabled={Boolean(csv.trim())}
            options={subs.map((s) => [String(s.id), s.name ? `${s.name} (${s.username})` : s.username])} />
          <Field label={D.label} value={label} onChange={setLabel} disabled={Boolean(csv.trim())} />
        </div>
        <TextField value={csv} onChange={setCsv}>
          <Label>{D.importTitle}</Label>
          <TextArea rows={4} spellCheck={false} className="font-mono text-xs" placeholder={"aa:bb:cc:dd:ee:01,abonado-1,Sala\naa:bb:cc:dd:ee:02,abonado-2"} data-testid="iptv-preset-csv" />
          <p className="text-xs text-[var(--muted)]">{D.importHelp}</p>
        </TextField>
        {report && report.errors.length > 0 ? <Danger><ul className="list-disc pl-4">{report.errors.slice(0, 20).map((e) => <li key={e}>{e}</li>)}</ul></Danger> : null}
      </Form>
    </ResponsiveOverlay>
  );
}

function SiteCard({ api, site, onSaved }: { api: IptvApi; site: IptvSite; onSaved: () => void }) {
  const [nets, setNets] = useState(site.networks.join("\n"));
  const [auto, setAuto] = useState(site.autoEnable);
  const [welcome, setWelcome] = useState(site.welcome ?? "");
  const [pending, setPending] = useState(false);
  const [error, setError] = useState("");
  const save = async () => {
    setPending(true);
    setError("");
    try {
      await api.saveSite({ subscriberId: site.subscriberId, networks: nets.split(/\s+/).map((s) => s.trim()).filter(Boolean), autoEnable: auto, welcome: welcome.trim() });
      toast.success(T.saved);
      onSaved();
    } catch (e) {
      setError(errorText(e));
    }
    setPending(false);
  };
  return (
    <Card data-testid="iptv-site">
      <Card.Header>
        <Card.Title>{fmt(D.site.title, { name: site.name || site.username })}</Card.Title>
        <Card.Description>{D.site.help}</Card.Description>
      </Card.Header>
      <Card.Content className="flex flex-col gap-3">
        {error ? <Danger>{error}</Danger> : null}
        <div className="flex flex-wrap gap-2">
          <Chip variant="soft">{fmt(D.site.rooms, { n: site.rooms })}</Chip>
          {site.waiting ? <Chip variant="soft" color="accent">{fmt(D.site.waiting, { n: site.waiting })}</Chip> : null}
          {site.state === "corte" ? <Chip variant="soft" color="danger">{T.status.corte}</Chip> : null}
        </div>
        <div className="grid gap-3 sm:grid-cols-2">
          <TextField value={nets} onChange={setNets}>
            <Label>{D.site.networks}</Label>
            <TextArea rows={2} spellCheck={false} className="font-mono text-xs" placeholder="10.50.0.0/16" data-testid="iptv-site-nets" />
            <p className="text-xs text-[var(--muted)]">{D.site.networksHelp}</p>
          </TextField>
          <Field label={D.site.welcome} value={welcome} onChange={setWelcome} placeholder={D.site.welcomePh} testId="iptv-site-welcome" />
        </div>
        <SwitchField label={D.site.auto} help={D.site.autoHelp} isSelected={auto} onChange={setAuto} />
        <div><Button variant="primary" isPending={pending} onPress={() => void save()} data-testid="iptv-site-save">{T.save}</Button></div>
      </Card.Content>
    </Card>
  );
}

/** The hotel at a glance: a tile per room, green when its TV checked in lately. */
function RoomGrid({ devices, onEdit }: { devices: IptvDevice[]; onEdit: (d: IptvDevice) => void }) {
  if (devices.length === 0) return <p className="py-3 text-center text-sm text-[var(--muted)]">{D.site.empty}</p>;
  return (
    <ul className="grid grid-cols-3 gap-2 sm:grid-cols-6 lg:grid-cols-8" data-testid="iptv-rooms">
      {byRoom(devices).map((d) => {
        const on = isOnline(d);
        return (
          <li key={d.id}>
            <button type="button" onClick={() => onEdit(d)} aria-label={`${T.edit}: ${d.room ? fmt(D.roomShort, { room: d.room }) : d.label || d.code}`}
              className="flex w-full flex-col items-start gap-0.5 rounded-lg border border-[var(--border)] bg-[var(--surface)] px-2 py-1.5 text-left hover:bg-[var(--surface-secondary)]">
              <span className="flex w-full items-center gap-1.5">
                <span className={`size-2 shrink-0 rounded-full ${on ? "bg-[var(--success)]" : "bg-[var(--muted)] opacity-40"}`} title={on ? D.online : D.offline} />
                <span className="truncate text-base font-bold tabular-nums">{d.room || D.noRoom}</span>
              </span>
              <span className="w-full truncate text-xs text-[var(--muted)]">
                {d.state === "preasignado" ? D.preset : d.label || D.kinds[d.kind] || d.kind}
              </span>
            </button>
          </li>
        );
      })}
    </ul>
  );
}

/** The Android app the node offers: the TVs on an older version update themselves from it, no store needed. */
function AppCard({ api, devices }: { api: IptvApi; devices: IptvDevice[] }) {
  const A = T.dev.app;
  const account = useAccount();
  const role = account.status === "ready" ? account.user?.role : "admin";
  const canUpload = role === "admin" || role === "operator";
  const [release, setRelease] = useState<AppRelease | null>(null);
  const [busy, setBusy] = useState(false);
  const input = useRef<HTMLInputElement>(null);
  const removeState = useOverlayState();
  useEffect(() => { void api.app().then(setRelease).catch(() => undefined); }, [api]);
  const { versions, behind } = appVersions(devices, release);
  const has = Boolean(release?.versionCode);

  const pick = (f?: File) => {
    if (!f) return;
    if (f.size > 64 << 20) {
      toast.danger(A.tooBig);
      return;
    }
    const reader = new FileReader();
    reader.onload = async () => {
      setBusy(true);
      try {
        const saved = await api.saveApp(String(reader.result));
        setRelease(saved);
        toast.success(fmt(A.uploaded, { version: saved.versionName || String(saved.versionCode) }));
      } catch (e) {
        toast.danger((e instanceof AgentError && e.detail) || A.uploadFailed);
      } finally {
        setBusy(false);
      }
    };
    reader.readAsDataURL(f);
  };

  return (
    <section className="flex flex-col gap-2" aria-labelledby="iptv-app-title">
      <h2 id="iptv-app-title" className="text-sm font-semibold">{A.title}</h2>
      <Card>
        <Card.Content className="flex flex-col gap-3 text-left">
          <div className="flex flex-wrap items-start gap-3">
            <span className="grid size-10 shrink-0 place-items-center rounded-xl bg-[var(--accent-soft)] text-[var(--accent)]"><Smartphone size={20} aria-hidden /></span>
            <div className="flex min-w-0 flex-1 flex-col gap-0.5">
              {has && release ? (
                <>
                  <p className="font-semibold" data-testid="iptv-app-version">{fmt(A.offered, { version: release.versionName || String(release.versionCode) })}</p>
                  <p className="text-xs text-[var(--muted)]">{fmt(A.meta, { size: (release.size / (1 << 20)).toFixed(1), when: when(release.uploaded) })}</p>
                </>
              ) : <p className="font-semibold">{A.none}</p>}
              <p className="text-xs text-[var(--muted)]">{has ? A.help : A.noneHelp}</p>
            </div>
            {canUpload ? (
              <div className="flex gap-2">
                <input ref={input} type="file" accept=".apk,application/vnd.android.package-archive" className="hidden" data-testid="iptv-app-file" onChange={(e) => { pick(e.target.files?.[0]); e.target.value = ""; }} />
                <Button size="sm" variant="secondary" isDisabled={busy} onPress={() => input.current?.click()}>
                  {busy ? <Spinner size="sm" /> : <Upload size={14} aria-hidden />} {busy ? A.uploading : has ? A.replace : A.upload}
                </Button>
                {has ? <Button size="sm" variant="ghost" isDisabled={busy} aria-label={A.stop} onPress={removeState.open}><Trash2 size={14} aria-hidden /></Button> : null}
              </div>
            ) : null}
          </div>
          {versions.length ? (
            <div className="flex flex-wrap items-center gap-1.5 border-t border-[var(--separator)] pt-3 text-xs">
              <span className="text-[var(--muted)]">{A.onTvs}</span>
              {versions.map(([v, n]) => (
                <Chip key={v} size="sm" variant="soft" color={has && release && v !== release.versionName ? "warning" : "default"}>{fmt(n === 1 ? A.versionOne : A.versionMany, { version: v, n })}</Chip>
              ))}
              {has && behind ? <span className="text-[var(--muted)]">· {fmt(behind === 1 ? A.behindOne : A.behindMany, { n: behind })}</span> : null}
            </div>
          ) : null}
        </Card.Content>
      </Card>
      <Confirm state={removeState} title={A.stopTitle} body={A.stopBody} action={A.stop} onConfirm={async () => {
        await api.deleteApp();
        setRelease(null);
        toast.success(A.stopped);
      }} />
    </section>
  );
}

/** How long ago, short: "ahora", "hace 5 min", "hace 3 h", "hace 2 d", else the date. */
function since(unix?: number): string {
  if (!unix) return T.never;
  const s = Math.max(0, Date.now() / 1000 - unix);
  if (s < 90) return D.since.now;
  if (s < 3600) return fmt(D.since.min, { n: Math.round(s / 60) });
  if (s < 86400) return fmt(D.since.hour, { n: Math.round(s / 3600) });
  if (s < 7 * 86400) return fmt(D.since.day, { n: Math.round(s / 86400) });
  return new Date(unix * 1000).toLocaleDateString("es", { day: "numeric", month: "short" });
}

type DeviceFilter = keyof typeof D.filters;
const DEVICE_PAGE = 25;

function deviceAlert(d: IptvDevice): boolean {
  return Boolean(d.conflicts) || (d.net ? netQuality(d.net) === "bad" : false);
}

/**
 * The enabled devices as a compact list, one row each: a list of hundreds stays readable. Filters by state with
 * their counts, an order, 50 rows at a time; a row opens to its details (MAC, address, delivery, network).
 */
function EnabledDevices({ devices, channelName, onEdit, onRemove }: {
  devices: IptvDevice[];
  channelName: (id?: string) => string | undefined;
  onEdit: (d: IptvDevice) => void;
  onRemove: (d: IptvDevice) => void;
}) {
  const [filter, setFilter] = useState<DeviceFilter>("all");
  const [sort, setSort] = useState("recent");
  const [page, setPage] = useState(0);
  const [size, setSize] = useState<number>(DEVICE_PAGE);
  const [open, setOpen] = useState<number | null>(null);
  const top = useRef<HTMLElement>(null);
  const tests: Record<DeviceFilter, (d: IptvDevice) => boolean> = {
    all: () => true,
    online: (d) => d.state !== "preasignado" && isOnline(d),
    offline: (d) => d.state !== "preasignado" && !isOnline(d),
    preset: (d) => d.state === "preasignado",
    wireless: (d) => d.link === "inalambrico",
    alerts: deviceAlert,
  };
  const counts = Object.fromEntries((Object.keys(tests) as DeviceFilter[]).map((k) => [k, devices.filter(tests[k]).length])) as Record<DeviceFilter, number>;
  const title = (d: IptvDevice) => (d.room ? fmt(D.roomShort, { room: d.room }) : d.label || d.code);
  const who = (d: IptvDevice) => d.subscriberName || d.username || "";
  const rows = devices.filter(tests[filter]).sort((a, b) =>
    sort === "subscriber" ? who(a).localeCompare(who(b), "es") || title(a).localeCompare(title(b), "es")
      : sort === "name" ? title(a).localeCompare(title(b), "es", { numeric: true })
        : (b.lastSeen ?? 0) - (a.lastSeen ?? 0));
  const pages = Math.max(1, Math.ceil(rows.length / size));
  const at = Math.min(page, pages - 1);
  const shown = rows.slice(at * size, at * size + size);
  const goPage = (p: number) => {
    setPage(p);
    requestAnimationFrame(() => top.current?.scrollIntoView({ block: "start", behavior: "smooth" }));
  };

  return (
    <section ref={top} className="flex scroll-mt-40 flex-col gap-2" data-testid="iptv-dev-enabled">
      <div className="flex flex-wrap items-center gap-2">
        <h2 className="mr-2 text-sm font-semibold">{D.enabled} ({devices.length})</h2>
        <div role="radiogroup" aria-label={D.filterBy} className="flex flex-wrap gap-1">
          {(Object.keys(tests) as DeviceFilter[]).filter((k) => k === "all" || counts[k] > 0).map((k) => (
            <button key={k} type="button" role="radio" aria-checked={filter === k} data-testid={`iptv-dev-filter-${k}`}
              onClick={() => { setFilter(k); setPage(0); }}
              className={`rounded-full px-3 py-1 text-xs font-medium transition-colors ${filter === k ? "bg-[var(--accent)] text-[var(--accent-foreground)]" : "bg-[var(--surface-secondary)] text-[var(--muted)] hover:text-[var(--foreground)]"}`}>
              {D.filters[k]} <span className="tabular-nums opacity-75">{counts[k]}</span>
            </button>
          ))}
        </div>
        <div className="ml-auto w-44">
          <Pick label={D.sortBy} value={sort} onChange={(v) => { setSort(v); setPage(0); }} options={(Object.keys(D.sorts) as Array<keyof typeof D.sorts>).map((k): [string, string] => [k, D.sorts[k]])} />
        </div>
      </div>
      {devices.length === 0 ? <p className="py-3 text-center text-sm text-[var(--muted)]">{D.enabledEmpty}</p> : null}
      {devices.length > 0 && rows.length === 0 ? <p className="py-3 text-center text-sm text-[var(--muted)]">{D.emptyFilter}</p> : null}
      {shown.length > 0 ? (
        <div className="overflow-hidden rounded-xl border border-[var(--border)] bg-[var(--surface)]">
          <div className="hidden grid-cols-[minmax(0,1.6fr)_minmax(0,1fr)_8rem_minmax(0,0.9fr)_4.5rem] gap-3 border-b border-[var(--border)] px-3 py-2 text-xs font-medium text-[var(--muted)] md:grid">
            <span>{D.colDevice}</span><span>{D.colSubscriber}</span><span>{D.colSeen}</span><span /><span />
          </div>
          <ul className="divide-y divide-[var(--border)]">
            {shown.map((d) => {
              const on = d.state !== "preasignado" && isOnline(d);
              const expanded = open === d.id;
              return (
                <li key={d.id} data-testid={`iptv-dev-row-${d.id}`}>
                  <div className="grid grid-cols-[minmax(0,1fr)_auto] items-center gap-x-3 gap-y-0.5 px-3 py-2 md:grid-cols-[minmax(0,1.6fr)_minmax(0,1fr)_8rem_minmax(0,0.9fr)_4.5rem]">
                    <button type="button" className="flex min-w-0 items-center gap-2 text-left" aria-expanded={expanded}
                      aria-label={fmt(D.details, { name: title(d) })} onClick={() => setOpen(expanded ? null : d.id)}>
                      <span className={`size-2 shrink-0 rounded-full ${d.state === "preasignado" ? "bg-[var(--accent)]" : on ? "bg-[var(--success)]" : "bg-[var(--muted)] opacity-50"}`} aria-hidden />
                      <span className="truncate font-medium">{title(d)}</span>
                      {d.room && d.label ? <span className="hidden truncate text-xs text-[var(--muted)] lg:inline">{d.label}</span> : null}
                      <span className="hidden shrink-0 text-xs text-[var(--muted)] xl:inline">{D.kinds[d.kind] ?? d.kind}</span>
                    </button>
                    <span className="col-start-1 row-start-2 truncate text-xs text-[var(--muted)] md:col-start-auto md:row-start-auto md:text-sm md:text-[var(--foreground)]">
                      {who(d)}<span className="md:hidden"> · {d.state === "preasignado" ? D.preset : on ? D.onlineNow : since(d.lastSeen)}</span>
                    </span>
                    <span className="hidden text-sm tabular-nums md:inline" title={when(d.lastSeen)}>
                      {d.state === "preasignado" ? <span className="text-[var(--accent)]">{D.preset}</span> : on ? <span className="text-[var(--success)]">{D.onlineNow}</span> : <span className="text-[var(--muted)]">{since(d.lastSeen)}</span>}
                    </span>
                    <span className="hidden min-w-0 flex-wrap gap-1 md:flex">
                      {d.kids ? <Chip size="sm" variant="soft" color="warning">{D.kids}</Chip> : null}
                      {d.link === "inalambrico" ? <Chip size="sm" variant="soft" color="warning">{D.wireless}</Chip> : null}
                      {d.conflicts ? <Chip size="sm" variant="soft" color="danger">MAC</Chip> : null}
                      {d.net && netQuality(d.net) === "bad" ? <Chip size="sm" variant="soft" color="danger">{D.alertNet}</Chip> : null}
                    </span>
                    <span className="col-start-2 row-span-2 row-start-1 flex justify-end gap-0.5 md:col-start-auto md:row-span-1 md:row-start-auto">
                      <Button isIconOnly size="sm" variant="ghost" aria-label={`${T.edit}: ${title(d)}`} onPress={() => onEdit(d)}><Pencil size={14} /></Button>
                      <RowMenu label={fmt(T.moreFor, { name: title(d) })} actions={[
                        { id: "details", label: fmt(D.details, { name: title(d) }), icon: Info, onAction: () => setOpen(expanded ? null : d.id) },
                        { id: "remove", label: D.remove, icon: Trash2, danger: true, onAction: () => onRemove(d) },
                      ]} />
                    </span>
                  </div>
                  {expanded ? (
                    <div className="flex flex-col gap-1 bg-[var(--surface-secondary)] px-3 py-2 pl-7 text-xs text-[var(--muted)]" data-testid="iptv-dev-details">
                      <p>
                        {[D.kinds[d.kind] ?? d.kind, d.code, d.mac, d.state === "preasignado" ? D.presetHint : fmt(D.lastSeen, { when: when(d.lastSeen) }), d.lastIp,
                          d.delivery ? `${D.deliveries[d.delivery]}${d.fallback ? ` → ${D.deliveries[d.fallback]}` : ""}` : "",
                          d.startChannel && channelName(d.startChannel) ? `${D.startChannel}: ${channelName(d.startChannel)}` : ""].filter(Boolean).join(" · ")}
                      </p>
                      <div className="flex flex-wrap gap-1 md:hidden">
                        {d.kids ? <Chip size="sm" variant="soft" color="warning">{D.kids}</Chip> : null}
                        {d.link === "inalambrico" ? <Chip size="sm" variant="soft" color="warning">{D.wireless}</Chip> : null}
                      </div>
                      {d.conflicts ? <p className="text-[var(--warning)]">{fmt(D.conflicts, { n: d.conflicts, ip: d.conflictIp ?? "—" })}</p> : null}
                      {d.net ? <NetLine net={d.net} /> : null}
                    </div>
                  ) : null}
                </li>
              );
            })}
          </ul>
        </div>
      ) : null}
      {rows.length > PAGE_SIZES[0] ? (
        <Pager page={at} pages={pages} total={rows.length} size={size} onPage={goPage} onSize={(n) => { setSize(n); setPage(0); }} label={D.pages} testId="iptv-dev-pager" />
      ) : null}
    </section>
  );
}

function DevicesSection({ api, catalog, onChange }: { api: IptvApi; catalog: Catalog; onChange: () => void }) {
  const [list, setList] = useState<IptvDevice[] | null>(null);
  const [sites, setSites] = useState<IptvSite[]>([]);
  const [view, setView] = useState("all");
  const [query, setQuery] = useState("");
  const [editing, setEditing] = useState<IptvDevice | null>(null);
  const [target, setTarget] = useState<IptvDevice | null>(null);
  const formState = useOverlayState();
  const presetState = useOverlayState();
  const removeState = useOverlayState();
  const load = useCallback(async () => {
    try {
      const [devices, s] = await Promise.all([api.devices(), api.sites()]);
      setList(devices);
      setSites(s);
    } catch {
      setList([]);
    }
  }, [api]);
  useEffect(() => {
    void load();
    // Devices waiting to be enabled show up on their own: the technician is usually standing by the TV.
    const timer = window.setInterval(() => void load(), 5000);
    return () => window.clearInterval(timer);
  }, [load]);
  const changed = () => { void load(); onChange(); };
  if (list === null) return <LoadingView rows={3} />;
  const q = query.trim().toLowerCase();
  const match = (d: IptvDevice) => !q || [d.code, d.mac, d.username, d.subscriberName, d.label].some((v) => v?.toLowerCase().includes(q) || (v && normalizeCode(q) === v));
  const site = sites.find((s) => String(s.subscriberId) === view);
  const inView = (d: IptvDevice) => !site || d.subscriberId === site.subscriberId;
  const waiting = list.filter((d) => d.state === "pendiente" && inView(d) && match(d));
  const enabled = list.filter((d) => d.state !== "pendiente" && inView(d) && match(d));
  const edit = (d: IptvDevice) => { setEditing(d); formState.open(); };
  const name = (id?: string) => catalog.channels.find((c) => c.serviceId === id)?.name;

  return (
    <div className="flex flex-col gap-4">
      <p className="text-sm text-[var(--muted)]">{D.help}</p>
      <div className="flex flex-wrap items-end gap-2">
        <SearchField value={query} onChange={setQuery} aria-label={D.search} className="min-w-60 flex-1">
          <SearchField.Group><SearchField.SearchIcon /><SearchField.Input placeholder={D.search} /><SearchField.ClearButton /></SearchField.Group>
        </SearchField>
        {sites.length > 0 ? (
          <div className="min-w-52">
            <Pick label={D.view} value={view} onChange={setView}
              options={[["all", D.all], ...sites.map((s): [string, string] => [String(s.subscriberId), s.name || s.username])]} />
          </div>
        ) : null}
        <Button variant="secondary" onPress={presetState.open}><Plus size={16} aria-hidden /> {D.presetAdd}</Button>
      </div>
      {site ? <SiteCard key={site.subscriberId} api={api} site={site} onSaved={() => void load()} /> : null}

      <section className="flex flex-col gap-2">
        <h2 className="text-sm font-semibold">{D.waiting} ({waiting.length})</h2>
        {waiting.length === 0 ? <p className="py-3 text-center text-sm text-[var(--muted)]">{D.waitingEmpty}</p> : null}
        <ul className="grid gap-2 sm:grid-cols-2" data-testid="iptv-dev-waiting">
          {waiting.map((d) => (
            <li key={d.id}>
              <Card>
                <Card.Content className="flex flex-col gap-2 text-left">
                  <div className="flex items-center gap-3">
                    <span className="whitespace-nowrap font-mono text-2xl font-bold tracking-widest" data-testid="iptv-dev-code">{d.code}</span>
                    <span className="ml-auto line-clamp-2 min-w-0 text-right text-xs text-[var(--muted)]" title={d.model}>{D.kinds[d.kind] ?? d.kind}{d.model ? ` · ${d.model}` : ""}</span>
                  </div>
                  <p className="text-xs text-[var(--muted)]">
                    {d.mac ? <span className="font-mono">{d.mac} · </span> : null}{fmt(D.registered, { when: when(d.lastSeen || d.created), ip: d.lastIp || d.ip || "—" })}
                  </p>
                  <div className="flex flex-wrap items-center gap-1">
                    <TestChips device={d} />
                    {d.link === "inalambrico" ? <Chip size="sm" variant="soft" color="warning">{D.wireless}</Chip> : null}
                  </div>
                  <div className="flex gap-2">
                    <Button size="sm" variant="primary" onPress={() => { setEditing(d); formState.open(); }}>{D.enable}</Button>
                    <Button size="sm" variant="ghost" aria-label={`${D.remove}: ${d.code}`} onPress={() => { setTarget(d); removeState.open(); }}><Trash2 size={14} /></Button>
                  </div>
                </Card.Content>
              </Card>
            </li>
          ))}
        </ul>
      </section>

      {site ? <RoomGrid devices={enabled} onEdit={edit} /> : null}
      {!site ? (
        <EnabledDevices devices={enabled} channelName={name} onEdit={edit} onRemove={(d) => { setTarget(d); removeState.open(); }} />
      ) : null}

      <AppCard api={api} devices={list ?? []} />

      {formState.isOpen && editing ? <DeviceForm key={editing.id} state={formState} api={api} catalog={catalog} device={editing} onDone={changed} /> : null}
      {presetState.isOpen ? <PresetForm state={presetState} api={api} onDone={changed} /> : null}
      <Confirm state={removeState} title={D.removeTitle} body={D.removeBody} action={D.remove} onConfirm={async () => {
        if (!target) return;
        await api.deleteDevice(target.id);
        toast.success(T.removed);
        changed();
      }} />
    </div>
  );
}

// ---------------------------------------------------------------------------------------------------------------
// Migration

/** A searchable pick of the service an old stream goes to: only services no other stream has, plus "leave out". */
function ServicePick({ value, channels, taken, label, disabled, onChange }: {
  value: string; channels: IptvChannel[]; taken: Set<string>; label: string; disabled: boolean; onChange: (v: string) => void;
}) {
  const options = channels.filter((c) => c.serviceId === value || !taken.has(c.serviceId));
  return (
    <ComboBox selectedKey={value || null} aria-label={label} isDisabled={disabled} menuTrigger="focus" allowsEmptyCollection
      onSelectionChange={(k) => { if (k !== null) onChange(String(k)); }} className="w-full min-w-0">
      <ComboBox.InputGroup>
        <Input placeholder={T.imp.pickService} />
        <ComboBox.Trigger />
      </ComboBox.InputGroup>
      <ComboBox.Popover>
        <ListBox renderEmptyState={() => <p className="px-3 py-2 text-sm text-[var(--muted)]">{T.form.searchNone}</p>}>
          <ListBox.Item key="-" id="-" textValue={T.imp.leaveOut}><span className="text-[var(--muted)]">{T.imp.leaveOut}</span></ListBox.Item>
          {options.map((c) => <ListBox.Item key={c.serviceId} id={c.serviceId} textValue={c.name}><span className="break-words">{c.name}</span></ListBox.Item>)}
        </ListBox>
      </ComboBox.Popover>
    </ComboBox>
  );
}

const REVIEW_PAGE = 40;
type ReviewFilter = "all" | "none" | "similar";

function ImportSection({ api, catalog, isAdmin, onChange }: { api: IptvApi; catalog: Catalog; isAdmin: boolean; onChange: () => void }) {
  const [data, setData] = useState("");
  const [fileName, setFileName] = useState("");
  const [reading, setReading] = useState(false);
  const [report, setReport] = useState<IptvImportReport | null>(null);
  const [map, setMap] = useState<Record<string, string>>({});
  const [busy, setBusy] = useState<"" | "simulate" | "run">("");
  const [error, setError] = useState("");
  const [query, setQuery] = useState("");
  const [filter, setFilter] = useState<ReviewFilter>("all");
  const [shown, setShown] = useState(REVIEW_PAGE);
  const [changed, setChanged] = useState(false);
  const input = useRef<HTMLInputElement>(null);
  const confirmState = useOverlayState();

  const onFile = async (file?: File) => {
    if (!file) return;
    if (file.size > 200 * 1024 * 1024) {
      setError(T.imp.tooBig);
      return;
    }
    setError("");
    setReport(null);
    setMap({});
    setReading(true);
    setFileName(fmt(T.imp.file, { name: file.name, size: `${(file.size / 1024 / 1024).toFixed(1)} MB` }));
    try {
      setData(await file.text());
    } catch {
      setError(T.imp.readFailed);
      setFileName("");
    } finally {
      setReading(false);
    }
  };

  const run = async (dryRun: boolean) => {
    setBusy(dryRun ? "simulate" : "run");
    setError("");
    try {
      const rep = await api.importLines(data, dryRun, map);
      setReport(rep);
      setChanged(false);
      if (!dryRun) {
        toast.success(T.imp.done);
        setMap({});
        onChange();
      }
    } catch (e) {
      setError(errorText(e));
    } finally {
      setBusy("");
    }
  };

  const rows = useMemo((): IptvReviewStream[] => report ? (report.review ?? report.unmatched.map((u) => ({ id: u.id, name: u.name }))) : [], [report]);
  const taken = useMemo(() => takenServices(rows, report?.matches ?? {}, map), [rows, report, map]);
  const nameOf = useMemo(() => new Map(catalog.channels.map((c) => [c.serviceId, c.name])), [catalog.channels]);
  const without = rows.filter((r) => { const c = reviewChoice(r, map); return !c || c === "-"; }).length;
  const similar = rows.filter((r) => r.why === "similar").length;
  const q = query.trim().toLowerCase();
  const visible = rows.filter((r) => {
    const c = reviewChoice(r, map);
    if (filter === "none" && c && c !== "-") return false;
    if (filter === "similar" && r.why !== "similar") return false;
    return !q || r.name.toLowerCase().includes(q) || (nameOf.get(c) ?? "").toLowerCase().includes(q) || r.id === q;
  });
  const choose = (id: string, v: string) => { setMap((m) => ({ ...m, [id]: v })); setChanged(true); };

  return (
    <div className="flex max-w-3xl flex-col gap-4">
      <div>
        <h2 className="text-lg font-semibold">{T.imp.title}</h2>
        <p className="text-sm text-[var(--muted)]">{T.imp.help}</p>
        <p className="mt-1 text-xs text-[var(--muted)]">{T.imp.csvHelp}</p>
      </div>
      {error ? <Danger>{error}</Danger> : null}
      <div className="flex flex-wrap items-center gap-2">
        <input ref={input} type="file" accept=".sql,.csv,.txt,text/plain,text/csv" className="hidden" data-testid="iptv-import-file" onChange={(e) => void onFile(e.target.files?.[0])} />
        <Button variant="secondary" onPress={() => input.current?.click()} isDisabled={!isAdmin || reading || busy !== ""} isPending={reading}><Upload size={14} aria-hidden /> {T.imp.pick}</Button>
        {fileName ? <span className="min-w-0 break-words text-sm text-[var(--muted)]">{reading ? T.imp.reading : fileName}</span> : null}
      </div>
      <TextField value={fileName ? "" : data} onChange={(v) => { setData(v); setFileName(""); setReport(null); setMap({}); }} isDisabled={!isAdmin || Boolean(fileName) || busy !== ""}>
        <Label>{T.imp.paste}</Label>
        <TextArea rows={5} spellCheck={false} className="font-mono text-xs" data-testid="iptv-import-text" />
      </TextField>
      <div className="flex flex-wrap gap-2">
        <Button variant="secondary" isPending={busy === "simulate"} isDisabled={!isAdmin || !data.trim() || reading || busy !== ""} onPress={() => void run(true)}>{changed ? T.imp.simulateAgain : T.imp.simulate}</Button>
        <Button variant="primary" isPending={busy === "run"} isDisabled={!isAdmin || !report?.dryRun || busy !== ""} onPress={confirmState.open}>{T.imp.run}</Button>
      </div>
      {busy ? (
        <div className="flex items-center gap-3 rounded-xl border border-[var(--border)] px-4 py-3 text-sm" role="status" data-testid="iptv-import-busy">
          <Spinner size="sm" />
          <span>{busy === "run" ? T.imp.running : T.imp.simulating}</span>
        </div>
      ) : null}

      {report ? (
        <Card data-testid="iptv-import-report" className={busy ? "opacity-60" : undefined}>
          <Card.Header><Card.Title>{T.imp.report}</Card.Title></Card.Header>
          <Card.Content className="flex flex-col gap-3">
            <p className="text-sm">{report.dryRun ? T.imp.dryRun : T.imp.done}</p>
            <div className="flex flex-wrap gap-2">
              <Chip variant="soft" color="success">{fmt(T.imp.lines, { n: report.lines })}</Chip>
              {report.linesSkipped ? <Chip variant="soft" color="warning">{fmt(T.imp.skipped, { n: report.linesSkipped })}</Chip> : null}
              <Chip variant="soft">{report.bouquets} {T.tabs.bouquets.toLowerCase()}</Chip>
              <Chip variant="soft">{report.categories} {T.tabs.categories.toLowerCase()}</Chip>
              <Chip variant="soft">{fmt(T.imp.matched, { n: report.channelsMatched })}</Chip>
              {similar ? <Chip variant="soft" color="accent">{fmt(T.imp.similarCount, { n: similar })}</Chip> : null}
              {without ? <Chip variant="soft" color="warning">{fmt(T.imp.withoutCount, { n: without })}</Chip> : null}
            </div>
            {report.resellers?.length ? (
              <div className="flex flex-col gap-1" data-testid="iptv-import-resellers">
                <p className="text-sm font-medium">{fmt(T.imp.resellers, { n: report.resellers.length })}</p>
                <p className="text-xs text-[var(--muted)]">{T.imp.resellersHelp}</p>
                <ul className="flex flex-col gap-0.5 text-sm">
                  {report.resellers.map((r) => (
                    <li key={r.username} className="break-words">{fmt(r.exists ? T.imp.resellerExists : T.imp.resellerRow, { user: r.username, lines: r.lines, credits: r.credits })}</li>
                  ))}
                </ul>
              </div>
            ) : null}
            {rows.length > 0 && report.dryRun ? (
              <div className="flex flex-col gap-2" data-testid="iptv-import-review">
                <p className="text-sm font-medium">{fmt(T.imp.review, { n: rows.length })}</p>
                <p className="text-xs text-[var(--muted)]">{T.imp.reviewHelp}</p>
                <div className="flex flex-wrap items-center gap-2">
                  <SearchField value={query} onChange={(v) => { setQuery(v); setShown(REVIEW_PAGE); }} aria-label={T.imp.reviewSearch} className="min-w-0 flex-1 basis-48">
                    <SearchField.Group>
                      <SearchField.SearchIcon />
                      <SearchField.Input placeholder={T.imp.reviewSearch} />
                      <SearchField.ClearButton />
                    </SearchField.Group>
                  </SearchField>
                  <div className="flex flex-wrap gap-1" role="group" aria-label={T.imp.reviewFilter}>
                    {(["all", "none", "similar"] as const).map((f) => (
                      <Button key={f} size="sm" variant={filter === f ? "primary" : "ghost"} onPress={() => { setFilter(f); setShown(REVIEW_PAGE); }}>
                        {f === "all" ? T.imp.filterAll : f === "none" ? T.imp.filterNone : T.imp.filterSimilar}
                      </Button>
                    ))}
                  </div>
                </div>
                {visible.length === 0 ? <p className="text-sm text-[var(--muted)]">{T.form.searchNone}</p> : (
                  <ul className="flex flex-col divide-y divide-[var(--border)]">
                    {visible.slice(0, shown).map((r) => {
                      const c = reviewChoice(r, map);
                      return (
                        <li key={r.id} className="grid gap-2 py-2 text-sm sm:grid-cols-[minmax(0,1fr)_16rem] sm:items-center">
                          <div className="flex min-w-0 flex-wrap items-center gap-x-2 gap-y-1">
                            <span className="font-mono text-xs text-[var(--muted)]">{r.id}</span>
                            <span className="min-w-0 break-words">{r.name}</span>
                            {r.why === "similar" && map[r.id] === undefined ? <Chip size="sm" variant="soft" color="accent">{fmt(T.imp.similar, { n: r.score ?? 0 })}</Chip> : null}
                            {!c || c === "-" ? <Chip size="sm" variant="soft" color="warning">{c === "-" ? T.imp.leftOut : T.imp.noService}</Chip> : null}
                          </div>
                          <ServicePick value={c} channels={catalog.channels} taken={taken} disabled={!isAdmin || busy !== ""}
                            label={fmt(T.imp.pickFor, { name: r.name })} onChange={(v) => choose(r.id, v)} />
                        </li>
                      );
                    })}
                  </ul>
                )}
                {visible.length > shown ? (
                  <Button size="sm" variant="secondary" className="self-start" onPress={() => setShown(shown + REVIEW_PAGE)}>
                    {fmt(T.imp.more, { n: Math.min(REVIEW_PAGE, visible.length - shown), left: visible.length - shown })}
                  </Button>
                ) : null}
                {changed ? <p className="text-xs text-[var(--muted)]">{T.imp.changedHelp}</p> : null}
              </div>
            ) : null}
            {report.errors.length > 0 ? (
              <details>
                <summary className="cursor-pointer text-sm">{T.imp.errors} ({report.errors.length})</summary>
                <ul className="mt-1 max-h-48 overflow-y-auto break-words font-mono text-xs text-[var(--muted)]">{report.errors.map((e, i) => <li key={i}>{e}</li>)}</ul>
              </details>
            ) : null}
          </Card.Content>
        </Card>
      ) : null}

      <Confirm state={confirmState} danger={false} title={T.imp.confirmTitle} action={T.imp.run}
        body={fmt(T.imp.confirmBody, { lines: report?.lines ?? 0, bouquets: report?.bouquets ?? 0, categories: report?.categories ?? 0 })}
        onConfirm={() => run(false)} />
    </div>
  );
}

// ---------------------------------------------------------------------------------------------------------------
// Settings

/** The reconciliation with Argos: the last sweep, what it found, and a button to sweep now. */
function ArgosSyncCard({ api, connected }: { api: IptvApi; connected: boolean }) {
  const [v, setV] = useState<ArgosSync | null>(null);
  const [pending, setPending] = useState(false);
  useEffect(() => {
    void api.argosSync().then(setV, () => setV(null));
  }, [api]);
  const list = (title: string, items: string[], help?: string) => items.length ? (
    <div className="flex flex-col gap-1">
      <span className="text-sm font-medium">{fmt(title, { n: items.length })}</span>
      {help ? <span className="text-xs text-[var(--muted)]">{help}</span> : null}
      <ul className="max-h-32 overflow-y-auto font-mono text-xs">{items.map((s) => <li key={s}>{s}</li>)}</ul>
    </div>
  ) : null;
  return (
    <Card data-testid="iptv-sync">
      <Card.Header>
        <Card.Title>{T.set.syncTitle}</Card.Title>
        <Card.Description>{T.set.syncHelp}</Card.Description>
      </Card.Header>
      <Card.Content className="flex flex-col gap-3">
        {!connected ? <Alert status="warning"><Alert.Indicator /><Alert.Content><Alert.Description>{T.set.outNotConnected}</Alert.Description></Alert.Content></Alert> : null}
        <div className="flex flex-wrap items-center gap-2">
          <span className="text-sm">
            {v?.started ? fmt(T.set.syncLast, { when: when(v.started), read: v.read, applied: v.applied }) + (v.full ? ` · ${T.set.syncFull}` : "") : T.set.syncNever}
          </span>
          <Button size="sm" variant="secondary" className="ml-auto" isPending={pending} isDisabled={!connected} onPress={async () => {
            setPending(true);
            try {
              const r = await api.syncArgosNow();
              setV(r);
              if (r.error) toast.danger(r.error);
              else toast.success(fmt(T.set.syncDone, { applied: r.applied }));
            } catch (e) {
              toast.danger(errorText(e));
            } finally {
              setPending(false);
            }
          }}>{T.set.syncNow}</Button>
        </div>
        {v?.error ? <Danger>{v.error}</Danger> : null}
        {v ? (
          <>
            {list(T.set.syncUnknown, v.unknown ?? [], T.set.syncUnknownHelp)}
            {list(T.set.syncMissing, v.missing ?? [], T.set.syncMissingHelp)}
            {list(T.set.syncProblems, v.problems ?? [])}
          </>
        ) : null}
      </Card.Content>
    </Card>
  );
}

/** The notices to Argos: what is queued, what Argos refused, and a way to send those again. */
function ArgosOutboxCard({ api, connected }: { api: IptvApi; connected: boolean }) {
  const [v, setV] = useState<ArgosOutbox | null>(null);
  const load = useCallback(async () => {
    try {
      setV(await api.argosOutbox());
    } catch {
      setV(null);
    }
  }, [api]);
  useEffect(() => {
    void load();
    const timer = window.setInterval(() => void load(), 15_000);
    return () => window.clearInterval(timer);
  }, [load]);
  return (
    <Card data-testid="iptv-outbox">
      <Card.Header>
        <Card.Title>{T.set.outTitle}</Card.Title>
        <Card.Description>{T.set.outHelp}</Card.Description>
      </Card.Header>
      <Card.Content className="flex flex-col gap-3">
        {!connected ? <Alert status="warning"><Alert.Indicator /><Alert.Content><Alert.Description>{T.set.outNotConnected}</Alert.Description></Alert.Content></Alert> : null}
        {v ? (
          <>
            <div className="flex flex-wrap items-center gap-2">
              <Chip variant="soft">{fmt(T.set.outPending, { n: v.pending })}</Chip>
              <Chip variant="soft" color={v.failed ? "danger" : "default"}>{fmt(T.set.outFailed, { n: v.failed })}</Chip>
              <Chip variant="soft" color="success">{fmt(T.set.outSent, { n: v.sentDay })}</Chip>
              {v.failed ? (
                <Button size="sm" variant="secondary" className="ml-auto" onPress={async () => {
                  try {
                    const r = await api.retryArgosOutbox();
                    toast.success(fmt(T.set.outRetried, { n: r.retried }));
                    void load();
                  } catch (e) {
                    toast.danger(errorText(e));
                  }
                }}>{T.set.outRetry}</Button>
              ) : null}
            </div>
            {v.items.length === 0 ? <p className="text-sm text-[var(--muted)]">{T.set.outEmpty}</p> : (
              <ul className="max-h-60 overflow-y-auto text-sm">
                {v.items.map((n) => (
                  <li key={n.id} className="flex flex-col border-b border-[var(--border)] py-1 last:border-0">
                    <span className="flex flex-wrap items-center gap-2">
                      <span className="min-w-0 flex-1 truncate">{n.what}</span>
                      <span className={`text-xs ${n.failed ? "text-[var(--danger)]" : "text-[var(--muted)]"}`}>
                        {n.failed ? T.set.outRefused : n.doneAt ? fmt(T.set.outDone, { when: when(n.doneAt) }) : fmt(T.set.outNext, { when: when(n.nextAt) })}
                      </span>
                    </span>
                    {n.lastError && !n.doneAt ? <span className="text-xs text-[var(--muted)]">{n.lastError}</span> : null}
                  </li>
                ))}
              </ul>
            )}
          </>
        ) : null}
      </Card.Content>
    </Card>
  );
}

/**
 * The operator's channel a subscriber cut for not paying can still watch from the payment screen: one of the
 * channels, or one built here from a card (a title and a line of text) that Nodo plays with no source.
 */
function OperatorChannelCard({ client, api, channels, value, onChange, onBuilt, disabled }: {
  client: AgentClient; api: IptvApi; channels: IptvChannel[]; value: number; onChange: (streamId: number) => void; onBuilt: () => void; disabled: boolean;
}) {
  const O = T.cutChannel;
  const build = useOverlayState();
  const [name, setName] = useState<string>(O.defaultName);
  const [title, setTitle] = useState<string>(O.defaultTitle);
  const [text, setText] = useState<string>(O.defaultText);
  const [background, setBackground] = useState<SlateBackground>("gradient");
  const [pending, setPending] = useState(false);
  const [error, setError] = useState("");
  const chosen = channels.find((c) => c.streamId === value);
  // Building the card into a clip needs FFmpeg on the server: say so before, not after the channel stays black.
  const [noFFmpeg, setNoFFmpeg] = useState(false);
  useEffect(() => { void client.info().then((i) => setNoFFmpeg(!i.ffmpeg)).catch(() => undefined); }, [client]);
  const options: Array<[string, string]> = [["0", O.none], ...channels.filter((c) => !c.hidden).map((c): [string, string] => [String(c.streamId), `${c.number ? `${c.number} · ` : ""}${c.name}`])];

  const create = async () => {
    setPending(true);
    setError("");
    try {
      const view = await client.create(cardChannel(name.trim() || O.defaultName, title.trim(), text.trim(), background));
      // The IPTV catalog numbers the new service at once: find its stream id to point the setting at it.
      const fresh = await api.channels();
      const made = fresh.find((c) => c.serviceId === view.service.id);
      if (made) onChange(made.streamId);
      onBuilt();
      build.close();
      toast.success(O.built);
    } catch (e) {
      setError(errorText(e));
    }
    setPending(false);
  };

  return (
    <Card>
      <Card.Header>
        <Card.Title>{O.title}</Card.Title>
        <Card.Description>{O.help}</Card.Description>
      </Card.Header>
      <Card.Content className="flex flex-col gap-3">
        <div className="flex flex-wrap items-end gap-2">
          <div className="min-w-60 flex-1">
            <Pick label={O.pick} value={String(chosen ? value : 0)} onChange={(v) => onChange(Number(v))} options={options} disabled={disabled} />
          </div>
          <Button variant="secondary" isDisabled={disabled} onPress={build.open} data-testid="iptv-cut-build"><Plus size={16} aria-hidden /> {O.build}</Button>
        </div>
        <p className="text-xs text-[var(--muted)]">{chosen ? fmt(O.chosen, { name: chosen.name }) : O.noneHelp}</p>
        {noFFmpeg ? (
          <Alert status="warning"><Alert.Indicator /><Alert.Content><Alert.Description>
            {O.noFFmpeg} <a className="underline" href={hrefFor({ name: "binaries" })}>{O.noFFmpegAction}</a>
          </Alert.Description></Alert.Content></Alert>
        ) : null}
      </Card.Content>
      <ResponsiveOverlay state={build} title={O.buildTitle}
        footer={<Button variant="primary" isPending={pending} isDisabled={!title.trim()} onPress={() => void create()}>{O.create}</Button>}>
        <div className="flex flex-col gap-3">
          <p className="text-sm text-[var(--muted)]">{O.buildHelp}</p>
          {error ? <Danger>{error}</Danger> : null}
          <Field label={O.name} value={name} onChange={setName} />
          <Field label={O.cardTitle} help={O.cardTitleHelp} value={title} onChange={(v) => setTitle(v.slice(0, SLATE_TITLE_MAX))} testId="iptv-cut-title" />
          <Field label={O.cardText} help={O.cardTextHelp} value={text} onChange={(v) => setText(v.slice(0, SLATE_TEXT_MAX))} />
          <Pick label={O.background} value={background} onChange={(v) => setBackground(v as SlateBackground)}
            options={(["gradient", "dark", "bars", "grid"] as const).map((b): [string, string] => [b, O.backgrounds[b]])} />
          <p className="text-xs text-[var(--muted)]">{O.later}</p>
        </div>
      </ResponsiveOverlay>
    </Card>
  );
}

/** Alerts outside the panel: a Telegram chat and/or a webhook, for a zone that got worse or a TV waiting. */
function AlertsCard({ api, value, saved, onChange, disabled }: { api: IptvApi; value: IptvAlerts; saved?: IptvAlerts; onChange: (a: IptvAlerts) => void; disabled: boolean }) {
  const A = T.set.alerts;
  const [status, setStatus] = useState<{ lastSent?: number; lastError?: string; errorAt?: number } | null>(null);
  const [testing, setTesting] = useState(false);
  const read = useCallback(() => void api.alerts().then(setStatus).catch(() => undefined), [api]);
  useEffect(read, [read]);
  const set = (patch: Partial<IptvAlerts>) => onChange({ ...value, ...patch });
  const hasToken = value.telegramToken === "set";
  // What the test uses is what is saved: say so when the form has changes not saved yet.
  const unsaved = JSON.stringify(value) !== JSON.stringify(saved ?? { zones: true, devices: true });
  const errorNewer = status?.lastError && (status.errorAt ?? 0) >= (status.lastSent ?? 0);
  return (
    <Card>
      <Card.Header>
        <Card.Title>{A.title}</Card.Title>
        <Card.Description>{A.help}</Card.Description>
      </Card.Header>
      <Card.Content className="flex flex-col gap-3">
        <div className="grid gap-3 sm:grid-cols-2">
          <div className="flex flex-col gap-1">
            <Field label={A.token} type="password" value={hasToken || value.telegramToken === "-" ? "" : value.telegramToken ?? ""} onChange={(v) => set({ telegramToken: v })}
              disabled={disabled} placeholder={hasToken ? A.tokenSaved : "123456:ABC…"} testId="iptv-alerts-token" />
            {hasToken && !disabled ? <Button size="sm" variant="ghost" className="self-start" onPress={() => set({ telegramToken: "-" })}><Trash2 size={14} aria-hidden /> {A.tokenRemove}</Button> : null}
          </div>
          <Field label={A.chat} help={A.chatHelp} value={value.telegramChat ?? ""} onChange={(v) => set({ telegramChat: v })} disabled={disabled} placeholder="-1001234567890" />
        </div>
        <p className="text-xs text-[var(--muted)]">{A.tokenHelp}</p>
        <Field label={A.webhook} help={A.webhookHelp} value={value.webhook ?? ""} onChange={(v) => set({ webhook: v })} disabled={disabled} placeholder="https://" />
        <div className="flex flex-col gap-2">
          <SwitchField label={A.zones} isSelected={value.zones} onChange={(zones) => set({ zones })} isDisabled={disabled} />
          <SwitchField label={A.devices} isSelected={value.devices} onChange={(devices) => set({ devices })} isDisabled={disabled} />
          <SwitchField label={A.channels} isSelected={Boolean(value.channels)} onChange={(channels) => set({ channels })} isDisabled={disabled} />
        </div>
        {errorNewer ? <p className="text-xs text-[var(--danger)]">{fmt(A.failed, { error: status?.lastError ?? "", when: when(status?.errorAt) })}</p>
          : status?.lastSent ? <p className="text-xs text-[var(--muted)]">{fmt(A.lastSent, { when: when(status.lastSent) })}</p> : null}
        <div className="flex flex-wrap items-center gap-3">
          <Button size="sm" variant="secondary" isDisabled={disabled || testing || unsaved} onPress={async () => {
            setTesting(true);
            try {
              await api.testAlert();
              toast.success(A.testSent);
            } catch (e) {
              toast.danger(errorText(e));
            }
            setTesting(false);
            read();
          }}>{testing ? <Spinner size="sm" /> : <Send size={14} aria-hidden />} {A.test}</Button>
          {unsaved ? <span className="text-xs text-[var(--muted)]">{A.saveFirst}</span> : null}
        </div>
      </Card.Content>
    </Card>
  );
}

/** The guide of the days ahead: XMLTV addresses, and how the last import went. */
function GuideCard({ api, value, onChange, disabled }: { api: IptvApi; value: string; onChange: (v: string) => void; disabled: boolean }) {
  const G = T.set.guide;
  const [state, setState] = useState<GuideState | null>(null);
  const [waiting, setWaiting] = useState(false);
  const read = useCallback(() => api.guide().then((s) => { setState(s); return s; }), [api]);
  useEffect(() => { void read().catch(() => undefined); }, [read]);
  // After "Actualizar ahora", read it again until the import ends (a big guide takes a while).
  useEffect(() => {
    if (!waiting) return;
    const started = Date.now();
    const timer = window.setInterval(() => {
      void read().then((s) => {
        if ((!s.running && Date.now() - started > 3000) || Date.now() - started > 180_000) setWaiting(false);
      }).catch(() => setWaiting(false));
    }, 2000);
    return () => window.clearInterval(timer);
  }, [waiting, read]);
  const failed = state?.sources?.filter((s) => s.error) ?? [];
  // One row per source, in order (the first is the base); blank rows stay while being filled, saving drops them.
  const rows = value === "" ? [""] : value.split("\n");
  const setRows = (next: string[]) => onChange(next.join("\n"));
  const [added, setAdded] = useState(false); // a row just added takes the cursor
  return (
    <Card>
      <Card.Header>
        <Card.Title>{G.title}</Card.Title>
        <Card.Description>{G.help}</Card.Description>
      </Card.Header>
      <Card.Content className="flex flex-col gap-3">
        <div className="flex flex-col gap-2" data-testid="iptv-guide-sources">
          <div>
            <p className="text-sm font-medium">{G.sources}</p>
            <p className="text-xs text-[var(--muted)]">{G.sourcesHelp}</p>
          </div>
          <ol className="flex flex-col gap-2">
            {rows.map((url, i) => {
              const got = state?.sources?.find((s) => s.url === url.trim());
              return (
                <li key={i} className={`flex min-w-0 flex-col gap-2 rounded-xl border p-3 ${i === 0 ? "border-[color-mix(in_oklab,var(--accent)_45%,var(--border))] bg-[color-mix(in_oklab,var(--accent)_6%,var(--surface))]" : "border-[var(--border)] bg-[var(--surface)]"}`}
                  data-testid={`iptv-guide-source-${i}`}>
                  <div className="flex min-w-0 items-center gap-2">
                    <span className={`shrink-0 rounded-full px-2.5 py-0.5 text-xs font-semibold ${i === 0 ? "bg-[var(--accent)] text-[var(--accent-foreground)]" : "bg-[var(--surface-secondary)]"}`}>
                      {i === 0 ? G.base : fmt(G.extra, { n: i + 1 })}
                    </span>
                    <Input fullWidth variant="secondary" aria-label={fmt(G.sourceUrl, { n: i + 1 })} value={url} disabled={disabled} spellCheck={false}
                      autoCapitalize="none" autoCorrect="off" placeholder="https://proveedor.example/guia.xml.gz" className="min-w-0 flex-1 font-mono text-xs"
                      autoFocus={added && i === rows.length - 1} onBlur={() => setAdded(false)}
                      onChange={(e) => setRows(rows.map((x, k) => (k === i ? e.target.value : x)))} />
                    {i > 0 ? <Button isIconOnly size="sm" variant="ghost" isDisabled={disabled} aria-label={`${G.makeBase}: ${i + 1}`}
                      onPress={() => setRows([url, ...rows.filter((_, k) => k !== i)])}><ArrowUp size={14} /></Button> : null}
                    {rows.length > 1 ? <Button isIconOnly size="sm" variant="ghost" isDisabled={disabled} aria-label={`${G.removeSource}: ${i + 1}`}
                      onPress={() => setRows(rows.filter((_, k) => k !== i))}><Trash2 size={14} /></Button> : null}
                  </div>
                  {url.trim() ? (
                    <p className={`text-xs ${got?.error ? "text-[var(--danger)]" : "text-[var(--muted)]"}`}>
                      {got ? (got.error ? got.error : got.channels === 0 && i > 0 ? G.sourceNone
                        : fmt(G.sourceGave, { channels: got.channels ?? 0, programmes: got.programmes.toLocaleString("es") })) : G.sourceNew}
                    </p>
                  ) : null}
                </li>
              );
            })}
          </ol>
          <div className="flex flex-wrap items-center gap-3">
            <Button size="sm" variant="ghost" isDisabled={disabled || rows.length >= 5 || !rows[rows.length - 1]?.trim()} onPress={() => { setAdded(true); setRows([...rows, ""]); }}
              data-testid="iptv-guide-add"><Plus size={14} aria-hidden /> {G.addSource}</Button>
            {rows.length >= 5 ? <span className="text-xs text-[var(--muted)]">{G.maxSources}</span> : null}
          </div>
        </div>
        {state?.fetched ? (
          <div className="flex flex-col gap-2 rounded-xl bg-[var(--surface-secondary)] p-3 text-sm" data-testid="iptv-guide-state">
            <p>
              <span className="font-semibold">{fmt(G.channels, { n: state.channels })}</span>
              <span className="text-[var(--muted)]"> · {fmt(G.programmes, { n: state.programmes.toLocaleString("es") })} · {fmt(G.fetched, { when: when(state.fetched) })}</span>
            </p>
            {failed.length ? <p className="text-xs text-[var(--danger)]">{fmt(G.failedN, { n: failed.length })}</p> : null}
            {state.unmatched?.length ? (
              <p className="text-xs text-[var(--muted)]">{fmt(G.unmatched, { names: state.unmatched.slice(0, 8).join(", ") + (state.unmatched.length > 8 ? "…" : "") })}</p>
            ) : null}
          </div>
        ) : <p className="text-xs text-[var(--muted)]">{G.never}</p>}
        {state?.signal ? <p className="text-xs text-[var(--muted)]" data-testid="iptv-guide-signal">{fmt(G.signal, { n: state.signal })}</p> : null}
        <div>
          <Button size="sm" variant="secondary" isDisabled={waiting || !value.trim()} onPress={async () => {
            try {
              await api.refreshGuide();
              setWaiting(true);
            } catch (e) {
              toast.danger(errorText(e));
            }
          }}>{waiting || state?.running ? <Spinner size="sm" /> : <RefreshCw size={14} aria-hidden />} {waiting || state?.running ? G.running : G.refresh}</Button>
        </div>
      </Card.Content>
    </Card>
  );
}

const SETTINGS_PARTS = ["server", "payment", "guide", "alerts", "cut", "app", "blocks", "argos"] as const;
type SettingsPart = (typeof SETTINGS_PARTS)[number];

/** The settings as they would be saved: the draft and the saved config go through it to tell whether anything changed. */
function settingsPayload(c: IptvConfig, text: { nets: string; wnets: string; guides: string; allow: string }): IptvConfig {
  const lines = (s: string) => s.split(/\s+/).map((x) => x.trim()).filter(Boolean);
  return { ...c, multicastNetworks: lines(text.nets), wirelessNetworks: lines(text.wnets), guideSources: lines(text.guides),
    argos: { ...c.argos, allowIps: lines(text.allow) } };
}

type RelayItem = { id: string; name: string; logo?: string };

function RelayLogo({ item }: { item?: RelayItem }) {
  return item?.logo
    ? <img src={item.logo} alt="" className="size-7 shrink-0 rounded-lg bg-white/10 object-contain" />
    : <span className="grid size-7 shrink-0 place-items-center rounded-lg bg-[var(--surface-secondary)] text-xs font-bold" aria-hidden>{(item?.name ?? "?").slice(0, 1).toUpperCase()}</span>;
}

/**
 * The servers «Otro servidor» may open, picked by name from the Nodo service's catalog: nobody types or sees an
 * address. Each one shows whether the service authorizes it and until when.
 */
function RelayPicker({ api, value, state, licensed, disabled, onChange }: {
  api: ReturnType<typeof iptvApi>; value: string[]; state: NonNullable<IptvConfig["xtreamRelayState"]>; licensed: boolean; disabled: boolean;
  onChange: (ids: string[]) => void;
}) {
  const [items, setItems] = useState<RelayItem[] | null>(null);
  const [error, setError] = useState("");
  const [query, setQuery] = useState("");
  useEffect(() => {
    if (!licensed) return;
    let live = true;
    api.relayCatalog().then((r) => { if (live) { setItems(r.servers); setError(r.error ?? ""); } }, (e) => { if (live) setError(errorText(e)); });
    return () => { live = false; };
  }, [api, licensed]);
  const byId = new Map((items ?? []).map((i) => [i.id, i]));
  const left = (items ?? []).filter((i) => !value.includes(i.id));
  return (
    <div className="flex flex-col gap-2" data-testid="iptv-relay">
      <p className="text-sm font-medium">{T.set.xtreamRelay}</p>
      {!licensed ? <p className="text-xs text-[var(--muted)]">{T.set.relayNeedsLicense}</p> : (
        <ComboBox selectedKey={null} inputValue={query} onInputChange={setQuery} aria-label={T.set.relayAdd} isDisabled={disabled || !items}
          menuTrigger="focus" allowsEmptyCollection
          onSelectionChange={(k) => { if (k !== null) onChange([...value, String(k)]); setQuery(""); }}>
          <ComboBox.InputGroup>
            <Input placeholder={items ? T.set.relayAdd : T.set.relayLoading} data-testid="iptv-relay-search" />
            <ComboBox.Trigger />
          </ComboBox.InputGroup>
          <ComboBox.Popover>
            <ListBox renderEmptyState={() => <p className="px-3 py-2 text-sm text-[var(--muted)]">{items?.length ? T.form.searchNone : T.set.relayEmpty}</p>}>
              {left.map((i) => (
                <ListBox.Item key={i.id} id={i.id} textValue={i.name}>
                  <span className="flex items-center gap-2"><RelayLogo item={i} /><span className="break-words">{i.name}</span></span>
                </ListBox.Item>
              ))}
            </ListBox>
          </ComboBox.Popover>
        </ComboBox>
      )}
      {error ? <p className="text-xs text-[var(--danger)]" title={error}>{T.set.relayCatalogError}</p> : null}
      {value.length ? (
        <ul className="flex flex-col gap-1.5" data-testid="iptv-relay-state">
          {value.map((id) => {
            const s = state.find((x) => x.id === id);
            const item = byId.get(id) ?? (s?.name ? { id, name: s.name } : undefined);
            const on = Boolean(s?.allowed && (s.until ?? 0) * 1000 > Date.now());
            return (
              <li key={id} className="flex flex-wrap items-center gap-2 rounded-xl border border-[var(--border)] px-3 py-2 text-sm">
                <RelayLogo item={item} />
                <span className="min-w-0 flex-1 basis-32 break-words font-medium">{item?.name ?? T.set.relayUnknown}</span>
                {s ? (
                  <>
                    <Chip size="sm" variant="soft" color={on ? "success" : "danger"}>{on ? T.set.relayOn : T.set.relayOff}</Chip>
                    <span className="text-xs text-[var(--muted)]">{on && s.until ? fmt(T.set.relayUntil, { date: new Date(s.until * 1000).toLocaleDateString("es") }) : s.message || ""}</span>
                  </>
                ) : <span className="text-xs text-[var(--muted)]">{T.set.relayPending}</span>}
                <Button isIconOnly size="sm" variant="ghost" aria-label={fmt(T.set.relayRemove, { name: item?.name ?? id })} isDisabled={disabled}
                  onPress={() => onChange(value.filter((x) => x !== id))}><X size={14} /></Button>
              </li>
            );
          })}
        </ul>
      ) : null}
      <p className="text-xs text-[var(--muted)]">{T.set.xtreamRelayHelp}</p>
    </div>
  );
}



/** The settings text fields of a config, as the draft edits them. */
const settingsText = (c: IptvConfig) => ({
  nets: (c.multicastNetworks ?? []).join("\n"), wnets: (c.wirelessNetworks ?? []).join("\n"),
  guides: (c.guideSources ?? []).join("\n"), allow: (c.argos.allowIps ?? []).join("\n"),
});

/**
 * The server's settings, one part at a time: a menu of parts (with what each holds now) and the part being worked on.
 * Every part edits one draft; a bar floats at the bottom only while the draft differs from what is saved, with undo
 * and save, so nobody scrolls to find the button or leaves changes behind without noticing.
 */
function SettingsSection({ api, client, channels, config, isAdmin, host, onSaved, onCatalog }: {
  api: IptvApi; client: AgentClient; channels: IptvChannel[]; config: IptvConfig; isAdmin: boolean; host: string; onSaved: (c: IptvConfig) => void; onCatalog: () => void;
}) {
  const [base, setBase] = useState(config);
  const [c, setC] = useState(config);
  const [text, setText] = useState(() => settingsText(config));
  // The node's own name: what players see while the IPTV name is empty.
  const nodeName = useAgentInfo((s) => s.name);
  const [partId, setPart] = useSection("iptvSettings", SETTINGS_PARTS as unknown as string[]);
  const part = partId as SettingsPart;
  const rail = usePrefs((s) => s.navRail);
  const [key, setKey] = useState<{ publicKey: string; keyId: string } | null>(null);
  const [seed, setSeed] = useState("");
  useEffect(() => {
    void api.siteKey().then(setKey).catch(() => setKey(null));
  }, [api]);
  const [shown, setShown] = useState<{ token: string; secret: string } | null>(null);
  const [error, setError] = useState("");
  const [pending, setPending] = useState(false);
  const setArgos = (patch: Partial<IptvConfig["argos"]>) => setC((p) => ({ ...p, argos: { ...p.argos, ...patch } }));
  const setTextField = (k: keyof ReturnType<typeof settingsText>) => (v: string) => setText((p) => ({ ...p, [k]: v }));
  const hasSecrets = c.argos.token === "set" && c.argos.secret === "set";
  const endpoint = `${playerUrls(c.listen, host, "", "").server}/integracion/`;

  const draft = settingsPayload(c, text);
  const saved = settingsPayload(base, settingsText(base));
  // Which parts hold a change, for the dots of the menu.
  const pick = (x: IptvConfig): Record<SettingsPart, unknown> => ({
    server: [x.listen, x.extraPorts ?? [], (x.publicUrls ?? []).map((u) => u.trim()).filter(Boolean), x.serverName, x.supportPhone, !!x.monoLogos], payment: x.payment, guide: x.guideSources, alerts: x.alerts, cut: x.cutChannel,
    app: [x.multicastNetworks, x.wirelessNetworks, x.xtreamRelay ?? [], x.license ?? ""],
    blocks: [(x.blocks?.ips ?? []).map((s) => s.trim()).filter(Boolean), (x.blocks?.agents ?? []).map((s) => s.trim()).filter(Boolean)],
    argos: [x.argos.enabled, x.argos.allowIps, x.argos.url, x.argos.companyId, x.argos.outToken, x.argos.outSecret],
  });
  const now = pick(draft);
  const was = pick(saved);
  const changed = (Object.keys(now) as SettingsPart[]).filter((k) => !sameSettings(now[k], was[k]));
  const dirty = changed.length > 0;

  // Leaving the panel (reload, closing the tab) with changes asks first.
  useEffect(() => {
    if (!dirty) return;
    const stop = (e: BeforeUnloadEvent) => { e.preventDefault(); };
    window.addEventListener("beforeunload", stop);
    return () => window.removeEventListener("beforeunload", stop);
  }, [dirty]);

  const undo = () => {
    setC(base);
    setText(settingsText(base));
    setError("");
  };

  const save = async () => {
    setPending(true);
    setError("");
    try {
      const next = await api.saveConfig(draft);
      setBase(next);
      setC(next);
      setText(settingsText(next));
      onSaved(next);
      toast.success(T.saved);
    } catch (e) {
      setError(errorText(e));
    }
    setPending(false);
  };

  const cut = channels.find((x) => x.streamId === c.cutChannel);
  const argosOn = Boolean(config.argos.url && config.argos.outToken === "set" && config.argos.outSecret === "set");
  const count = (s: string) => s.split(/\s+/).filter(Boolean).length;
  const parts: { id: SettingsPart; icon: ReactNode; title: string; now: string }[] = [
    { id: "server", icon: <Power size={16} aria-hidden />, title: T.set.server, now: c.listen ? fmt(T.set.nowListen, { listen: c.listen }) : T.set.nowOff },
    { id: "payment", icon: <Wallet size={16} aria-hidden />, title: T.set.payTitle,
      now: fmt(T.set.nowAccounts, { n: (c.payment?.accounts ?? []).length }) },
    { id: "guide", icon: <Tv size={16} aria-hidden />, title: T.set.partGuide, now: fmt(T.set.nowSources, { n: count(text.guides) }) },
    { id: "alerts", icon: <Bell size={16} aria-hidden />, title: T.set.partAlerts, now: T.set.nowAlerts },
    { id: "cut", icon: <Megaphone size={16} aria-hidden />, title: T.set.partCut, now: c.cutChannel ? (cut?.name ?? String(c.cutChannel)) : T.set.nowNoCut },
    { id: "app", icon: <Network size={16} aria-hidden />, title: T.set.appTitle, now: fmt(T.set.nowNets, { n: count(text.nets) + count(text.wnets) }) },
    { id: "blocks", icon: <Ban size={16} aria-hidden />, title: T.set.blocks.title,
      now: fmt(T.set.blocks.now, { n: (c.blocks?.ips ?? []).filter((x) => x.trim()).length + (c.blocks?.agents ?? []).filter((x) => x.trim()).length }) },
    { id: "argos", icon: <Link2 size={16} aria-hidden />, title: T.set.partArgos, now: c.argos.enabled ? T.set.nowArgosOn : T.set.nowArgosOff },
  ];
  // Each part is a view of its own in the sidebar's submenu, marked there while it holds changes not saved.
  usePublishSections(parts.map((p) => ({ id: p.id, label: p.title, mark: changed.includes(p.id) ? "warning" as const : undefined })), part);
  const shownPart = parts.find((p) => p.id === part) ?? parts[0]!;

  const body: Record<SettingsPart, ReactNode> = {
    server: (
      <Card>
        <Card.Header><Card.Title>{T.set.server}</Card.Title><Card.Description>{T.set.serverHelp}</Card.Description></Card.Header>
        <Card.Content className="grid gap-3 sm:grid-cols-2">
          <Field label={T.set.listen} help={T.set.listenHelp} value={c.listen} onChange={(v) => setC({ ...c, listen: v })} disabled={!isAdmin} placeholder=":8080" testId="iptv-listen" />
          <Field label={T.set.serverName} value={c.serverName ?? ""} onChange={(v) => setC({ ...c, serverName: v })} disabled={!isAdmin}
            placeholder={nodeName ?? undefined} help={nodeName ? fmt(T.set.serverNameHelp, { name: nodeName }) : T.set.serverNameHelpNone} />
          <Field label={T.set.supportPhone} help={T.set.supportHelp} value={c.supportPhone ?? ""} onChange={(v) => setC({ ...c, supportPhone: v })} disabled={!isAdmin} />
          <div className="sm:col-span-2">
            <TextField value={(c.publicUrls ?? []).join("\n")} onChange={(v) => setC({ ...c, publicUrls: v.split("\n") })} isDisabled={!isAdmin}>
              <Label>{T.set.publicUrls}</Label>
              <TextArea fullWidth rows={2} placeholder="https://tv.example" className="font-mono text-sm" />
              <p className="text-xs text-[var(--muted)]">{T.set.publicUrlsHelp}</p>
            </TextField>
          </div>
          <div className="sm:col-span-2">
            <PortsField api={api} listen={c.listen} value={c.extraPorts ?? []} onChange={(extraPorts) => setC({ ...c, extraPorts })} disabled={!isAdmin || !c.listen} />
          </div>
          <div className="sm:col-span-2" data-testid="iptv-mono-logos">
            <SwitchField label={T.set.monoLogos} help={T.set.monoLogosHelp} isSelected={!!c.monoLogos} isDisabled={!isAdmin}
              onChange={(monoLogos) => setC({ ...c, monoLogos })} />
          </div>
        </Card.Content>
      </Card>
    ),
    payment: <PaymentCard value={c.payment ?? {}} onChange={(payment) => setC({ ...c, payment })} disabled={!isAdmin} />,
    guide: <GuideCard api={api} value={text.guides} onChange={setTextField("guides")} disabled={!isAdmin} />,
    alerts: <AlertsCard api={api} value={c.alerts ?? { zones: true, devices: true }} saved={base.alerts} onChange={(alerts) => setC({ ...c, alerts })} disabled={!isAdmin} />,
    cut: <OperatorChannelCard client={client} api={api} channels={channels} value={c.cutChannel ?? 0} disabled={!isAdmin}
      onChange={(cutChannel) => setC({ ...c, cutChannel })} onBuilt={onCatalog} />,
    app: (
      <Card>
        <Card.Header>
          <Card.Title>{T.set.appTitle}</Card.Title>
          <Card.Description>{T.set.appHelp}</Card.Description>
        </Card.Header>
        <Card.Content className="flex flex-col gap-3">
          <TextField value={text.nets} onChange={setTextField("nets")} isDisabled={!isAdmin}>
            <Label>{T.set.mcastNets}</Label>
            <TextArea rows={2} spellCheck={false} className="font-mono text-xs" placeholder="10.20.0.0/16" data-testid="iptv-mcast-nets" />
            <p className="text-xs text-[var(--muted)]">{T.set.mcastNetsHelp}</p>
          </TextField>
          <TextField value={text.wnets} onChange={setTextField("wnets")} isDisabled={!isAdmin}>
            <Label>{T.set.wirelessNets}</Label>
            <TextArea rows={2} spellCheck={false} className="font-mono text-xs" placeholder="100.64.0.0/10" data-testid="iptv-wireless-nets" />
            <p className="text-xs text-[var(--muted)]">{T.set.wirelessNetsHelp}</p>
          </TextField>
          <Field label={T.set.license} help={T.set.licenseHelp} type="password" disabled={!isAdmin} testId="iptv-license"
            value={c.license === "set" ? "" : c.license ?? ""} placeholder={c.license === "set" ? T.set.licenseSet : ""}
            onChange={(v) => setC({ ...c, license: v || (base.license === "set" ? "set" : "") })} />
          <RelayPicker api={api} value={c.xtreamRelay ?? []} state={base.xtreamRelayState ?? []} licensed={base.license === "set"} disabled={!isAdmin}
            onChange={(xtreamRelay) => setC({ ...c, xtreamRelay })} />
          {key ? (
            <dl className="grid grid-cols-[auto_1fr_auto] items-center gap-x-2 gap-y-1 rounded-xl bg-[var(--surface-secondary)] p-3 text-xs">
              <dt>{T.set.siteKey}</dt><dd className="break-all font-mono" data-testid="iptv-site-key">{key.publicKey}</dd>
              <Button isIconOnly size="sm" variant="ghost" aria-label={`${T.sub.copied}: ${T.set.siteKey}`} onPress={() => void copy(key.publicKey)}><Copy size={12} /></Button>
              <dt>{T.set.siteKeyId}</dt><dd className="font-mono">{key.keyId}</dd><span />
            </dl>
          ) : null}
          {isAdmin ? (
            <div className="flex flex-wrap items-end gap-2">
              <div className="min-w-60 flex-1">
                <Field label={T.set.importKey} help={T.set.importKeyHelp} value={seed} onChange={setSeed} type="password" />
              </div>
              <Button variant="secondary" isDisabled={!seed.trim()} onPress={async () => {
                try {
                  setKey(await api.saveSiteKey(seed.trim()));
                  setSeed("");
                  toast.success(T.set.keyImported);
                } catch (e) {
                  setError(errorText(e));
                }
              }}><KeyRound size={14} aria-hidden /> {T.set.importKey}</Button>
            </div>
          ) : null}
        </Card.Content>
      </Card>
    ),
    blocks: <BlocksCard api={api} value={c.blocks ?? {}} onChange={(blocks) => setC({ ...c, blocks })} disabled={!isAdmin} />,
    argos: (
      <>
        <Card>
          <Card.Header>
            <Card.Title>{T.set.argosTitle}</Card.Title>
            <Card.Description>{T.set.argosHelp}</Card.Description>
          </Card.Header>
          <Card.Content className="flex flex-col gap-3">
            <SwitchField label={T.set.argosEnabled} isSelected={c.argos.enabled} onChange={(v) => setArgos({ enabled: v })}
              isDisabled={!isAdmin || !hasSecrets} disabledReason={!hasSecrets ? T.set.argosNeedsSecrets : undefined} />
            <div className="flex flex-wrap items-center gap-2">
              <Button variant="secondary" isDisabled={!isAdmin} onPress={async () => {
                try {
                  const s = await api.rotateArgos();
                  setShown(s);
                  setArgos({ token: "set", secret: "set" });
                  setBase((b) => ({ ...b, argos: { ...b.argos, token: "set", secret: "set" } }));
                  onSaved({ ...base, argos: { ...base.argos, token: "set", secret: "set" } });
                } catch (e) {
                  setError(errorText(e));
                }
              }}><KeyRound size={14} aria-hidden /> {hasSecrets ? T.set.rotateAgain : T.set.rotate}</Button>
            </div>
            {shown ? (
              <Alert status="warning">
                <Alert.Indicator />
                <Alert.Content>
                  <Alert.Description>
                    <p>{T.set.rotated}</p>
                    <dl className="mt-2 grid grid-cols-[auto_1fr_auto] items-center gap-x-2 gap-y-1 font-mono text-xs">
                      {([[T.set.endpoint, endpoint], [T.set.token, shown.token], [T.set.secret, shown.secret]] as const).map(([k, v]) => (
                        <div key={k} className="contents">
                          <dt className="font-sans">{k}</dt><dd className="break-all" data-testid={`iptv-argos-${k}`}>{v}</dd>
                          <Button isIconOnly size="sm" variant="ghost" aria-label={`${T.sub.copied}: ${k}`} onPress={() => void copy(v)}><Copy size={12} /></Button>
                        </div>
                      ))}
                    </dl>
                  </Alert.Description>
                </Alert.Content>
              </Alert>
            ) : null}
            <TextField value={text.allow} onChange={setTextField("allow")} isDisabled={!isAdmin}>
              <Label>{T.set.allowIps}</Label>
              <TextArea rows={2} spellCheck={false} className="font-mono text-xs" />
              <p className="text-xs text-[var(--muted)]">{T.set.allowHelp}</p>
            </TextField>
            <div className="grid gap-3 sm:grid-cols-2">
              <Field label={T.set.url} value={c.argos.url ?? ""} onChange={(v) => setArgos({ url: v })} disabled={!isAdmin} placeholder="https://" />
              <Field label={T.set.companyId} value={c.argos.companyId ?? ""} onChange={(v) => setArgos({ companyId: v })} disabled={!isAdmin} />
              <Field label={T.set.outToken} value={c.argos.outToken === "set" ? "" : c.argos.outToken ?? ""} placeholder={c.argos.outToken === "set" ? T.set.keep : ""}
                onChange={(v) => setArgos({ outToken: v || (base.argos.outToken === "set" ? "set" : "") })} disabled={!isAdmin} type="password" />
              <Field label={T.set.outSecret} value={c.argos.outSecret === "set" ? "" : c.argos.outSecret ?? ""} placeholder={c.argos.outSecret === "set" ? T.set.keep : ""}
                onChange={(v) => setArgos({ outSecret: v || (base.argos.outSecret === "set" ? "set" : "") })} disabled={!isAdmin} type="password" />
            </div>
          </Card.Content>
        </Card>
        <ArgosSyncCard api={api} connected={argosOn} />
        <ArgosOutboxCard api={api} connected={argosOn} />
      </>
    ),
  };

  return (
    <div className={`grid gap-5 ${rail ? "lg:grid-cols-[15rem_minmax(0,1fr)] lg:items-start" : ""}`}>
      {/* Phones and tablets: an even grid of the parts (two, three or four across), never a ragged row; beside the page
          on a wide screen with the menu folded, a column. */}
      <nav aria-label={T.tabs.settings} className={`grid grid-cols-2 gap-1.5 sm:grid-cols-3 md:grid-cols-4 ${rail ? "lg:sticky lg:top-4 lg:flex lg:flex-col" : "lg:hidden"}`}>
        {parts.map((p) => {
          const on = p.id === part;
          return (
            <button key={p.id} type="button" onClick={() => setPart(p.id)} aria-current={on ? "page" : undefined} data-testid={`iptv-set-${p.id}`}
              className={`group flex min-w-0 items-center gap-3 rounded-xl border px-3 py-2 text-left outline-none transition-colors focus-visible:ring-2 focus-visible:ring-[var(--focus)] lg:py-2.5 ${on
                ? "border-[var(--accent)] bg-[var(--accent-soft,color-mix(in_oklab,var(--accent)_12%,transparent))] text-[var(--foreground)]"
                : "border-transparent text-[var(--muted)] hover:bg-[var(--surface-secondary)] hover:text-[var(--foreground)]"}`}>
              <span className={`grid size-8 shrink-0 place-items-center rounded-lg ${on ? "bg-[var(--accent)] text-[var(--accent-foreground)]" : "bg-[var(--surface-secondary)]"}`}>{p.icon}</span>
              <span className="min-w-0">
                <span className="flex items-center gap-1.5 text-sm font-semibold leading-tight lg:whitespace-nowrap">
                  {p.title}
                  {changed.includes(p.id) ? <span role="img" aria-label={T.set.unsavedPart} className="inline-block size-2 rounded-full bg-[var(--warning)]" /> : null}
                </span>
                <span className="hidden truncate text-xs text-[var(--muted)] lg:block">{p.now}</span>
              </span>
            </button>
          );
        })}
      </nav>
      <div className={`flex w-full min-w-0 max-w-2xl flex-col gap-4 ${rail ? "" : "mx-auto"}`}>
        {/* With the submenu doing the switching, the part's name and its state head it. */}
        <div className={`items-center gap-3 ${rail ? "hidden" : "hidden lg:flex"}`}>
          <span className="grid size-9 shrink-0 place-items-center rounded-xl bg-[var(--surface-secondary)]">{shownPart.icon}</span>
          <div className="min-w-0">
            <h2 className="text-xl font-bold tracking-tight">{shownPart.title}</h2>
            <p className="truncate text-xs text-[var(--muted)]">{shownPart.now}</p>
          </div>
        </div>
        {error ? <Danger>{error}</Danger> : null}
        {body[part]}
        {isAdmin && dirty ? (
          <div role="region" aria-label={T.set.unsaved} data-testid="iptv-savebar"
            className="sticky bottom-24 z-10 flex flex-wrap items-center gap-3 rounded-2xl border border-[var(--border)] bg-[var(--surface)] px-4 py-3 shadow-lg lg:bottom-6 motion-safe:animate-[fade-a_.18s_ease-out]">
            <span className="inline-block size-2.5 shrink-0 rounded-full bg-[var(--warning)]" aria-hidden />
            <div className="min-w-0 flex-1 text-sm">
              <p className="font-semibold">{T.set.unsaved}</p>
              <p className="truncate text-xs text-[var(--muted)]">{changed.map((k) => parts.find((p) => p.id === k)?.title).join(" · ")}</p>
            </div>
            <Button variant="ghost" isDisabled={pending} onPress={undo} data-testid="iptv-undo"><Undo2 size={14} aria-hidden /> {T.set.undo}</Button>
            <Button variant="primary" isPending={pending} onPress={() => void save()} data-testid="iptv-save">{T.save}</Button>
          </div>
        ) : null}
      </div>
    </div>
  );
}

// ---------------------------------------------------------------------------------------------------------------

type Tone = "warning" | "danger" | "success" | "accent";

const TONE_TEXT: Record<Tone, string> = {
  danger: "text-[var(--danger)]", warning: "text-[var(--warning)]", success: "text-[var(--success)]", accent: "text-[var(--accent)]",
};

const TONE_SOFT: Record<Tone, string> = {
  danger: "bg-[color-mix(in_oklab,var(--danger)_16%,transparent)] text-[var(--danger)]",
  warning: "bg-[color-mix(in_oklab,var(--warning)_16%,transparent)] text-[var(--warning)]",
  success: "bg-[color-mix(in_oklab,var(--success)_16%,transparent)] text-[var(--success)]",
  accent: "bg-[color-mix(in_oklab,var(--accent)_16%,transparent)] text-[var(--accent)]",
};

const AREA_ICON: Record<IptvArea, LucideIcon> = {
  subscribers: Users, collections: Wallet, import: Upload, devices: MonitorSmartphone, messages: Megaphone, quality: Gauge,
  lineup: ListVideo, audience: ChartColumn, iptvSettings: Tv, resellers: Store,
};

/**
 * The head of every IPTV view: where it sits (a trail back to its parent when it is a part of one), the name with its
 * icon, and one line on what it is for.
 */
function PageHead({ icon: Icon, trail, title, subtitle }: { icon: LucideIcon; trail: { label: string; href: string }[]; title: string; subtitle: string }) {
  return (
    <header className="flex items-start gap-4">
      <span className="hidden size-12 shrink-0 place-items-center rounded-2xl bg-[linear-gradient(135deg,var(--accent),color-mix(in_oklab,var(--accent)_55%,#a855f7))] text-[var(--accent-foreground)] shadow-[0_8px_24px_-8px_color-mix(in_oklab,var(--accent)_60%,transparent)] sm:grid">
        <Icon size={22} aria-hidden />
      </span>
      <div className="min-w-0 flex-1">
        <nav aria-label={T.trail} className="flex flex-wrap items-center gap-1 text-xs font-medium text-[var(--muted)]">
          <span>{T.title}</span>
          {trail.map((x) => (
            <span key={x.href} className="flex items-center gap-1">
              <ChevronRight size={12} aria-hidden />
              <a href={x.href} className="rounded hover:text-[var(--foreground)] hover:underline">{x.label}</a>
            </span>
          ))}
        </nav>
        <h1 className="page-title">{title}</h1>
        <p className="mt-0.5 max-w-2xl text-sm text-[var(--muted)]">{subtitle}</p>
      </div>
    </header>
  );
}

/**
 * The parts of Canales y paquetes where the sidebar's submenu is not there to switch them: on phones and tablets,
 * and with the menu folded to icons. With the menu open on a wide screen the submenu does it.
 */
function LineupSwitch({ catalog, tab, onSelect }: { catalog: Catalog; tab: string; onSelect: (id: string) => void }) {
  const rail = usePrefs((s) => s.navRail);
  const parts = [
    { id: "channels", n: catalog.channels.length }, { id: "categories", n: catalog.categories.length },
    { id: "bouquets", n: catalog.bouquets.length }, { id: "packages", n: catalog.packages.length },
    { id: "logos", n: catalog.channels.filter((c) => c.logo).length },
  ] as const;
  return (
    <nav aria-label={T.areas.lineup.title} className={rail ? "" : "lg:hidden"}>
      <div className="inline-flex max-w-full flex-wrap gap-1 rounded-2xl border border-[var(--border)] bg-[var(--surface)] p-1">
        {parts.map((p) => {
          const on = p.id === tab;
          return (
            <button key={p.id} type="button" onClick={() => onSelect(p.id)} aria-current={on ? "page" : undefined}
              className={`flex items-center gap-1.5 whitespace-nowrap rounded-xl px-3.5 py-2 text-sm font-semibold outline-none transition-colors focus-visible:ring-2 focus-visible:ring-[var(--focus)] ${on
                ? "bg-[var(--accent)] text-[var(--accent-foreground)]" : "text-[var(--muted)] hover:text-[var(--foreground)]"}`}>
              {T.lineupParts[p.id].title}
              <span className={`rounded-full px-1.5 text-xs tabular-nums ${on ? "bg-black/15" : "bg-[var(--surface-secondary)]"}`}>{p.n}</span>
            </button>
          );
        })}
      </div>
    </nav>
  );
}

/** A channel's picture: its logo, or its initials on a colour of its own (the same every time). */
function ChannelAvatar({ name, logo, size = 40, ring }: { name: string; logo?: string; size?: number; ring?: boolean }) {
  let h = 0;
  for (const ch of name) h = (h * 31 + ch.charCodeAt(0)) % 360;
  const initials = name.split(/\s+/).filter(Boolean).slice(0, 2).map((w) => w[0]).join("").toUpperCase() || "?";
  const box = `grid shrink-0 place-items-center overflow-hidden rounded-xl font-bold ${ring ? "ring-2 ring-[var(--surface)]" : ""}`;
  if (logo) {
    return (
      <span className={`${box} bg-white/95 p-1`} style={{ width: size, height: size }}>
        <img src={logoSrc(logo)} alt="" className="size-full object-contain" loading="lazy" />
      </span>
    );
  }
  return (
    <span className={`${box} text-white`} style={{ width: size, height: size, fontSize: size * 0.34, background: `linear-gradient(135deg, hsl(${h} 60% 46%), hsl(${(h + 40) % 360} 60% 36%))` }} aria-hidden>
      {initials}
    </span>
  );
}

/** The line above a list: how many there are, and the action that adds one. */
function ListBar({ count, action }: { count: string; action?: ReactNode }) {
  return (
    <div className="flex flex-wrap items-center justify-between gap-3">
      <p className="text-sm font-medium text-[var(--muted)]">{count}</p>
      {action}
    </div>
  );
}

/** One figure of the area's header. With onPress it is a shortcut to where that figure is worked on. */
function Kpi({ icon: Icon, label, value, tone, onPress, testId }: { icon?: LucideIcon; label: string; value: number; tone?: Tone; onPress?: () => void; testId?: string }) {
  const lit = tone && value > 0;
  const body = (
    <>
      {Icon ? (
        <span className={`grid size-10 shrink-0 place-items-center rounded-xl ${lit ? TONE_SOFT[tone] : "bg-[var(--surface-secondary)] text-[var(--muted)]"}`}>
          <Icon size={18} aria-hidden />
        </span>
      ) : null}
      <span className="flex min-w-0 flex-col">
        <span className={`text-2xl font-bold leading-tight tabular-nums ${lit ? TONE_TEXT[tone] : ""}`}>{value}</span>
        <span className="truncate text-xs text-[var(--muted)]">{label}</span>
      </span>
    </>
  );
  const box = "flex min-w-0 items-center gap-3 rounded-2xl border border-[var(--border)] bg-[var(--surface)] px-3.5 py-3 text-left";
  return onPress ? (
    <button type="button" onClick={onPress} data-testid={testId}
      className={`${box} outline-none transition-colors hover:border-[var(--accent)] focus-visible:ring-2 focus-visible:ring-[var(--focus)]`}>
      {body}
    </button>
  ) : <div className={box} data-testid={testId}>{body}</div>;
}



export default function IptvPage() {
  const { client, agent } = useActiveAgent();
  const account = useAccount();
  const isAdmin = account.status !== "ready" || account.user?.role === "admin";
  const isSupport = account.status === "ready" && account.user?.role === "support";
  const isTech = account.status === "ready" && account.user?.role === "tech";
  const api = useMemo(() => (client ? iptvApi(client) : null), [client]);
  if (client) setLogoBase(client.baseUrl);
  const [catalog, setCatalog] = useState<Catalog | null>(null);
  const [summary, setSummary] = useState<IptvSummary | null>(null);
  const [config, setConfig] = useState<IptvConfig | null>(null);
  const [failed, setFailed] = useState<ReturnType<typeof problemOf> | null>(null);
  // The tab lives in the address (#/iptv/devices), so the menu can open one and Back returns to the last.
  const route = useRoute();
  const tab = (route.name === "iptv" && route.tab) || "subscribers";
  const setTab = (id: string) => { window.location.hash = hrefFor({ name: "iptv", tab: id }); };
  const host = useMemo(() => {
    try {
      return new URL(agent?.url ?? window.location.href).host;
    } catch {
      return window.location.host;
    }
  }, [agent?.url]);

  const load = useCallback(async () => {
    if (!api) return;
    try {
      const [channels, categories, bouquets, packages, sum, cfg] = await Promise.all([api.channels(), api.categories(), api.bouquets(), api.packages(), api.summary(), api.config()]);
      setCatalog({ channels, categories, bouquets, packages });
      setSummary(sum);
      setConfig(cfg);
      setFailed(null);
    } catch (e) {
      setFailed(problemOf(e));
    }
  }, [api]);

  useEffect(() => {
    void load();
    const timer = window.setInterval(() => { if (api) void api.summary().then(setSummary).catch(() => undefined); }, 10_000);
    return () => window.clearInterval(timer);
  }, [load, api]);

  if (!client || !api) {
    return <p className="text-sm text-[var(--muted)]">{T.noServer} <a className="underline" href={hrefFor({ name: "servers" })}>{t.play.noAgentAction}</a></p>;
  }

  const allTabs = catalog ? [
    { id: "subscribers", label: T.tabs.subscribers, content: <SubscribersSection api={api} catalog={catalog} config={config} host={host} onChange={() => void load()} /> },
    { id: "collections", label: T.tabs.collections, content: <CollectionsSection api={api} /> },
    { id: "import", label: T.tabs.import, content: <ImportSection api={api} catalog={catalog} isAdmin={isAdmin} onChange={() => void load()} /> },
    { id: "resellers", label: t.nav.resellers, content: <ResellersSection client={client} packages={catalog.packages} /> },
    { id: "devices", label: T.tabs.devices, invalid: Boolean(summary?.devicesPending), content: <DevicesSection api={api} catalog={catalog} onChange={() => void load()} /> },
    { id: "quality", label: T.tabs.quality, content: <QualitySection api={api} /> },
    { id: "messages", label: T.tabs.messages, content: <MessagesSection api={api} catalog={catalog} /> },
    // In the order the offer is built: channels, the categories that order them on the TV, the bouquets that group
    // them and the packages made of bouquets that subscribers buy.
    { id: "channels", label: T.tabs.channels, count: catalog.channels.length, content: <ChannelsSection api={api} catalog={catalog} onChange={() => void load()} /> },
    { id: "categories", label: T.tabs.categories, count: catalog.categories.length, content: <CategoriesSection api={api} catalog={catalog} onChange={() => void load()} /> },
    { id: "bouquets", label: T.tabs.bouquets, count: catalog.bouquets.length, content: <BouquetsSection api={api} catalog={catalog} onChange={() => void load()} /> },
    { id: "packages", label: T.tabs.packages, count: catalog.packages.length, content: <PackagesSection api={api} catalog={catalog} onChange={() => void load()} /> },
    { id: "logos", label: T.tabs.logos, content: <LogosSection api={api} channels={catalog.channels} onChange={() => void load()} /> },
    { id: "audience", label: T.tabs.audience, content: <AudienceSection api={api} /> },
    ...(config ? [{ id: "settings", label: T.tabs.settings, invalid: !summary?.listening, content: <SettingsSection api={api} client={client} channels={catalog.channels} config={config} isAdmin={isAdmin} host={host} onSaved={(c) => { setConfig(c); void load(); }} onCatalog={() => void load()} /> }] : []),
  ] : [];
  // The front desk ("Atención") works with subscribers, their TVs and who is watching; the catalog stays with operators.
  const area = areaOf(tab);
  const limit = isSupport ? SUPPORT_TABS : isTech ? TECH_TABS : null;
  const tabs = (limit ? allTabs.filter((tab) => limit.has(tab.id)) : allTabs).filter((x) => areaOf(x.id) === area);
  const head = T.areas[area];
  // Canales y paquetes is split in the menu (a submenu), so each part is a view of its own with its own header.
  const part = area === "lineup" ? T.lineupParts[tab as keyof typeof T.lineupParts] ?? T.lineupParts.channels : null;
  const shownTab = tabs.find((x) => x.id === tab) ?? tabs[0];
  const toConnections = () => { window.location.hash = hrefFor({ name: "connections" }); };

  return (
    <div className="mx-auto flex w-full max-w-5xl flex-col gap-6">
      <PageHead icon={AREA_ICON[area]} trail={part ? [{ label: head.title, href: hrefFor({ name: "iptv", tab: "channels" }) }] : []}
        title={part?.title ?? head.title} subtitle={part?.subtitle ?? head.subtitle} />
      {area === "lineup" && catalog ? <LineupSwitch catalog={catalog} tab={shownTab?.id ?? "channels"} onSelect={setTab} /> : null}
      {area === "lineup" && catalog && isAdmin ? <CatalogTransfer api={api} onDone={() => void load()} /> : null}
      {failed && catalog === null ? <ErrorView title={T.loadFailed} problem={failed} onRetry={load} autoRetry={15} /> : null}
      {failed && catalog !== null ? <Danger>{T.stale}</Danger> : null}
      {summary && catalog && (area === "subscribers" || area === "devices") ? (
        <div className="grid gap-3 [grid-template-columns:repeat(auto-fill,minmax(9.5rem,1fr))] sm:[grid-template-columns:repeat(auto-fill,minmax(11rem,1fr))]" data-testid="iptv-summary">
          {area === "subscribers" ? (
            <>
              <Kpi icon={Users} label={T.kpi.subscribers} value={summary.subscribers} />
              <Kpi icon={CircleCheck} label={T.kpi.active} value={summary.active} tone="success" />
              <Kpi icon={Clock} label={T.kpi.overdue} value={summary.overdue} tone="warning" />
              <Kpi icon={Ban} label={T.kpi.cut} value={summary.cut} tone="danger" />
              <Kpi icon={Radio} label={T.kpi.streams} value={summary.streams} tone="accent" onPress={toConnections} />
              {summary.linked ? <Kpi icon={Link2} label={T.kpi.linked} value={summary.linked} /> : null}
            </>
          ) : (
            <>
              <Kpi icon={MonitorSmartphone} label={T.kpi.devicesPending} value={summary.devicesPending ?? 0} tone="warning" testId="iptv-dev-pending" />
              <Kpi icon={Radio} label={T.kpi.streams} value={summary.streams} tone="accent" onPress={toConnections} />
            </>
          )}
        </div>
      ) : null}
      {summary && config && !summary.listening ? (
        <Alert status="warning"><Alert.Indicator /><Alert.Content><Alert.Description>{T.off}</Alert.Description></Alert.Content></Alert>
      ) : null}
      {summary?.listening && config && area === "iptvSettings" ? (
        <p className="flex items-center gap-2 rounded-xl border border-[var(--border)] bg-[var(--surface)] px-3.5 py-2.5 text-xs text-[var(--muted)]">
          <span className="size-2 shrink-0 rounded-full bg-[var(--success)]" aria-hidden />{fmt(T.on, { address: playerUrls(config.listen, host, "", "").server })}
        </p>
      ) : null}
      {catalog === null && !failed ? <LoadingView variant="page" rows={4} /> : null}
      {catalog && shownTab ? <div className="flex flex-col gap-5" key={shownTab.id}>{shownTab.content}</div> : null}
    </div>
  );
}
