import { useCallback, useEffect, useRef, useState, type FormEvent } from "react";
import { Choice } from "../../components/Choice";
import { RowMenu } from "../../components/RowMenu";
import { Alert, Button, Card, Chip, ComboBox, Form, Input, Label, ListBox, SearchField, Spinner, TextArea, TextField, ToggleButton, toast, useOverlayState } from "@heroui/react";
import { Info, Pencil, Smartphone, Plus, Trash2, Upload } from "lucide-react";
import { AgentError } from "../../core/agent/api";
import { DELIVERIES, byRoom, canDeliver, defaultDelivery, isOnline, normalizeCode, type Delivery, type IptvApi, type IptvDevice, type IptvSite, type IptvChannel, type IptvSubscriber, netQuality, appVersions, type AppRelease } from "../../core/agent/iptv";
import { ErrorView, LoadingView, problemOf } from "../../components/StateViews";
import { ResponsiveOverlay } from "../../components/ResponsiveOverlay";
import { SwitchField } from "../../components/SwitchField";
import { fmt } from "../../i18n/es";
import { useAccount } from "../../store/account";
import { Confirm, Danger, Field, NetLine, PAGE_SIZES, Pager, Pick, T, errorText, type Catalog, when } from "./shared";

export const D = T.dev;

export function DeviceForm({ state, api, catalog, device, onDone }: {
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

export function TestChips({ device }: { device: IptvDevice }) {
  const tests = Object.entries(device.tests ?? {}) as Array<[Delivery, boolean]>;
  if (tests.length === 0) return <Chip size="sm" variant="soft" color="default">{D.untested}</Chip>;
  return (
    <>
      {tests.map(([k, ok]) => <Chip key={k} size="sm" variant="soft" color={ok ? "success" : "danger"}>{ok ? "✓" : "✗"} {D.deliveries[k] ?? k}</Chip>)}
    </>
  );
}

export function PresetForm({ state, api, onDone }: { state: ReturnType<typeof useOverlayState>; api: IptvApi; onDone: () => void }) {
  const [subs, setSubs] = useState<IptvSubscriber[]>([]);
  const [mac, setMac] = useState("");
  const [subscriberId, setSubscriberId] = useState("");
  const [label, setLabel] = useState("");
  const [csv, setCsv] = useState("");
  const [report, setReport] = useState<{ added: number; errors: string[] } | null>(null);
  const [error, setError] = useState("");
  const [pending, setPending] = useState(false);
  const [subsError, setSubsError] = useState(false);
  const [subsReady, setSubsReady] = useState(false);
  const loadSubs = useCallback(() => {
    setSubsError(false);
    api.subscribers("", "", 5000)
      .then((list) => setSubs(list.filter((x) => x.state !== "baja")))
      .catch(() => setSubsError(true))
      .finally(() => setSubsReady(true));
  }, [api]);
  useEffect(() => { loadSubs(); }, [loadSubs]);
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
        {subsError ? <Danger>{D.subsFailed} <Button size="sm" variant="ghost" onPress={loadSubs}>{D.retry}</Button></Danger> : null}
        {subsReady && !subsError && subs.length === 0 ? <p className="text-sm text-[var(--muted)]">{D.subsNone}</p> : null}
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

export function SiteCard({ api, site, onSaved }: { api: IptvApi; site: IptvSite; onSaved: () => void }) {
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
export function RoomGrid({ devices, onEdit }: { devices: IptvDevice[]; onEdit: (d: IptvDevice) => void }) {
  if (devices.length === 0) return <p className="py-3 text-center text-sm text-[var(--muted)]">{D.site.empty}</p>;
  return (
    <ul className="grid grid-cols-3 gap-2 sm:grid-cols-6 lg:grid-cols-8" data-testid="iptv-rooms">
      {byRoom(devices).map((d) => {
        const on = isOnline(d);
        return (
          <li key={d.id}>
            <Button onPress={() => onEdit(d)} aria-label={`${T.edit}: ${d.room ? fmt(D.roomShort, { room: d.room }) : d.label || d.code}`}
              className="plain flex w-full flex-col items-start gap-0.5 rounded-lg border border-[var(--border)] bg-[var(--surface)] px-2 py-1.5 text-left hover:bg-[var(--surface-secondary)]">
              <span className="flex w-full items-center gap-1.5">
                <span className={`size-2 shrink-0 rounded-full ${on ? "bg-[var(--success)]" : "bg-[var(--muted)] opacity-40"}`} title={on ? D.online : D.offline} />
                <span className="truncate text-base font-bold tabular-nums">{d.room || D.noRoom}</span>
              </span>
              <span className="w-full truncate text-xs text-[var(--muted)]">
                {d.state === "preasignado" ? D.preset : d.label || D.kinds[d.kind] || d.kind}
              </span>
            </Button>
          </li>
        );
      })}
    </ul>
  );
}

/** The Android app the node offers: the TVs on an older version update themselves from it, no store needed. */
export function AppCard({ api, devices }: { api: IptvApi; devices: IptvDevice[] }) {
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
                {/* native: hidden file picker opened from a HeroUI Button; HeroUI has no file trigger */}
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
export function since(unix?: number): string {
  if (!unix) return T.never;
  const s = Math.max(0, Date.now() / 1000 - unix);
  if (s < 90) return D.since.now;
  if (s < 3600) return fmt(D.since.min, { n: Math.round(s / 60) });
  if (s < 86400) return fmt(D.since.hour, { n: Math.round(s / 3600) });
  if (s < 7 * 86400) return fmt(D.since.day, { n: Math.round(s / 86400) });
  return new Date(unix * 1000).toLocaleDateString("es", { day: "numeric", month: "short" });
}

export type DeviceFilter = keyof typeof D.filters;

export const DEVICE_PAGE = 25;

export function deviceAlert(d: IptvDevice): boolean {
  return Boolean(d.conflicts) || (d.net ? netQuality(d.net) === "bad" : false);
}

/**
 * The enabled devices as a compact list, one row each: a list of hundreds stays readable. Filters by state with
 * their counts, an order, 50 rows at a time; a row opens to its details (MAC, address, delivery, network).
 */
export function EnabledDevices({ devices, channelName, onEdit, onRemove }: {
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
        <Choice<DeviceFilter> aria-label={D.filterBy} value={filter} onChange={(k) => { setFilter(k); setPage(0); }} isDetached className="flex flex-wrap justify-start gap-1">
          {(Object.keys(tests) as DeviceFilter[]).filter((k) => k === "all" || counts[k] > 0).map((k) => (
            <ToggleButton key={k} id={k} data-testid={`iptv-dev-filter-${k}`}
              className={`plain rounded-full px-3 py-1 text-xs font-medium transition-colors ${filter === k ? "bg-[var(--accent)] text-[var(--accent-foreground)]" : "bg-[var(--surface-secondary)] text-[var(--muted)] hover:text-[var(--foreground)]"}`}>
              {D.filters[k]} <span className="tabular-nums opacity-75">{counts[k]}</span>
            </ToggleButton>
          ))}
        </Choice>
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
                    <Button className="plain flex min-w-0 items-center gap-2 text-left" aria-expanded={expanded}
                      aria-label={fmt(D.details, { name: title(d) })} onPress={() => setOpen(expanded ? null : d.id)}>
                      <span className={`size-2 shrink-0 rounded-full ${d.state === "preasignado" ? "bg-[var(--accent)]" : on ? "bg-[var(--success)]" : "bg-[var(--muted)] opacity-50"}`} aria-hidden />
                      <span className="truncate font-medium">{title(d)}</span>
                      {d.room && d.label ? <span className="hidden truncate text-xs text-[var(--muted)] lg:inline">{d.label}</span> : null}
                      <span className="hidden shrink-0 text-xs text-[var(--muted)] xl:inline">{D.kinds[d.kind] ?? d.kind}</span>
                    </Button>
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

export function DevicesSection({ api, catalog, onChange }: { api: IptvApi; catalog: Catalog; onChange: () => void }) {
  const [list, setList] = useState<IptvDevice[] | null>(null);
  const [sites, setSites] = useState<IptvSite[]>([]);
  const [view, setView] = useState("all");
  const [query, setQuery] = useState("");
  const [editing, setEditing] = useState<IptvDevice | null>(null);
  const [target, setTarget] = useState<IptvDevice | null>(null);
  const formState = useOverlayState();
  const presetState = useOverlayState();
  const removeState = useOverlayState();
  const [failed, setFailed] = useState<ReturnType<typeof problemOf> | null>(null);
  const load = useCallback(async () => {
    try {
      const [devices, s] = await Promise.all([api.devices(), api.sites()]);
      setList(devices);
      setSites(s);
      setFailed(null);
    } catch (e) {
      // A failed refresh keeps what is on screen; only a first load that fails is shown as an error, not as an empty list.
      setFailed(problemOf(e));
    }
  }, [api]);
  useEffect(() => {
    void load();
    // Devices waiting to be enabled show up on their own: the technician is usually standing by the TV.
    const timer = window.setInterval(() => void load(), 5000);
    return () => window.clearInterval(timer);
  }, [load]);
  const changed = () => { void load(); onChange(); };
  if (list === null && failed) return <ErrorView title={D.listFailed} problem={failed} onRetry={load} autoRetry={15} />;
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
export function ServicePick({ value, channels, taken, label, disabled, onChange }: {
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
