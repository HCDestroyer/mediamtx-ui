import { useRef, useState } from "react";
import { Button, Chip, type UseOverlayStateReturn } from "@heroui/react";
import { Upload } from "lucide-react";
import { AgentError, type AgentClient } from "../core/agent/api";
import type { AstraConfigReport, AstraImportItem, AstraImportReport } from "../core/agent/types";
import { fmt, t } from "../i18n/es";
import { ResponsiveOverlay } from "./ResponsiveOverlay";
import { SwitchField, WhyDisabled } from "./SwitchField";

interface Props {
  state: UseOverlayStateReturn;
  client: AgentClient;
  /** Called after services were created. */
  onImported: (created: number) => void;
}

export function AstraImportOverlay(props: Props) {
  // Mounted only while open, so every open starts from the file picker.
  return props.state.isOpen ? <Body {...props} /> : null;
}

const STATUS_COLOR = { ok: "success", skipped: "default", error: "danger" } as const;
const STATUS_LABEL = { ok: t.astraImport.statusOk, skipped: t.astraImport.statusSkipped, error: t.astraImport.statusError } as const;

function Body({ state, client, onImported }: Props) {
  const input = useRef<HTMLInputElement>(null);
  const [document, setDocument] = useState<unknown>(null);
  const [report, setReport] = useState<AstraImportReport | null>(null);
  const [config, setConfig] = useState<AstraConfigReport | null>(null);
  const [enable, setEnable] = useState(false);
  const [passthrough, setPassthrough] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [pending, setPending] = useState(false);

  const preview = async (doc: unknown, keep: boolean) => {
    setPending(true);
    try {
      setReport(await client.importAstra(doc, { dryRun: true, enable: keep }));
      setError(null);
      // Receivers and card servers need an admin; for anyone else (or an older agent) this is simply skipped.
      const found = await client.importAstraConfig(doc, true).catch(() => null);
      setConfig(found ? { ...found, receivers: found.receivers ?? [], servers: found.servers ?? [] } : null);
    } catch (e) {
      setReport(null);
      setError((e instanceof AgentError && e.detail) || t.astraImport.failed);
    } finally {
      setPending(false);
    }
  };

  const onFile = async (file: File | undefined) => {
    if (!file) return;
    let doc: unknown;
    try {
      doc = JSON.parse(await file.text());
    } catch {
      setDocument(null);
      setReport(null);
      setError(t.astraImport.invalid);
      return;
    }
    setDocument(doc);
    await preview(doc, enable);
  };

  const toggle = (value: boolean) => {
    setEnable(value);
    if (document) void preview(document, value);
  };

  const run = async () => {
    setPending(true);
    try {
      // First the receivers and card servers, so the services find them when they start.
      if (config && (config.receivers.some((r) => r.status === "ok") || config.servers.some((r) => r.status === "ok"))) {
        await client.importAstraConfig(document, false).catch(() => null);
      }
      const result = await client.importAstra(document, { dryRun: false, enable, passthrough });
      onImported(result.created);
      state.close();
    } catch (e) {
      setError((e instanceof AgentError && e.detail) || t.astraImport.failed);
      setPending(false);
    }
  };

  const count = (status: AstraImportItem["status"]) => report?.items?.filter((i) => i.status === status).length ?? 0;
  const ok = count("ok");

  return (
    <ResponsiveOverlay
      state={state}
      title={t.astraImport.title}
      size="lg"
      footer={
        <>
          <div className="min-w-0 flex-1">
            <WhyDisabled reason={!pending && ok === 0 ? (report ? t.astraImport.nothingToImport : t.astraImport.pickFirst) : null} />
          </div>
          <Button variant="primary" onPress={() => void run()} isPending={pending} isDisabled={ok === 0}>
            {fmt(t.astraImport.run, { n: ok })}
          </Button>
        </>
      }
    >
      <div className="flex flex-col gap-4">
        <p className="text-sm text-[var(--muted)]">{t.astraImport.intro}</p>
        <div>
          {/* native: hidden file picker opened from a HeroUI Button; HeroUI has no file trigger */}
          <input ref={input} type="file" accept=".json,application/json" className="hidden" data-testid="astra-file" onChange={(e) => void onFile(e.target.files?.[0])} />
          <Button variant="secondary" onPress={() => input.current?.click()}>
            <Upload size={16} aria-hidden />
            {report ? t.astraImport.another : t.astraImport.pick}
          </Button>
        </div>
        {error ? (
          <p role="alert" className="text-sm text-[var(--danger)]">
            {error}
          </p>
        ) : null}
        {report ? (
          <>
            <p className="text-sm font-medium">{fmt(t.astraImport.summary, { ok, skipped: count("skipped"), error: count("error") })}</p>
            {config && (config.receivers.length > 0 || config.servers.length > 0) ? (
              <p className="text-sm text-[var(--muted)]">
                {fmt(t.astraImport.config, {
                  receivers: config.receivers.filter((r) => r.status === "ok").length,
                  servers: config.servers.filter((r) => r.status === "ok").length,
                })}
              </p>
            ) : null}
            <SwitchField label={t.astraImport.passthrough} help={t.astraImport.passthroughHelp} isSelected={passthrough} onChange={setPassthrough} />
            <SwitchField label={t.astraImport.enable} help={t.astraImport.enableHelp} isSelected={enable} onChange={toggle} isPending={pending} />
            <ul className="flex max-h-80 flex-col gap-2 overflow-y-auto">
              {(report.items ?? []).map((item, i) => (
                <li key={`${item.sourceId}-${i}`} className="rounded-lg border border-[var(--border)] p-3">
                  <div className="flex items-center gap-2">
                    <span className="min-w-0 flex-1 truncate font-medium">{item.name || item.sourceId}</span>
                    <Chip size="sm" color={STATUS_COLOR[item.status]} variant="soft">
                      {STATUS_LABEL[item.status]}
                    </Chip>
                  </div>
                  {item.error ? <p className="mt-1 text-xs text-[var(--danger)]">{item.error}</p> : null}
                  {item.warnings?.length ? (
                    <ul className="mt-1 list-disc pl-5 text-xs text-[var(--muted)]" aria-label={t.astraImport.warningsTitle}>
                      {item.warnings.map((w, j) => (
                        <li key={j}>{w}</li>
                      ))}
                    </ul>
                  ) : null}
                </li>
              ))}
            </ul>
          </>
        ) : null}
      </div>
    </ResponsiveOverlay>
  );
}
