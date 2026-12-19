import { useCallback, useEffect, useRef, useState } from "react";
import { Button, Chip, Spinner, useOverlayState } from "@heroui/react";
import { ListTree, RefreshCw } from "lucide-react";
import { AgentError } from "../core/agent/api";
import type { AgentProgram, ProbeResult } from "../core/agent/types";
import { applyOptions, readOptions } from "../core/addressOptions";
import { useActiveAgent } from "../hooks/useAgentClient";
import { fmt, t } from "../i18n/es";
import { ResponsiveOverlay } from "./ResponsiveOverlay";

const hex = (n: number) => `0x${n.toString(16).toUpperCase().padStart(4, "0")}`;
const KIND: Record<string, string> = { video: t.services.video, audio: t.services.audio, subtitle: t.services.subtitles, data: t.services.data };

interface ButtonProps {
  url: string;
  index: number;
  /** The program a running channel already found here: shown at once, without reading the input. */
  known?: AgentProgram;
  /** Offered in the editor: copies the program into the service's structure. */
  onUseStructure?: (program: AgentProgram) => void;
  /** "icon" next to an address field; "chip" in a status row. */
  look?: "icon" | "chip";
}

/** Opens the window that reads an input and lists its programs and PIDs. */
export function InputPidsButton({ url, index, known, onUseStructure, look = "icon" }: ButtonProps) {
  const state = useOverlayState();
  const label = fmt(t.inputPids.openN, { n: index + 1 });
  return (
    <>
      {look === "icon" ? (
        <Button isIconOnly size="sm" variant="ghost" aria-label={label} onPress={state.open} isDisabled={!url.trim()} className="shrink-0">
          <ListTree size={16} aria-hidden />
        </Button>
      ) : (
        <Button size="sm" variant="tertiary" aria-label={label} onPress={state.open}>
          <ListTree size={14} aria-hidden />
          {t.inputPids.open}
        </Button>
      )}
      {state.isOpen ? <Body state={state} url={url.trim()} known={known} onUseStructure={onUseStructure} /> : null}
    </>
  );
}

type Read =
  | { state: "reading" }
  | { state: "done"; result: ProbeResult }
  | { state: "failed"; text: string };

function failure(error: unknown): string {
  if (error instanceof AgentError) {
    if (error.status === 429) return t.inputPids.busy;
    if (error.status === 422 && /dvb|unsupported/i.test(error.detail ?? "")) return t.inputPids.unsupported;
    return error.detail || error.message;
  }
  return String(error);
}

