import { useCallback, useState } from "react";
import { Button, Chip, Input, TextField, ToggleButton, ToggleButtonGroup, toast, useOverlayState } from "@heroui/react";
import { Copy, KeyRound, Pencil, Plus, RefreshCw, Trash2 } from "lucide-react";
import type { ServiceApi, ServiceEntry, ServiceLicense, ServiceLicenseInput } from "../../core/agent/service";
import { ResponsiveOverlay } from "../../components/ResponsiveOverlay";
import { RowMenu } from "../../components/RowMenu";
import { EmptyView, ErrorView, LoadingView, problemOf } from "../../components/StateViews";
import { SwitchField } from "../../components/SwitchField";
import { fmt } from "../../i18n/es";
import { Confirm, EntryLogo, Field, LICENSE_COLOR, T, copy, day, errorText, licenseState, useLoad } from "./common";

const C = T.catalog;
// ---- licenses ----

const L = T.licenses;

function emptyInput(): ServiceLicenseInput {
  return { client: "", servers: [], maxServers: 0, maxNodos: 1, until: 0, suspended: false, note: "", radio: null, bonding: null };
}

function planLine(l: ServiceLicense): string {
  const servers = l.servers?.length ? fmt(L.someServers, { n: l.servers.length }) : L.allServers;
  const n = (v: number) => (v ? String(v) : L.radioNoLimit);
  const radio = l.radio ? ` · ${fmt(L.radioLine, { stations: n(l.radio.stations), listeners: n(l.radio.listeners) })}` : "";
  const bonding = l.bonding ? ` · ${fmt(L.bondingLine, { streams: n(l.bonding.streams) })}` : "";
  return `${servers} · ${l.maxServers ? fmt(L.atOnce, { n: l.maxServers }) : L.unlimited}${radio}${bonding}`;
}

export function LicensesView({ api, base }: { api: ServiceApi; base: string }) {
  const { data, error, reload } = useLoad(useCallback(() => api.licenses(), [api]));
  const catalog = useLoad(useCallback(() => api.catalog(), [api]));
  const [editing, setEditing] = useState<ServiceLicense | null>(null);
  const [target, setTarget] = useState<ServiceLicense | null>(null);
  const [key, setKey] = useState<ServiceLicense | null>(null);
  const form = useOverlayState();
  const del = useOverlayState();
  const rot = useOverlayState();
  const keyState = useOverlayState();
  const showKey = (l: ServiceLicense) => { setKey(l); keyState.open(); };
  const act = async (f: () => Promise<unknown>, ok: string) => {
    try {
      await f();
      toast.success(ok);
      reload();
    } catch (e) {
      toast.danger(T.failed, { description: errorText(e) });
    }
  };
  if (error && !data) return <ErrorView title={T.failed} problem={problemOf(error)} onRetry={reload} />;
  return (
    <section className="flex flex-col gap-4">
      <div className="flex justify-end">
        <Button variant="primary" onPress={() => { setEditing(null); form.open(); }} data-testid="svc-license-add"><Plus size={16} aria-hidden /> {L.add}</Button>
      </div>
      {!data ? <LoadingView label={T.loading} rows={3} /> : null}
      {data && data.length === 0 ? <EmptyView icon={KeyRound} title={L.empty} text={L.emptyHint} /> : null}
      {data && data.length > 0 ? (
        <ul className="flex flex-col divide-y divide-[var(--border)] rounded-2xl border border-[var(--border)]" data-testid="svc-licenses">
          {data.map((l) => {
            const st = licenseState(l);
            return (
              <li key={l.id} className="flex flex-wrap items-center gap-x-3 gap-y-1 px-3 py-2.5" data-testid={`svc-license-${l.id}`}>
                <div className="min-w-0 flex-1 basis-48">
                  <Button className="plain block max-w-full truncate text-left font-semibold hover:underline" onPress={() => { setEditing(l); form.open(); }}>{l.client}</Button>
                  <span className="block text-xs text-[var(--muted)]">{fmt(L.keyHint, { hint: l.hint })} · {planLine(l)}</span>
                </div>
                <div className="flex flex-wrap items-center gap-x-3 gap-y-1 text-xs text-[var(--muted)]">
                  <span>{L.cols.until}: {day(l.until)}</span>
                  <span>{L.cols.nodos}: {l.maxNodos ? fmt(L.nodosOf, { n: l.nodos, max: l.maxNodos }) : l.nodos}</span>
                </div>
                <Chip size="sm" variant="soft" color={LICENSE_COLOR[st]}>{L[st]}</Chip>
                <RowMenu label={fmt(L.menu, { name: l.client })} actions={[
                  { id: "edit", label: L.edit, icon: Pencil, onAction: () => { setEditing(l); form.open(); } },
                  { id: "rotate", label: L.rotate, icon: RefreshCw, onAction: () => { setTarget(l); rot.open(); } },
                  { id: "remove", label: L.remove, icon: Trash2, danger: true, onAction: () => { setTarget(l); del.open(); } },
                ]} />
              </li>
            );
          })}
        </ul>
      ) : null}
      {form.isOpen ? (
        <LicenseForm api={api} base={base} state={form} license={editing} catalog={catalog.data ?? []}
          onSaved={(l) => { reload(); catalog.reload(); if (l.key) showKey(l); }} />
      ) : null}
      <KeyDialog state={keyState} license={key} />
      <Confirm state={rot} title={fmt(L.rotateTitle, { name: target?.client ?? "" })} body={L.rotateText} action={L.rotate}
        onConfirm={() => target && void api.rotateLicense(target.id).then((l) => { reload(); showKey(l); }, (e) => toast.danger(T.failed, { description: errorText(e) }))} />
      <Confirm state={del} danger title={fmt(L.removeTitle, { name: target?.client ?? "" })} body={L.removeText} action={L.remove}
        onConfirm={() => target && void act(() => api.removeLicense(target.id), L.removed)} />
    </section>
  );
}

