import { useRef, useState } from "react";
import { Button, Card, Chip, toast, useOverlayState } from "@heroui/react";
import { Download, Upload } from "lucide-react";
import { AgentError, type AgentClient } from "../core/agent/api";
import type { NodeConfigReport, NodeConfigSection } from "../core/agent/types";
import { downloadText } from "../core/download";
import { shareText } from "../core/native";
import { fmt, t } from "../i18n/es";
import { ResponsiveOverlay } from "./ResponsiveOverlay";
import { SwitchField, WhyDisabled } from "./SwitchField";

const SECTIONS = [
  ["services", t.nodeConfig.sectionServices],
  ["play", t.nodeConfig.sectionPlay],
  ["dvb", t.nodeConfig.sectionDvb],
  ["softcam", t.nodeConfig.sectionSoftcam],
  ["accounts", t.nodeConfig.sectionAccounts],
  ["node", t.nodeConfig.sectionNode],
] as const;

const changes = (s: NodeConfigSection) => s.created + s.updated + s.removed;

/** Backs up or copies the whole node: one JSON file with everything the agent keeps, passwords included by default. */
export function NodeConfigCard({ client }: { client: AgentClient }) {
  const [secrets, setSecrets] = useState(true);
  const [busy, setBusy] = useState(false);
  const file = useRef<HTMLInputElement>(null);
  const [doc, setDoc] = useState<{ name: string; data: unknown } | null>(null);
  const [error, setError] = useState<string | null>(null);
  const overlay = useOverlayState();

  const doExport = async () => {
    setBusy(true);
    try {
      const text = JSON.stringify(await client.exportConfig(secrets), null, 2);
      const name = `nodo-config-${new Date().toISOString().slice(0, 10)}.json`;
      if (!(await shareText(t.nodeConfig.shareTitle, text, t.nodeConfig.shareDialog).catch(() => false))) downloadText(name, text, "application/json");
      toast.success(secrets ? t.nodeConfig.exportedSecrets : t.nodeConfig.exported);
    } catch (e) {
      toast.danger((e instanceof AgentError && e.detail) || t.nodeConfig.exportFailed);
    } finally {
      setBusy(false);
    }
  };

  const onFile = async (picked: File | undefined) => {
    if (!picked) return;
    try {
      setDoc({ name: picked.name, data: JSON.parse(await picked.text()) });
      setError(null);
    } catch {
      setDoc(null);
      setError(t.nodeConfig.invalid);
    }
    overlay.open();
  };

  return (
    <Card>
      <Card.Header>
        <Card.Title>{t.nodeConfig.title}</Card.Title>
      </Card.Header>
      <Card.Content className="flex flex-col gap-4">
        <p className="text-sm text-[var(--muted)]">{t.nodeConfig.help}</p>
        <SwitchField label={t.nodeConfig.includeSecrets} help={t.nodeConfig.includeSecretsHelp} isSelected={secrets} onChange={setSecrets} />
        <p role={secrets ? "alert" : undefined} data-testid="node-config-note" className={`text-xs ${secrets ? "text-[var(--danger)]" : "text-[var(--muted)]"}`}>
          {secrets ? t.nodeConfig.secretsWarning : t.nodeConfig.noSecretsNote}
        </p>
        <div className="flex flex-wrap gap-2">
          <Button variant="secondary" onPress={() => void doExport()} isPending={busy}>
            <Download size={16} aria-hidden />
            {t.nodeConfig.export}
          </Button>
          <Button variant="secondary" onPress={() => file.current?.click()}>
            <Upload size={16} aria-hidden />
            {t.nodeConfig.import}
          </Button>
          {/* native: hidden file picker opened from a HeroUI Button; HeroUI has no file trigger */}
          <input
            ref={file}
            type="file"
            accept="application/json,.json"
            hidden
            data-testid="node-config-file"
            onChange={(event) => {
              void onFile(event.target.files?.[0]);
              event.target.value = "";
            }}
          />
        </div>
      </Card.Content>
      {overlay.isOpen ? (
        <ImportBody
          state={overlay}
          client={client}
          doc={doc}
          error={error}
          pick={() => file.current?.click()}
        />
      ) : null}
    </Card>
  );
}