function Body({ state, url, known, onUseStructure }: { state: ReturnType<typeof useOverlayState>; url: string; known?: AgentProgram; onUseStructure?: (p: AgentProgram) => void }) {
  const { client } = useActiveAgent();
  // The status shows secrets as ***: such an address cannot be read again from here (the editor has the real one).
  const masked = url.includes("***");
  // The program asked for (#pnr), when the source carries several.
  const [pnr, setPnr] = useState<string | undefined>(() => readOptions(url).pnr ?? undefined);
  const [read, setRead] = useState<Read>(() =>
    known ? { state: "done", result: { program: known, source: "running" } } : masked ? { state: "failed", text: t.inputPids.masked } : { state: "reading" });
  const [copied, setCopied] = useState(false);
  const turn = useRef(0);

  const target = pnr === (readOptions(url).pnr ?? undefined) ? url : applyOptions(url, { pnr });
  const load = useCallback(() => {
    if (!client || masked) return;
    const mine = ++turn.current;
    setRead({ state: "reading" });
    setCopied(false);
    client.probe(target).then(
      (result) => mine === turn.current && setRead({ state: "done", result }),
      (error: unknown) => mine === turn.current && setRead({ state: "failed", text: failure(error) }),
    );
  }, [client, target, masked]);

  const first = useRef(true);
  useEffect(() => {
    // A known program is shown as is the first time; any later change (another program) reads the input.
    if (first.current && known) {
      first.current = false;
      return;
    }
    first.current = false;
    load();
  }, [load, known]);
  useEffect(() => () => { turn.current++; }, []);

  const result = read.state === "done" ? read.result : null;
  const program = result?.program;
  const programs = result?.programs ?? [];

  return (
    <ResponsiveOverlay
      state={state}
      title={t.inputPids.title}
      size="lg"
      cancel={t.inputPids.close}
      footer={
        <>
          <Button variant="secondary" onPress={load} isDisabled={read.state === "reading" || !client || masked}>
            <RefreshCw size={14} aria-hidden />
            {t.inputPids.reload}
          </Button>
          {onUseStructure && program ? (
            <Button variant="primary" onPress={() => { onUseStructure(program); setCopied(true); }} isDisabled={copied}>
              {copied ? t.inputPids.copied : t.inputPids.useStructure}
            </Button>
          ) : null}
        </>
      }
    >
      <div className="mx-auto flex w-full max-w-xl flex-col gap-4">
        <div className="flex flex-col gap-1 rounded-xl border border-[var(--border)] bg-[var(--surface-secondary)] p-3">
          <span className="text-xs text-[var(--muted)]">{t.inputPids.address}</span>
          <code className="break-all font-mono text-xs">{target}</code>
          {result ? (
            <span className="text-xs text-[var(--muted)]">{result.source === "running" ? t.inputPids.fromRunning : t.inputPids.fromRead}</span>
          ) : null}
        </div>

        {read.state === "reading" ? (
          <div role="status" className="flex items-center justify-center gap-2 py-10 text-sm text-[var(--muted)]">
            <Spinner size="sm" />
            {t.inputPids.reading}
          </div>
        ) : read.state === "failed" ? (
          <p role="alert" className="py-6 text-center text-sm text-[var(--danger)]">{fmt(t.inputPids.failed, { error: read.text })}</p>
        ) : program ? (
          <>
            {programs.length > 1 ? (
              <div className="flex flex-col gap-1.5">
                <span className="text-xs font-semibold uppercase tracking-wider text-[var(--muted)]">{fmt(t.inputPids.programs, { n: programs.length })}</span>
                <div className="flex flex-wrap gap-1.5" role="group" aria-label={fmt(t.inputPids.programs, { n: programs.length })}>
                  {programs.map((n) => (
                    <Button key={n} size="sm" variant={n === program.number ? "primary" : "tertiary"} aria-pressed={n === program.number} onPress={() => setPnr(String(n))}>
                      {n}
                    </Button>
                  ))}
                </div>
                <p className="text-xs text-[var(--muted)]">{t.inputPids.programsHelp}</p>
              </div>
            ) : null}

            <dl className="grid grid-cols-3 gap-2 text-center">
              {[
                [t.inputPids.program, String(program.number)],
                ["PMT", `${program.pmtPid}`],
                ["PCR", `${program.pcrPid}`],
              ].map(([k, v]) => (
                <div key={k} className="rounded-xl border border-[var(--border)] px-2 py-2">
                  <dt className="text-[11px] uppercase tracking-wider text-[var(--muted)]">{k}</dt>
                  <dd className="font-mono text-base font-semibold">{v}</dd>
                </div>
              ))}
            </dl>

            <div className="overflow-hidden rounded-xl border border-[var(--border)]">
              <table className="w-full table-fixed break-words text-sm" data-testid="input-pids">
                <thead className="bg-[var(--surface-secondary)] text-left text-[11px] uppercase tracking-wider text-[var(--muted)]">
                  <tr>
                    <th className="px-3 py-2 font-semibold">PID</th>
                    <th className="px-3 py-2 font-semibold">{t.inputPids.kind}</th>
                    <th className="px-3 py-2 font-semibold">{t.inputPids.codec}</th>
                    <th className="px-3 py-2 font-semibold">{t.inputPids.lang}</th>
                  </tr>
                </thead>
                <tbody className="divide-y divide-[var(--border)]">
                  {program.streams.map((st) => (
                    <tr key={st.pid}>
                      <td className="px-3 py-2 font-mono">
                        {st.pid} <span className="text-xs text-[var(--muted)]">{hex(st.pid)}</span>
                      </td>
                      <td className="px-3 py-2">
                        {KIND[st.kind] ?? st.kind}
                        {st.pid === program.pcrPid ? <Chip size="sm" variant="soft" className="ml-1.5">PCR</Chip> : null}
                      </td>
                      <td className="px-3 py-2 font-mono text-xs">{st.codec} <span className="text-[var(--muted)]">({hex(st.type).replace("0x00", "0x")})</span></td>
                      <td className="px-3 py-2">{st.lang || <span className="text-[var(--muted)]">—</span>}</td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
            {program.streams.length === 0 ? <p className="text-center text-sm text-[var(--muted)]">{t.inputPids.noStreams}</p> : null}
            {onUseStructure ? <p className="text-xs text-[var(--muted)]">{t.inputPids.useStructureHelp}</p> : null}
          </>
        ) : null}
      </div>
    </ResponsiveOverlay>
  );
}