/** The key, shown once: right after the license is made or its key is changed. */
function KeyDialog({ state, license }: { state: ReturnType<typeof useOverlayState>; license: ServiceLicense | null }) {
  return (
    <ResponsiveOverlay state={state} title={L.keyTitle} cancel={false}
      footer={<Button variant="primary" onPress={state.close}>{L.keyDone}</Button>}>
      <div className="flex flex-col gap-3">
        <p className="text-sm">{license?.client}</p>
        <div className="flex flex-wrap items-center gap-2 rounded-xl border border-[var(--border)] bg-[var(--surface-secondary)] p-3">
          <code className="min-w-0 flex-1 break-all font-mono text-base font-semibold" data-testid="svc-license-key">{license?.key}</code>
          <Button size="sm" variant="secondary" onPress={() => license?.key && copy(license.key, L.keyCopied)}><Copy size={14} aria-hidden /> {L.keyCopy}</Button>
        </div>
        <p className="text-sm text-[var(--muted)]">{L.keyText}</p>
      </div>
    </ResponsiveOverlay>
  );
}

function toDate(unix: number | undefined): string {
  if (!unix) return "";
  const d = new Date(unix * 1000);
  return `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, "0")}-${String(d.getDate()).padStart(2, "0")}`;
}

function fromDate(s: string): number {
  if (!s) return 0;
  const [y, m, d] = s.split("-").map(Number);
  return Math.floor(new Date(y ?? 0, (m ?? 1) - 1, d ?? 1, 23, 59, 59).getTime() / 1000);
}