function ImportBody({ state, client, doc, error: initialError, pick }: { state: ReturnType<typeof useOverlayState>; client: AgentClient; doc: { name: string; data: unknown } | null; error: string | null; pick: () => void }) {
  const [replace, setReplace] = useState(false);
  const [confirm, setConfirm] = useState(false);
  const [report, setReport] = useState<NodeConfigReport | null>(null);
  const [error, setError] = useState<string | null>(initialError);
  const [pending, setPending] = useState(false);
  const [started, setStarted] = useState<unknown>(null);

  // Check the file (dry run) whenever it or the mode changes; nothing is written.
  const check = async (data: unknown, mode: boolean) => {
    setPending(true);
    try {
      setReport(await client.importConfig(data, { replace: mode, dryRun: true }));
      setError(null);
    } catch (e) {
      // The agent answers 422 with the report of what is wrong.
      setReport(null);
      setError((e instanceof AgentError && e.detail) || t.nodeConfig.failed);
    } finally {
      setPending(false);
    }
  };
  if (doc && started !== doc.data) {
    setStarted(doc.data);
    void check(doc.data, replace);
  }

  const toggleMode = (value: boolean) => {
    setReplace(value);
    setConfirm(false);
    if (doc) void check(doc.data, value);
  };

  const sections = report ? SECTIONS.filter(([key]) => report.sections[key]) : [];
  const total = sections.reduce((n, [key]) => n + changes(report!.sections[key]!), 0);
  const sectionErrors = sections.flatMap(([key]) => report!.sections[key]!.errors);
  const warnings = sections.flatMap(([key]) => report!.sections[key]!.warnings);
  const blocked = !report || sectionErrors.length > 0 || report.errors.length > 0;
  const reason = pending ? null : !doc ? t.nodeConfig.pickFirst : blocked ? null : total === 0 ? t.nodeConfig.nothing : replace && !confirm ? t.nodeConfig.needConfirm : null;

  const run = async () => {
    if (!doc) return;
    setPending(true);
    try {
      const done = await client.importConfig(doc.data, { replace, dryRun: false });
      const notes = Object.values(done.sections).reduce((n, s) => n + (s?.warnings.length ?? 0), 0);
      toast.success(t.nodeConfig.done, { description: notes ? fmt(t.nodeConfig.doneWarnings, { n: notes }) : undefined });
      state.close();
    } catch (e) {
      setError((e instanceof AgentError && e.detail) || t.nodeConfig.failed);
      setPending(false);
    }
  };

  return (
    <ResponsiveOverlay
      state={state}
      title={t.nodeConfig.importTitle}
      size="lg"
      footer={
        <>
          <div className="min-w-0 flex-1">
            <WhyDisabled reason={reason} />
          </div>
          <Button variant="primary" onPress={() => void run()} isPending={pending} isDisabled={!doc || blocked || total === 0 || (replace && !confirm)}>
            {t.nodeConfig.run}
          </Button>
        </>
      }
    >
      <div className="flex flex-col gap-4" data-testid="node-config-overlay">
        <p className="text-sm text-[var(--muted)]">{t.nodeConfig.intro}</p>
        <div className="flex flex-wrap items-center gap-2">
          <Button variant="secondary" onPress={pick}>
            <Upload size={16} aria-hidden />
            {t.nodeConfig.pick}
          </Button>
          {doc ? <span className="min-w-0 truncate text-sm text-[var(--muted)]">{doc.name}</span> : null}
        </div>
        {error ? (
          <p role="alert" className="text-sm text-[var(--danger)]">
            {error}
          </p>
        ) : null}
        {doc && (doc.data as { containsSecrets?: boolean } | null)?.containsSecrets !== undefined ? (
          <p className="text-xs text-[var(--muted)]">{(doc.data as { containsSecrets: boolean }).containsSecrets ? t.nodeConfig.fileSecrets : t.nodeConfig.fileNoSecrets}</p>
        ) : null}
        {doc ? (
          <fieldset className="flex flex-col gap-2">
            <legend className="mb-1 text-sm font-medium">{t.nodeConfig.mode}</legend>
            <div className="flex flex-wrap gap-2">
              <Button size="sm" variant={replace ? "secondary" : "primary"} aria-pressed={!replace} onPress={() => toggleMode(false)}>
                {t.nodeConfig.merge}
              </Button>
              <Button size="sm" variant={replace ? "primary" : "secondary"} aria-pressed={replace} onPress={() => toggleMode(true)}>
                {t.nodeConfig.replace}
              </Button>
            </div>
            <p className="text-xs text-[var(--muted)]">{replace ? t.nodeConfig.replaceHelp : t.nodeConfig.mergeHelp}</p>
          </fieldset>
        ) : null}
        {report ? (
          <>
            <ul className="flex flex-col gap-2" data-testid="node-config-report">
              {sections.map(([key, label]) => {
                const s = report.sections[key]!;
                return (
                  <li key={key} className="rounded-lg border border-[var(--border)] p-3">
                    <div className="flex items-center gap-2">
                      <span className="min-w-0 flex-1 font-medium">{label}</span>
                      {s.errors.length ? (
                        <Chip size="sm" color="danger" variant="soft">
                          {t.astraImport.statusError}
                        </Chip>
                      ) : null}
                    </div>
                    <p className="text-xs text-[var(--muted)]">{fmt(t.nodeConfig.counts, { created: s.created, updated: s.updated, skipped: s.skipped, removed: s.removed })}</p>
                    {s.errors.map((m, i) => (
                      <p key={`e${i}`} className="mt-1 text-xs text-[var(--danger)]">
                        {m}
                      </p>
                    ))}
                    {s.warnings.length ? (
                      <ul className="mt-1 list-disc pl-5 text-xs text-[var(--muted)]" aria-label={t.astraImport.warningsTitle}>
                        {s.warnings.map((m, i) => (
                          <li key={i}>{m}</li>
                        ))}
                      </ul>
                    ) : null}
                  </li>
                );
              })}
            </ul>
            {warnings.length === 0 && sectionErrors.length === 0 && total === 0 ? <p className="text-sm text-[var(--muted)]">{t.nodeConfig.nothing}</p> : null}
            {replace ? <SwitchField label={t.nodeConfig.confirmReplace} help={t.nodeConfig.confirmReplaceHelp} isSelected={confirm} onChange={setConfirm} /> : null}
          </>
        ) : null}
      </div>
    </ResponsiveOverlay>
  );
}
