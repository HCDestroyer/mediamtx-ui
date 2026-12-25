import { useCallback, useEffect, useState, type ReactNode } from "react";
import { Alert, Button, Card, Chip, ComboBox, Input, Label, ListBox, Spinner, TextArea, TextField, toast, useOverlayState } from "@heroui/react";
import { LicenseLink } from "../licenses/LicenseLink";
import { Bell, Tv, Undo2, Ban, ArrowUp, Copy, KeyRound, Link2, Megaphone, Network, RefreshCw, Send, Plus, Power, Trash2, Wallet, X } from "lucide-react";
import { type AgentClient } from "../../core/agent/api";
import { cardChannel, SLATE_TEXT_MAX, SLATE_TITLE_MAX } from "../../core/agent/form";
import { type SlateBackground } from "../../core/agent/types";
import { iptvApi, playerUrls, type IptvApi, type IptvChannel, type IptvConfig, type GuideState, type IptvAlerts } from "../../core/agent/iptv";
import { sameSettings } from "../../core/canonical";
import { usePrefs } from "../../store/prefs";
import { usePublishSections, useSection } from "../../components/PageSections";
import { ResponsiveOverlay } from "../../components/ResponsiveOverlay";
import { SwitchField } from "../../components/SwitchField";
import { fmt } from "../../i18n/es";
import { hrefFor } from "../../router";
import { useAgentInfo } from "../../store/agentInfo";
import { BlocksCard, PortsField } from "./channels";
import { ArgosOutboxCard, ArgosSyncCard } from "./importer";
import { Danger, Field, PaymentCard, Pick, T, copy, errorText, when } from "./shared";

/**
 * The operator's channel a subscriber cut for not paying can still watch from the payment screen: one of the
 * channels, or one built here from a card (a title and a line of text) that Nodo plays with no source.
 */
export function OperatorChannelCard({ client, api, channels, value, onChange, onBuilt, disabled }: {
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
export function AlertsCard({ api, value, saved, onChange, disabled }: { api: IptvApi; value: IptvAlerts; saved?: IptvAlerts; onChange: (a: IptvAlerts) => void; disabled: boolean }) {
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
export function GuideCard({ api, value, onChange, disabled }: { api: IptvApi; value: string; onChange: (v: string) => void; disabled: boolean }) {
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

export const SETTINGS_PARTS = ["server", "payment", "guide", "alerts", "cut", "app", "blocks", "argos"] as const;

export type SettingsPart = (typeof SETTINGS_PARTS)[number];

/** The settings as they would be saved: the draft and the saved config go through it to tell whether anything changed. */
export function settingsPayload(c: IptvConfig, text: { nets: string; wnets: string; guides: string; allow: string }): IptvConfig {
  const lines = (s: string) => s.split(/\s+/).map((x) => x.trim()).filter(Boolean);
  return { ...c, multicastNetworks: lines(text.nets), wirelessNetworks: lines(text.wnets), guideSources: lines(text.guides),
    argos: { ...c.argos, allowIps: lines(text.allow) } };
}

export type RelayItem = { id: string; name: string; logo?: string };

export function RelayLogo({ item }: { item?: RelayItem }) {
  return item?.logo
    ? <img src={item.logo} alt="" className="size-7 shrink-0 rounded-lg bg-white/10 object-contain" />
    : <span className="grid size-7 shrink-0 place-items-center rounded-lg bg-[var(--surface-secondary)] text-xs font-bold" aria-hidden>{(item?.name ?? "?").slice(0, 1).toUpperCase()}</span>;
}

/**
 * The servers «Otro servidor» may open, picked by name from the Nodo service's catalog: nobody types or sees an
 * address. Each one shows whether the service authorizes it and until when.
 */
export function RelayPicker({ api, value, state, licensed, disabled, onChange }: {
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
      {!licensed ? <p className="text-xs text-[var(--muted)]" data-testid="iptv-relay-no-license">{T.set.relayNeedsLicense}</p> : (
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
export const settingsText = (c: IptvConfig) => ({
  nets: (c.multicastNetworks ?? []).join("\n"), wnets: (c.wirelessNetworks ?? []).join("\n"),
  guides: (c.guideSources ?? []).join("\n"), allow: (c.argos.allowIps ?? []).join("\n"),
});

/**
 * The server's settings, one part at a time: a menu of parts (with what each holds now) and the part being worked on.
 * Every part edits one draft; a bar floats at the bottom only while the draft differs from what is saved, with undo
 * and save, so nobody scrolls to find the button or leaves changes behind without noticing.
 */
export function SettingsSection({ api, client, channels, config, isAdmin, host, onSaved, onCatalog }: {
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
    server: [x.listen, x.extraPorts ?? [], (x.publicUrls ?? []).map((u) => u.trim()).filter(Boolean), (x.proxies ?? []).map((u) => u.trim()).filter(Boolean), x.serverName, x.supportPhone, !!x.monoLogos], payment: x.payment, guide: x.guideSources, alerts: x.alerts, cut: x.cutChannel,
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
            <TextField value={(c.proxies ?? []).join("\n")} onChange={(v) => setC({ ...c, proxies: v.split("\n") })} isDisabled={!isAdmin}>
              <Label>{T.set.proxies}</Label>
              <TextArea fullWidth rows={2} placeholder="10.0.0.5" className="font-mono text-sm" data-testid="iptv-proxies" />
              <p className="text-xs text-[var(--muted)]">{T.set.proxiesHelp}</p>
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
          <LicenseLink />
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
            <Button key={p.id} onPress={() => setPart(p.id)} aria-current={on ? "page" : undefined} data-testid={`iptv-set-${p.id}`}
              className={`plain group flex min-w-0 items-center gap-3 rounded-xl border px-3 py-2 text-left transition-colors lg:py-2.5 ${on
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
            </Button>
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