function LicenseForm({ api, base, state, license, catalog, onSaved }: {
  api: ServiceApi; base: string; state: ReturnType<typeof useOverlayState>; license: ServiceLicense | null; catalog: ServiceEntry[];
  onSaved: (l: ServiceLicense) => void;
}) {
  const [v, setV] = useState<ServiceLicenseInput>(() => license
    ? { client: license.client, servers: license.servers ?? [], maxServers: license.maxServers ?? 0, maxNodos: license.maxNodos ?? 0, until: license.until ?? 0, suspended: !!license.suspended, note: license.note ?? "",
      radio: license.radio ?? null, bonding: license.bonding ?? null }
    : emptyInput());
  const [busy, setBusy] = useState(false);
  const [find, setFind] = useState("");
  const set = (patch: Partial<ServiceLicenseInput>) => setV((x) => ({ ...x, ...patch }));
  const num = (s: string) => Math.max(0, Math.min(10000, Number.parseInt(s.replace(/\D/g, "") || "0", 10)));
  const save = async () => {
    setBusy(true);
    try {
      const saved = license ? await api.saveLicense(license.id, v) : await api.addLicense(v);
      toast.success(T.saved);
      state.close();
      onSaved(saved);
    } catch (e) {
      toast.danger(T.failed, { description: errorText(e) });
    } finally {
      setBusy(false);
    }
  };
  const q = find.trim().toLowerCase();
  const shown = catalog.filter((e) => !q || e.name.toLowerCase().includes(q));
  return (
    <ResponsiveOverlay state={state} title={license ? L.formEdit : L.formAdd} size="lg"
      footer={<Button variant="primary" isPending={busy} isDisabled={!v.client.trim()} onPress={() => void save()} data-testid="svc-license-save">{L.save}</Button>}>
      <div className="flex flex-col gap-4">
        <Field label={L.client} value={v.client} onChange={(client) => set({ client })} autoFocus testId="svc-license-client" />
        <div className="flex flex-col gap-2">
          <span className="text-sm font-medium">{L.servers}</span>
          {catalog.length > 8 ? (
            <TextField value={find} onChange={setFind} aria-label={C.search}><Input fullWidth placeholder={C.search} /></TextField>
          ) : null}
          <ToggleButtonGroup aria-label={L.servers} selectionMode="multiple" isDetached className="flex w-full flex-wrap justify-start gap-2"
            selectedKeys={v.servers}
            onSelectionChange={(keys) => set({ servers: [...v.servers.filter((id) => keys.has(id)), ...[...keys].map(String).filter((id) => !v.servers.includes(id))] })}>
            {shown.map((e) => {
              const on = v.servers.includes(e.id);
              return (
                <ToggleButton key={e.id} id={e.id} data-testid={`svc-license-server-${e.id}`}
                  className={`plain flex max-w-full items-center gap-2 rounded-xl border px-2 py-1.5 text-sm transition-colors ${on
                    ? "border-[var(--accent)] bg-[color-mix(in_oklab,var(--accent)_12%,transparent)] font-semibold" : "border-[var(--border)] hover:bg-[var(--surface-secondary)]"}`}>
                  <EntryLogo api={api} base={base} entry={e} size="size-6" />
                  <span className="break-words text-left">{e.name}</span>
                </ToggleButton>
              );
            })}
          </ToggleButtonGroup>
          <p className="text-xs text-[var(--muted)]">{L.serversHelp}</p>
        </div>
        <div className="grid gap-4 sm:grid-cols-2">
          <Field label={L.maxServers} value={String(v.maxServers)} onChange={(s) => set({ maxServers: num(s) })} mode="numeric" help={L.limitHelp} />
          <Field label={L.maxNodos} value={String(v.maxNodos)} onChange={(s) => set({ maxNodos: num(s) })} mode="numeric" help={L.limitHelp} />
        </div>
        <div className="flex flex-col gap-3">
          <SwitchField label={L.radio} help={L.radioHelp} isSelected={v.radio !== null}
            onChange={(on) => set({ radio: on ? { stations: 1, listeners: 100, outputs: 1 } : null })} />
          {v.radio ? (
            <div className="grid gap-4 sm:grid-cols-3">
              <Field label={L.radioStations} value={String(v.radio.stations)} onChange={(s) => v.radio && set({ radio: { ...v.radio, stations: num(s) } })}
                mode="numeric" help={L.limitHelp} testId="svc-license-radio-stations" />
              <Field label={L.radioListeners} value={String(v.radio.listeners)} mode="numeric" help={L.limitHelp}
                onChange={(s) => v.radio && set({ radio: { ...v.radio, listeners: Math.min(10000000, Number.parseInt(s.replace(/\D/g, "") || "0", 10)) } })} />
              <Field label={L.radioOutputs} value={String(v.radio.outputs)} onChange={(s) => v.radio && set({ radio: { ...v.radio, outputs: num(s) } })}
                mode="numeric" help={L.limitHelp} />
            </div>
          ) : null}
        </div>
        <div className="flex flex-col gap-3">
          <SwitchField label={L.bonding} help={L.bondingHelp} isSelected={v.bonding !== null} onChange={(on) => set({ bonding: on ? { streams: 1 } : null })} />
          {v.bonding ? <Field label={L.bondingStreams} value={String(v.bonding.streams)} onChange={(s) => set({ bonding: { streams: num(s) } })} mode="numeric" help={L.limitHelp} testId="svc-license-bonding-streams" /> : null}
        </div>
        <Field label={L.until} type="date" value={toDate(v.until)} onChange={(s) => set({ until: fromDate(s) })} help={L.untilHelp} />
        <SwitchField label={L.suspend} help={L.suspendHelp} isSelected={v.suspended} onChange={(suspended) => set({ suspended })} />
        <Field label={L.note} value={v.note} onChange={(note) => set({ note })} />
      </div>
    </ResponsiveOverlay>
  );
}

