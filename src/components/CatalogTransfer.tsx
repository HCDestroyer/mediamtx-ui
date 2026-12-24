import { useRef, useState, type ReactNode } from "react";
import { Button, toast, useOverlayState } from "@heroui/react";
import { Download, Upload } from "lucide-react";
import { AgentError } from "../core/agent/api";
import { CATALOG_KINDS, catalogChanges, type CatalogFile, type CatalogReport, type IptvApi } from "../core/agent/iptv";
import { downloadText } from "../core/download";
import { shareText } from "../core/native";
import { fmt, t } from "../i18n/es";
import { ResponsiveOverlay } from "./ResponsiveOverlay";
import { SwitchField, WhyDisabled } from "./SwitchField";

const T = t.iptv.catalogFile;

type Picked = { name: string; data: CatalogFile };

/**
 * Moves the IPTV catalog between nodes: one JSON file with categories, channels, bouquets, packages and logos (no
 * subscribers, devices, collections nor secrets). The import shows what would change before anything is written.
 */
export function CatalogTransfer({ api, onDone }: { api: IptvApi; onDone: () => void }) {
  const [busy, setBusy] = useState(false);
  const file = useRef<HTMLInputElement>(null);
  const [doc, setDoc] = useState<Picked | null>(null);
  const [error, setError] = useState<string | null>(null);
  const overlay = useOverlayState();

  const doExport = async () => {
    setBusy(true);
    try {
      const text = JSON.stringify(await api.exportCatalog());
      const name = `nodo-catalogo-${new Date().toISOString().slice(0, 10)}.json`;
      if (!(await shareText(T.shareTitle, text, T.shareDialog).catch(() => false))) downloadText(name, text, "application/json");
      toast.success(T.exported);
    } catch (e) {
      toast.danger((e instanceof AgentError && e.detail) || T.exportFailed);
    } finally {
      setBusy(false);
    }
  };

  const onFile = async (picked: File | undefined) => {
    if (!picked) return;
    try {
      setDoc({ name: picked.name, data: JSON.parse(await picked.text()) as CatalogFile });
      setError(null);
    } catch {
      setDoc(null);
      setError(T.invalid);
    }
    overlay.open();
  };

  return (
    <section className="flex flex-col gap-3 rounded-2xl border border-[var(--border)] bg-[var(--surface)] p-4 sm:flex-row sm:items-center" data-testid="iptv-catalog-file">
      <div className="min-w-0 flex-1">
        <h2 className="text-sm font-semibold">{T.title}</h2>
        <p className="text-xs text-[var(--muted)]">{T.help}</p>
      </div>
      <div className="flex flex-wrap gap-2">
        <Button size="sm" variant="secondary" onPress={() => void doExport()} isPending={busy}>
          <Download size={16} aria-hidden />
          {T.export}
        </Button>
        <Button size="sm" variant="secondary" onPress={() => file.current?.click()}>
          <Upload size={16} aria-hidden />
          {T.import}
        </Button>
        {/* native: hidden file picker opened from a HeroUI Button; HeroUI has no file trigger */}
        <input
          ref={file}
          type="file"
          accept="application/json,.json"
          hidden
          data-testid="iptv-catalog-input"
          onChange={(event) => {
            void onFile(event.target.files?.[0]);
            event.target.value = "";
          }}
        />
      </div>
      {overlay.isOpen ? (
        <ImportBody state={overlay} api={api} doc={doc} error={error} pick={() => file.current?.click()} onDone={onDone} />
      ) : null}
    </section>
  );
}

type Options = { replace: boolean; byName: boolean; packages: boolean };

