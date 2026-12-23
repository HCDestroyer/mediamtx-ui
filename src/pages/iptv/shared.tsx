import { useRef, useState, type ReactNode } from "react";
import { AlertDialog, Alert, Button, Card, Checkbox, ComboBox, Input, Label, ListBox, Select, TextField, toast, useOverlayState } from "@heroui/react";
import { Store, Tv, Users, MonitorSmartphone, ListVideo, Gauge, type LucideIcon, ChartColumn, ChevronLeft, ChevronRight, Megaphone, Plus, Trash2, Upload, Wallet } from "lucide-react";
import { AgentError } from "../../core/agent/api";
import { generatePassword, toDateInput, type IptvPayAccount, type IptvPayment, type IptvBouquet, type IptvCategory, type IptvChannel, type IptvPackage, type IptvAccess, type IptvState, type IptvStatus, type IptvSubscriber, netQuality, type IptvNetReport, type NetQuality, logoSrc } from "../../core/agent/iptv";
import { type IptvArea } from "../../components/Sidebar";
import { usePrefs } from "../../store/prefs";
import { fmt, t } from "../../i18n/es";
import { copyText } from "../../core/clipboard";

export const T = t.iptv;

/** Everything the sections share, loaded once and refreshed after each change. */
export interface Catalog {
  channels: IptvChannel[];
  categories: IptvCategory[];
  bouquets: IptvBouquet[];
  packages: IptvPackage[];
}

export const STATUS_COLOR: Record<IptvStatus, "success" | "warning" | "danger" | "default" | "accent"> = {
  activo: "success", moroso: "warning", vencido: "danger", corte: "danger", pendiente: "accent", baja: "default",
};

export function errorText(e: unknown): string {
  if (e instanceof AgentError) {
    if (e.status === 409 && /in use/i.test(e.detail ?? "")) return T.inUse;
    return (e.detail && T.agentErrors[e.detail]) || e.detail || T.failed;
  }
  return T.failed;
}

export async function copy(text: string) {
  if (await copyText(text)) toast.success(T.sub.copied);
  else toast.danger(T.failed);
}

export const NET_DOT: Record<NetQuality, string> = { good: "bg-[var(--success)]", fair: "bg-[var(--warning)]", bad: "bg-[var(--danger)]" };

