import { useCallback, useEffect, useRef, useState } from "react";
import { Button, Chip, EmptyState, Input, TextField } from "@heroui/react";
import { RefreshCw, ScrollText } from "lucide-react";
import { AgentError } from "../core/agent/api";
import type { AuditEntry, AuditKind, AuditQuery } from "../core/agent/types";
import { useActiveAgent } from "../hooks/useAgentClient";
import { fmt, t } from "../i18n/es";
import { EmptyView, LoadingView } from "../components/StateViews";
import { hrefFor } from "../router";

const KINDS: AuditKind[] = ["change", "service", "auth", "system"];
const PAGE = 100;

/** `#/audit?service=id` opens the history of one service. */
function serviceFromHash(): string {
  const q = window.location.hash.split("?")[1] ?? "";
  return new URLSearchParams(q).get("service") ?? "";
}

export function entryTitle(e: AuditEntry): string {
  const actions = t.audit.actions as Record<string, string>;
  const failed = e.action?.endsWith(".failed");
  const base = e.action ? actions[failed ? e.action.slice(0, -".failed".length) : e.action] : undefined;
  if (!base) return e.message;
  return base + (e.target ? ` (${e.target})` : "") + (failed && e.action !== "auth.login.failed" ? t.audit.failedSuffix : "");
}

const LEVEL_COLOR = { info: "default", warn: "warning", error: "danger" } as const;

export default function AuditPage() {
  const { client } = useActiveAgent();
  const [kind, setKind] = useState<AuditKind | "">("");
  const [problems, setProblems] = useState(false);
  const [service, setService] = useState(serviceFromHash);
  const [text, setText] = useState("");
  const [entries, setEntries] = useState<AuditEntry[] | null>(null);
  const [more, setMore] = useState(false);
  const [error, setError] = useState("");
  const [auto, setAuto] = useState(true);
  const loaded = useRef(PAGE);

  const query = useCallback(
    (extra: Partial<AuditQuery> = {}): AuditQuery => ({ kind: kind || undefined, level: problems ? "warn" : undefined, service: service.trim() || undefined, q: text.trim() || undefined, limit: PAGE, ...extra }),
    [kind, problems, service, text],
  );

  const load = useCallback(async () => {
    if (!client) return;
    try {
      const list = await client.audit(query({ limit: Math.max(loaded.current, PAGE) }));
      setEntries(list);
      setMore(list.length >= loaded.current);
      setError("");
    } catch (e) {
      setError(e instanceof AgentError && e.status === 404 ? t.audit.unsupported : e instanceof Error ? e.message : String(e));
    }
  }, [client, query]);

  useEffect(() => {
    loaded.current = PAGE;
    const id = setTimeout(() => void load(), text ? 250 : 0);
    return () => clearTimeout(id);
  }, [load, text]);

  useEffect(() => {
    if (!auto) return;
    const id = setInterval(() => void load(), 5000);
    return () => clearInterval(id);
  }, [auto, load]);

  const loadMore = async () => {
    if (!client || !entries?.length) return;
    const older = await client.audit(query({ before: entries[entries.length - 1]!.id }));
    loaded.current += older.length;
    setEntries([...entries, ...older]);
    setMore(older.length >= PAGE);
  };

  return (
    <div className="mx-auto flex w-full max-w-4xl flex-col gap-4">
      <div>
        <h1 className="page-title">{t.audit.title}</h1>
        <p className="text-sm text-[var(--muted)]">{t.audit.subtitle}</p>
      </div>

      {!client ? (
        <EmptyState className="flex flex-col items-center gap-2 py-16 text-center">
          <ScrollText size={32} aria-hidden className="text-[var(--muted)]" />
          <a href={hrefFor({ name: "servers" })} className="text-sm font-medium text-[var(--accent)] underline">{t.play.noAgentAction}</a>
        </EmptyState>
      ) : (
        <>
          <div className="flex flex-wrap items-end gap-3">
            <TextField className="min-w-48 flex-1">
              <label className="text-sm font-medium" htmlFor="audit-q">{t.audit.search}</label>
              <Input id="audit-q" value={text} placeholder={t.audit.searchPlaceholder} onChange={(e) => setText(e.target.value)} />
            </TextField>
            <TextField className="w-44">
              <label className="text-sm font-medium" htmlFor="audit-service">{t.audit.service}</label>
              <Input id="audit-service" value={service} placeholder={t.audit.servicePlaceholder} onChange={(e) => setService(e.target.value)} />
            </TextField>
            <Button variant="secondary" onPress={() => void load()}>
              <RefreshCw size={16} aria-hidden /> {t.audit.refresh}
            </Button>
          </div>
          <div className="flex flex-wrap items-center gap-2" role="group" aria-label={t.audit.title}>
            <Button size="sm" variant={kind === "" ? "primary" : "secondary"} onPress={() => setKind("")}>{t.audit.allKinds}</Button>
            {KINDS.map((k) => (
              <Button key={k} size="sm" variant={kind === k ? "primary" : "secondary"} onPress={() => setKind(k)}>{t.audit.kinds[k]}</Button>
            ))}
            <span className="mx-1 h-5 w-px bg-[var(--border)]" aria-hidden />
            <Button size="sm" variant={problems ? "primary" : "secondary"} onPress={() => setProblems(!problems)}>{t.audit.levelProblems}</Button>
            <Button size="sm" variant={auto ? "primary" : "secondary"} onPress={() => setAuto(!auto)}>{t.audit.auto}</Button>
          </div>

          {error && <p role="alert" className="text-sm text-[var(--danger)]">{error}</p>}
          {entries === null && !error && <LoadingView rows={5} />}
          {entries?.length === 0 && <EmptyView title={t.audit.empty} />}
          {entries && entries.length > 0 && (
            <ul className="divide-y divide-[var(--border)] rounded-lg border border-[var(--border)]" data-testid="audit-list">
              {entries.map((e) => (
                <li key={e.id} className="flex flex-col gap-0.5 px-3 py-2 text-sm sm:flex-row sm:items-baseline sm:gap-3" data-testid="audit-entry">
                  <time className="w-36 shrink-0 tabular-nums text-xs text-[var(--muted)]" dateTime={e.at}>{new Date(e.at).toLocaleString("es")}</time>
                  <Chip size="sm" color={LEVEL_COLOR[e.level]} variant="soft" className="shrink-0 self-start">{t.audit.kinds[e.kind]}</Chip>
                  <div className="min-w-0 flex-1">
                    <p className="break-words">
                      {e.service && (
                        <button type="button" className="mr-1 font-mono text-xs text-[var(--accent)] underline" onClick={() => setService(e.service!)}>{e.service}</button>
                      )}
                      {entryTitle(e)}
                    </p>
                    {(e.actor || e.detail?.length) && (
                      <p className="text-xs text-[var(--muted)]">
                        {e.actor && fmt(t.audit.by, { actor: e.actor })}{e.actor && e.ip ? ` · ${e.ip}` : ""}
                        {e.detail?.length ? `${e.actor ? " · " : ""}${fmt(t.audit.changed, { fields: e.detail.join(", ") })}` : ""}
                      </p>
                    )}
                  </div>
                </li>
              ))}
            </ul>
          )}
          {more && <Button variant="secondary" className="self-center" onPress={() => void loadMore()}>{t.audit.loadMore}</Button>}
        </>
      )}
    </div>
  );
}