function ImportBody({ state, api, doc, error: initialError, pick, onDone }: {
  state: ReturnType<typeof useOverlayState>; api: IptvApi; doc: Picked | null; error: string | null; pick: () => void; onDone: () => void;
}) {
  const [opt, setOpt] = useState<Options>({ replace: false, byName: true, packages: true });
  const [confirm, setConfirm] = useState(false);
  const [report, setReport] = useState<CatalogReport | null>(null);
  const [error, setError] = useState<string | null>(initialError);
  const [pending, setPending] = useState(false);
  const [checked, setChecked] = useState<unknown>(null);

  // A dry run whenever the file or an option changes: the node does the whole import and rolls it back.
  const check = async (data: unknown, o: Options) => {
    setPending(true);
    try {
      setReport(await api.importCatalog(data, { ...o, dryRun: true }));
      setError(null);
    } catch (e) {
      setReport(null);
      setError((e instanceof AgentError && e.detail) || T.failed);
    } finally {
      setPending(false);
    }
  };
  if (doc && checked !== doc.data) {
    setChecked(doc.data);
    void check(doc.data, opt);
  }
  const change = (patch: Partial<Options>) => {
    const next = { ...opt, ...patch };
    setOpt(next);
    if ("replace" in patch) setConfirm(false);
    if (doc) void check(doc.data, next);
  };

  const total = report ? catalogChanges(report) : 0;
  const reason = pending ? null : !doc ? T.pickFirst : !report ? null : total === 0 ? T.nothing : opt.replace && !confirm ? T.needConfirm : null;

  const run = async () => {
    if (!doc) return;
    setPending(true);
    try {
      const done = await api.importCatalog(doc.data, { ...opt, dryRun: false });
      toast.success(T.done, { description: done.missing.length ? fmt(T.doneMissing, { n: done.missing.length }) : undefined });
      onDone();
      state.close();
    } catch (e) {
      setError((e instanceof AgentError && e.detail) || T.failed);
      setPending(false);
    }
  };

  const size = (k: keyof CatalogFile) => (Array.isArray(doc?.data?.[k]) ? (doc!.data[k] as unknown[]).length : 0);

  return (
    <ResponsiveOverlay
      state={state}
      title={T.importTitle}
      size="lg"
      footer={
        <>
          <div className="min-w-0 flex-1">
            <WhyDisabled reason={reason} />
          </div>
          <Button variant="primary" onPress={() => void run()} isPending={pending} isDisabled={!doc || !report || total === 0 || (opt.replace && !confirm)}>
            {T.run}
          </Button>
        </>
      }
    >
      <div className="flex min-w-0 flex-col gap-4" data-testid="iptv-catalog-overlay">
        <p className="text-sm text-[var(--muted)]">{T.intro}</p>
        <div className="flex flex-wrap items-center gap-2">
          <Button variant="secondary" onPress={pick}>
            <Upload size={16} aria-hidden />
            {T.pick}
          </Button>
          {doc ? <span className="min-w-0 break-all text-sm text-[var(--muted)]">{doc.name}</span> : null}
        </div>
        {doc ? (
          <p className="text-xs text-[var(--muted)]">
            {fmt(T.fileSummary, { categories: size("categories"), channels: size("channels"), bouquets: size("bouquets"), packages: size("packages"), logos: size("logos"), radios: size("radios") })}
          </p>
        ) : null}
        {error ? <p role="alert" className="break-words text-sm text-[var(--danger)]">{error}</p> : null}
        {doc ? (
          <>
            <fieldset className="flex flex-col gap-2">
              <legend className="mb-1 text-sm font-medium">{T.mode}</legend>
              <div className="flex flex-wrap gap-2">
                <Button size="sm" variant={opt.replace ? "secondary" : "primary"} aria-pressed={!opt.replace} onPress={() => change({ replace: false })}>
                  {T.merge}
                </Button>
                <Button size="sm" variant={opt.replace ? "primary" : "secondary"} aria-pressed={opt.replace} onPress={() => change({ replace: true })}>
                  {T.replace}
                </Button>
              </div>
              <p className="text-xs text-[var(--muted)]">{opt.replace ? T.replaceHelp : T.mergeHelp}</p>
            </fieldset>
            <SwitchField label={T.byName} help={T.byNameHelp} isSelected={opt.byName} onChange={(v) => change({ byName: v })} />
            <SwitchField label={T.packages} help={T.packagesHelp} isSelected={opt.packages} onChange={(v) => change({ packages: v })} />
          </>
        ) : null}
        {report ? <ReportView report={report} total={total} /> : null}
        {report && opt.replace ? <SwitchField label={T.confirmReplace} help={T.confirmReplaceHelp} isSelected={confirm} onChange={setConfirm} /> : null}
      </div>
    </ResponsiveOverlay>
  );
}

/** The dry run's answer: counts by kind, the channels paired by name, those left out and the warnings. */
function ReportView({ report, total }: { report: CatalogReport; total: number }) {
  return (
    <div className="flex min-w-0 flex-col gap-3" data-testid="iptv-catalog-report">
      <ul className="grid gap-2 sm:grid-cols-2">
        {CATALOG_KINDS.map((k) => {
          const c = report[k];
          return (
            <li key={k} className="min-w-0 rounded-lg border border-[var(--border)] p-3">
              <p className="font-medium">{T.sections[k]}</p>
              <p className="text-xs text-[var(--muted)]">{fmt(T.counts, { created: c.created, updated: c.updated, unchanged: c.unchanged, skipped: c.skipped, removed: c.removed })}</p>
            </li>
          );
        })}
      </ul>
      {total === 0 ? <p className="text-sm text-[var(--muted)]">{T.nothing}</p> : null}
      {report.matched.length ? (
        <List title={fmt(T.matchedTitle, { n: report.matched.length })} open testId="iptv-catalog-matched">
          {report.matched.map((m) => (
            <li key={m.serviceId} className="break-words">{fmt(T.matched, { name: m.name || m.serviceId, service: m.serviceName || m.service, score: m.score })}</li>
          ))}
        </List>
      ) : null}
      {report.missing.length ? (
        <List title={fmt(T.missingTitle, { n: report.missing.length })} open tone="warning" testId="iptv-catalog-missing">
          {report.missing.map((m) => (
            <li key={m.serviceId} className="break-words">{m.name || m.serviceId}</li>
          ))}
        </List>
      ) : null}
      {report.warnings.length ? (
        <List title={fmt(T.warningsTitle, { n: report.warnings.length })} testId="iptv-catalog-warnings">
          {report.warnings.map((w, i) => (
            <li key={i} className="break-words">{w}</li>
          ))}
        </List>
      ) : null}
    </div>
  );
}

/** A list the operator may fold; the ones to review before importing start open. */
function List({ title, tone, open, testId, children }: { title: string; tone?: "warning"; open?: boolean; testId: string; children: ReactNode }) {
  return (
    <details className="min-w-0 rounded-lg border border-[var(--border)] p-3" open={open} data-testid={testId}>
      <summary className={`cursor-pointer break-words text-sm font-medium ${tone ? "text-[var(--warning)]" : ""}`}>{title}</summary>
      <ul className="mt-2 max-h-60 list-disc overflow-y-auto overflow-x-hidden pl-5 text-xs text-[var(--muted)]">{children}</ul>
    </details>
  );
}