/** One line with what the TV measured: how good its link is, in plain words first, then the numbers. */
export function NetLine({ net }: { net: IptvNetReport }) {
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

export const SUPPORT_TABS = new Set(["subscribers", "devices", "quality", "collections"]);

/** The technician's tabs: the TVs and how they look; subscribers, billing and messages stay with the front desk. */
export const TECH_TABS = new Set(["devices", "quality"]);

export function when(unix?: number): string {
  if (!unix) return T.never;
  return new Date(unix * 1000).toLocaleString("es", { dateStyle: "medium", timeStyle: "short" });
}

export function day(unix?: number): string {
  if (!unix) return T.never;
  return new Date(unix * 1000).toLocaleDateString("es", { dateStyle: "medium" });
}

export function Danger({ children }: { children: ReactNode }) {
  return <Alert status="danger"><Alert.Indicator /><Alert.Content><Alert.Description>{children}</Alert.Description></Alert.Content></Alert>;
}

/**
 * One group of a form: what it is about, a line on what for, and its fields on a grid (one column on phones, `cols`
 * from small screens up). Forms are a short stack of these, never a long run of loose fields; nothing in them scrolls
 * sideways.
 */
export function FormGroup({ title, help, icon: Icon, cols = 2, testId, children }: {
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
export function FormSteps({ steps, label, compact }: { label: string; compact?: boolean; steps: Array<{ id: string; title: string; icon: LucideIcon; invalid?: boolean; content: ReactNode } | false | null> }) {
  const list = steps.filter((s): s is { id: string; title: string; icon: LucideIcon; invalid?: boolean; content: ReactNode } => Boolean(s));
  const [on, setOn] = useState(list[0]?.id ?? "");
  const shown = list.find((s) => s.id === on) ?? list[0];
  return (
    <div className="flex min-w-0 flex-col gap-4">
      <nav aria-label={label} className={`gap-1 rounded-2xl border border-[var(--border)] bg-[var(--surface-secondary)] p-1 ${compact ? "grid auto-cols-fr grid-flow-col" : "flex flex-wrap"}`}>
        {list.map((s) => {
          const sel = s.id === shown?.id;
          return (
            <Button key={s.id} onPress={() => setOn(s.id)} aria-current={sel ? "step" : undefined} data-testid={`form-step-${s.id}`}
              className={`plain flex min-w-0 items-center justify-center rounded-xl py-2 font-semibold ${compact ? "flex-col gap-0.5 px-1 text-xs sm:flex-row sm:gap-2 sm:px-2 sm:text-sm" : "flex-1 basis-32 gap-2 px-3 text-sm"} transition-colors ${sel
                ? "bg-[var(--surface)] text-[var(--foreground)] shadow-sm" : "text-[var(--muted)] hover:text-[var(--foreground)]"}`}>
              <s.icon size={15} aria-hidden className="shrink-0" />
              <span className="truncate">{s.title}</span>
              {s.invalid ? <span role="img" aria-label={t.common.needsAttention} className="size-2 shrink-0 rounded-full bg-[var(--danger)]" /> : null}
            </Button>
          );
        })}
      </nav>
      {shown?.content}
    </div>
  );
}

export function Field({ label, value, onChange, help, mode = "text", disabled, placeholder, type, testId }: {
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
export function PaymentCard({ value, onChange, disabled }: { value: IptvPayment; onChange: (p: IptvPayment) => void; disabled: boolean }) {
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
            {/* native: hidden file picker opened from a HeroUI Button; HeroUI has no file trigger */}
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
export const PICK_SEARCH_FROM = 8;

export function Pick({ label, value, onChange, options, disabled }: { label: string; value: string; onChange: (v: string) => void; options: Array<[string, string]>; disabled?: boolean }) {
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

/** A list of checkboxes, two across from sm up, scrolling inside its own box when long. */
export function Checks<K extends string | number>({ label, items, selected, onChange, disabled, empty }: {
  label: string; items: Array<{ id: K; text: string; hint?: string }>; selected: K[]; onChange: (v: K[]) => void; disabled?: boolean; empty?: string;
}) {
  const set = new Set(selected);
  return (
    <fieldset className="flex flex-col gap-1" disabled={disabled}>
      <legend className="mb-1 text-sm font-medium">{label}</legend>
      {items.length === 0 ? <p className="text-xs text-[var(--muted)]">{empty ?? T.none}</p> : null}
      <div className="grid max-h-56 gap-1 overflow-y-auto sm:grid-cols-2">
        {items.map((it) => (
          <Checkbox key={String(it.id)} isSelected={set.has(it.id)} isDisabled={disabled} className="min-w-0 rounded px-1 py-0.5 text-sm hover:bg-[var(--surface-secondary)]"
            onChange={(on) => onChange(on ? [...selected, it.id] : selected.filter((x) => x !== it.id))}>
            <Checkbox.Content className="flex w-full min-w-0 items-center gap-2 font-normal">
              <Checkbox.Control><Checkbox.Indicator /></Checkbox.Control>
              <span className="truncate">{it.text}</span>
              {it.hint ? <span className="ml-auto text-xs text-[var(--muted)]">{it.hint}</span> : null}
            </Checkbox.Content>
          </Checkbox>
        ))}
      </div>
    </fieldset>
  );
}

export function Confirm({ state, title, body, action, onConfirm, danger = true }: {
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

export interface SubForm {
  name: string; username: string; password: string; contact: string; zone: string; note: string;
  packageId: string; bouquets: number[]; screens: string; expires: string; state: IptvState; overdue: boolean; kind: "hogar" | "sitio"; access: IptvAccess;
  devMode: string; devDelivery: string; devFallback: string;
}

export const blankSub = (packages: IptvPackage[]): SubForm => ({
  name: "", username: "", password: generatePassword(), contact: "", zone: "", note: "",
  packageId: String(packages.find((p) => p.active && !p.argosPlanId)?.id ?? packages.find((p) => p.active)?.id ?? 0), bouquets: [], screens: "", expires: "", state: "activo", overdue: false, kind: "hogar", access: "", devMode: "", devDelivery: "", devFallback: "",
});

export const subForm = (s: IptvSubscriber): SubForm => ({
  name: s.name ?? "", username: s.username, password: "", contact: s.contact ?? "", zone: s.zone ?? "", note: s.note ?? "",
  packageId: String(s.packageId ?? 0), bouquets: s.bouquets ?? [], screens: s.screens ? String(s.screens) : "", expires: toDateInput(s.expiresAt),
  state: s.state, overdue: s.overdue, kind: s.kind, access: s.access ?? "",
  devMode: s.deviceDefaults?.mode ?? "", devDelivery: s.deviceDefaults?.delivery ?? "", devFallback: s.deviceDefaults?.fallback ?? "",
});

export type Tone = "warning" | "danger" | "success" | "accent";

export const TONE_TEXT: Record<Tone, string> = {
  danger: "text-[var(--danger)]", warning: "text-[var(--warning)]", success: "text-[var(--success)]", accent: "text-[var(--accent)]",
};

export const TONE_SOFT: Record<Tone, string> = {
  danger: "bg-[color-mix(in_oklab,var(--danger)_16%,transparent)] text-[var(--danger)]",
  warning: "bg-[color-mix(in_oklab,var(--warning)_16%,transparent)] text-[var(--warning)]",
  success: "bg-[color-mix(in_oklab,var(--success)_16%,transparent)] text-[var(--success)]",
  accent: "bg-[color-mix(in_oklab,var(--accent)_16%,transparent)] text-[var(--accent)]",
};

export const AREA_ICON: Record<IptvArea, LucideIcon> = {
  subscribers: Users, collections: Wallet, import: Upload, devices: MonitorSmartphone, messages: Megaphone, quality: Gauge,
  lineup: ListVideo, audience: ChartColumn, iptvSettings: Tv, resellers: Store,
};

/**
 * The head of every IPTV view: where it sits (a trail back to its parent when it is a part of one), the name with its
 * icon, and one line on what it is for.
 */
export function PageHead({ icon: Icon, trail, title, subtitle }: { icon: LucideIcon; trail: { label: string; href: string }[]; title: string; subtitle: string }) {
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
export function LineupSwitch({ catalog, tab, onSelect }: { catalog: Catalog; tab: string; onSelect: (id: string) => void }) {
  const rail = usePrefs((s) => s.navRail);
  const parts = [
    { id: "channels", n: catalog.channels.length }, { id: "categories", n: catalog.categories.length },
    { id: "bouquets", n: catalog.bouquets.length }, { id: "packages", n: catalog.packages.length },
    { id: "radios", n: null }, { id: "logos", n: catalog.channels.filter((c) => c.logo).length },
  ] as const;
  return (
    <nav aria-label={T.areas.lineup.title} className={rail ? "" : "lg:hidden"}>
      <div className="inline-flex max-w-full flex-wrap gap-1 rounded-2xl border border-[var(--border)] bg-[var(--surface)] p-1">
        {parts.map((p) => {
          const on = p.id === tab;
          return (
            <Button key={p.id} onPress={() => onSelect(p.id)} aria-current={on ? "page" : undefined}
              className={`plain flex items-center gap-1.5 whitespace-nowrap rounded-xl px-3.5 py-2 text-sm font-semibold transition-colors ${on
                ? "bg-[var(--accent)] text-[var(--accent-foreground)]" : "text-[var(--muted)] hover:text-[var(--foreground)]"}`}>
              {T.lineupParts[p.id].title}
              {p.n === null ? null : <span className={`rounded-full px-1.5 text-xs tabular-nums ${on ? "bg-black/15" : "bg-[var(--surface-secondary)]"}`}>{p.n}</span>}
            </Button>
          );
        })}
      </div>
    </nav>
  );
}

/** A channel's picture: its logo, or its initials on a colour of its own (the same every time). */
export function ChannelAvatar({ name, logo, size = 40, ring }: { name: string; logo?: string; size?: number; ring?: boolean }) {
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
export function ListBar({ count, action }: { count: string; action?: ReactNode }) {
  return (
    <div className="flex flex-wrap items-center justify-between gap-3">
      <p className="text-sm font-medium text-[var(--muted)]">{count}</p>
      {action}
    </div>
  );
}

/** One figure of the area's header. With onPress it is a shortcut to where that figure is worked on. */
export function Kpi({ icon: Icon, label, value, tone, onPress, testId }: { icon?: LucideIcon; label: string; value: number; tone?: Tone; onPress?: () => void; testId?: string }) {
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
        <span className="line-clamp-2 text-xs leading-tight text-[var(--muted)]">{label}</span>
      </span>
    </>
  );
  const box = "flex min-w-0 items-center gap-3 rounded-2xl border border-[var(--border)] bg-[var(--surface)] px-3.5 py-3 text-left";
  return onPress ? (
    <Button onPress={onPress} data-testid={testId} className={`plain ${box} transition-colors hover:border-[var(--accent)]`}>
      {body}
    </Button>
  ) : <div className={box} data-testid={testId}>{body}</div>;
}

export const PAGE_SIZES = [25, 50, 100] as const;

/** Page controls under a list: where we are, page size, and previous/next. Wraps on a phone. */
export function Pager({ page, pages, total, size, onPage, onSize, label = T.sub.pages, testId = "iptv-sub-pager" }: {
  page: number; pages: number; total: number; size: number; onPage: (p: number) => void; onSize: (n: number) => void; label?: string; testId?: string;
}) {
  const from = total ? page * size + 1 : 0;
  const to = Math.min(total, (page + 1) * size);
  return (
    <nav aria-label={label} className="flex flex-wrap items-center gap-x-4 gap-y-2 text-sm" data-testid={testId}>
      <span className="text-[var(--muted)] tabular-nums">{fmt(T.sub.range, { from, to, total })}</span>
      <Select selectedKey={String(size)} onSelectionChange={(k) => onSize(Number(k))} className="flex-row items-center gap-2">
        <Label className="font-normal text-[var(--muted)]">{T.sub.perPage}</Label>
        <Select.Trigger className="min-h-8 py-1"><Select.Value /><Select.Indicator /></Select.Trigger>
        <Select.Popover>
          <ListBox>{PAGE_SIZES.map((n) => <ListBox.Item key={n} id={String(n)} textValue={String(n)}>{n}</ListBox.Item>)}</ListBox>
        </Select.Popover>
      </Select>
      <div className="ml-auto flex items-center gap-1">
        <Button size="sm" variant="ghost" isDisabled={page <= 0} onPress={() => onPage(page - 1)} aria-label={T.sub.prev}><ChevronLeft size={16} aria-hidden /><span className="max-sm:sr-only">{T.sub.prev}</span></Button>
        <span className="px-1 tabular-nums">{fmt(T.sub.pageOf, { n: page + 1, pages })}</span>
        <Button size="sm" variant="ghost" isDisabled={page >= pages - 1} onPress={() => onPage(page + 1)} aria-label={T.sub.next}><span className="max-sm:sr-only">{T.sub.next}</span><ChevronRight size={16} aria-hidden /></Button>
      </div>
    </nav>
  );
}
