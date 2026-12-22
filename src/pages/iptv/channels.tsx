import { useEffect, useState } from "react";
import { Choice } from "../../components/Choice";
import { LogoPicker } from "../../components/LogoGallery";
import { StickyBar } from "../../components/StickyBar";
import { Button, Card, Chip, ComboBox, Input, Label, ListBox, SearchField, Spinner, TextArea, TextField, ToggleButton, toast, useOverlayState } from "@heroui/react";
import { ArrowDown, Tv, ListVideo, ArrowUp, Baby, Pencil, Plus, Trash2, X } from "lucide-react";
import { type IptvApi, type IptvCategory, type IptvChannel, type IptvSummary, type BlockHit, type AvailabilityReport } from "../../core/agent/iptv";
import { ResponsiveOverlay } from "../../components/ResponsiveOverlay";
import { fmt, t } from "../../i18n/es";
import { hrefFor } from "../../router";
import { dayLabel } from "./quality";
import { ChannelAvatar, Danger, Field, FormGroup, ListBar, Pick, T, errorText, type Catalog } from "./shared";

export function ChannelForm({ state, api, catalog, channel, onDone }: { state: ReturnType<typeof useOverlayState>; api: IptvApi; catalog: Catalog; channel: IptvChannel; onDone: () => void }) {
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
export function BlocksCard({ api, value, onChange, disabled }: { api: IptvApi; value: { ips?: string[]; agents?: string[] }; onChange: (v: { ips?: string[]; agents?: string[] }) => void; disabled: boolean }) {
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
export function PortsField({ api, listen, value, onChange, disabled }: { api: IptvApi; listen: string; value: number[]; onChange: (v: number[]) => void; disabled: boolean }) {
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
export function minutesText(min: number): string {
  if (min < 60) return `${min} min`;
  if (min < 24 * 60) return `${Math.floor(min / 60)} h${min % 60 ? ` ${min % 60} min` : ""}`;
  const h = Math.floor(min / 60);
  return `${Math.floor(h / 24)} d${h % 24 ? ` ${h % 24} h` : ""}`;
}

export const pctText = (v: number) => (v * 100).toLocaleString("es", { maximumFractionDigits: v >= 0.999 && v < 1 ? 2 : 1 });

/** Which channels lost their signal in the last days, how long and how often, with a square per day. */
export function SignalCard({ api }: { api: IptvApi }) {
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
          {lost.length > shown.length ? <Button className="plain self-start text-xs underline" onPress={() => setAll(true)}>{fmt(S.more, { n: lost.length - shown.length })}</Button> : null}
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

export function ChannelsSection({ api, catalog, onChange }: { api: IptvApi; catalog: Catalog; onChange: () => void }) {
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
  const chip = (on: boolean) => `plain whitespace-nowrap rounded-full border px-3 py-1.5 text-xs font-semibold transition-colors ${on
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
          {/* Pressing the chosen category again (or "all") goes back to all of them. */}
          <Choice aria-label={T.ch.category} value={String(cat)} onChange={(v) => setCat(v === "all" ? "all" : Number(v))} onClear={() => setCat("all")}
            isDetached className="flex w-full flex-wrap justify-start gap-1.5">
            <ToggleButton id="all" className={chip(cat === "all")}>{T.ch.allCats} · {catalog.channels.length}</ToggleButton>
            {used.map((c) => (
              <ToggleButton key={c.id} id={String(c.id)} className={chip(cat === c.id)}>
                {c.name} · {catalog.channels.filter((ch) => ch.categoryId === c.id).length}
              </ToggleButton>
            ))}
          </Choice>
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
export function CategoryChannels({ api, catalog, category, onChange }: { api: IptvApi; catalog: Catalog; category: IptvCategory; onChange: () => void }) {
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

export function CategoriesSection({ api, catalog, onChange }: { api: IptvApi; catalog: Catalog; onChange: () => void }) {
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
