import { useEffect, useState, type FormEvent } from "react";
import { RowMenu } from "../../components/RowMenu";
import { Alert, Button, Chip, Form, Input, Spinner, toast, useOverlayState } from "@heroui/react";
import { ArrowDown, Tv, Package, Layers, MonitorSmartphone, ArrowUp, Copy, Download, Network, Pencil, Smartphone, Plus, Trash2 } from "lucide-react";
import { groupsCsv, move, type PackageGroups, type IptvApi, type IptvBouquet, type IptvChannel, type IptvPackage, parseMoney } from "../../core/agent/iptv";
import { ResponsiveOverlay } from "../../components/ResponsiveOverlay";
import { SwitchField } from "../../components/SwitchField";
import { fmt } from "../../i18n/es";
import { ChannelAvatar, Checks, Confirm, Danger, Field, FormGroup, FormSteps, ListBar, Pick, T, copy, errorText, type Catalog } from "./shared";

/** An adjustment may be negative (a discount): "-50" is -5000 cents. */
export function parseSigned(text: string): number | null {
  const v = text.trim();
  const negative = v.startsWith("-");
  const cents = parseMoney(negative ? v.slice(1) : v);
  return cents === null ? null : negative ? -cents : cents;
}

// ---------------------------------------------------------------------------------------------------------------
// Packages

export function PackageForm({ state, api, catalog, editing, onDone }: {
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
export function OltGroups({ state, api, pkg }: { state: ReturnType<typeof useOverlayState>; api: IptvApi; pkg: IptvPackage }) {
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

export function PackagesSection({ api, catalog, onChange }: { api: IptvApi; catalog: Catalog; onChange: () => void }) {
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

export function BouquetForm({ state, api, catalog, editing, onDone }: {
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

export function BouquetsSection({ api, catalog, onChange }: { api: IptvApi; catalog: Catalog; onChange: () => void }) {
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

export const QUALITY_BG = { bad: "bg-[var(--danger)]", fair: "bg-[var(--warning)]", good: "bg-[var(--success)]" } as const;

export const QUALITY_ORDER = ["bad", "fair", "good"] as const; // bad on the baseline: the part to compare day to day
