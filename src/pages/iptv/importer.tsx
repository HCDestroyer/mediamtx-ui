import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { Alert, Button, Card, Chip, Label, SearchField, Spinner, TextArea, TextField, toast, useOverlayState } from "@heroui/react";
import { Upload } from "lucide-react";
import { reviewChoice, takenServices, type ArgosOutbox, type ArgosSync, type IptvApi, type IptvImportReport, type IptvReviewStream } from "../../core/agent/iptv";
import { fmt } from "../../i18n/es";
import { ServicePick } from "./devices";
import { Confirm, Danger, T, errorText, type Catalog, when } from "./shared";

export const REVIEW_PAGE = 40;

export type ReviewFilter = "all" | "none" | "similar";

export function ImportSection({ api, catalog, isAdmin, onChange }: { api: IptvApi; catalog: Catalog; isAdmin: boolean; onChange: () => void }) {
  const [data, setData] = useState("");
  const [fileName, setFileName] = useState("");
  const [reading, setReading] = useState(false);
  const [report, setReport] = useState<IptvImportReport | null>(null);
  const [map, setMap] = useState<Record<string, string>>({});
  const [busy, setBusy] = useState<"" | "simulate" | "run">("");
  const [error, setError] = useState("");
  const [query, setQuery] = useState("");
  const [filter, setFilter] = useState<ReviewFilter>("all");
  const [shown, setShown] = useState(REVIEW_PAGE);
  const [changed, setChanged] = useState(false);
  const input = useRef<HTMLInputElement>(null);
  const confirmState = useOverlayState();

  const onFile = async (file?: File) => {
    if (!file) return;
    if (file.size > 200 * 1024 * 1024) {
      setError(T.imp.tooBig);
      return;
    }
    setError("");
    setReport(null);
    setMap({});
    setReading(true);
    setFileName(fmt(T.imp.file, { name: file.name, size: `${(file.size / 1024 / 1024).toFixed(1)} MB` }));
    try {
      setData(await file.text());
    } catch {
      setError(T.imp.readFailed);
      setFileName("");
    } finally {
      setReading(false);
    }
  };

  const run = async (dryRun: boolean) => {
    setBusy(dryRun ? "simulate" : "run");
    setError("");
    try {
      const rep = await api.importLines(data, dryRun, map);
      setReport(rep);
      setChanged(false);
      if (!dryRun) {
        toast.success(T.imp.done);
        setMap({});
        onChange();
      }
    } catch (e) {
      setError(errorText(e));
    } finally {
      setBusy("");
    }
  };

  const rows = useMemo((): IptvReviewStream[] => report ? (report.review ?? report.unmatched.map((u) => ({ id: u.id, name: u.name }))) : [], [report]);
  const taken = useMemo(() => takenServices(rows, report?.matches ?? {}, map), [rows, report, map]);
  const nameOf = useMemo(() => new Map(catalog.channels.map((c) => [c.serviceId, c.name])), [catalog.channels]);
  const without = rows.filter((r) => { const c = reviewChoice(r, map); return !c || c === "-"; }).length;
  const similar = rows.filter((r) => r.why === "similar").length;
  const q = query.trim().toLowerCase();
  const visible = rows.filter((r) => {
    const c = reviewChoice(r, map);
    if (filter === "none" && c && c !== "-") return false;
    if (filter === "similar" && r.why !== "similar") return false;
    return !q || r.name.toLowerCase().includes(q) || (nameOf.get(c) ?? "").toLowerCase().includes(q) || r.id === q;
  });
  const choose = (id: string, v: string) => { setMap((m) => ({ ...m, [id]: v })); setChanged(true); };

  return (
    <div className="flex max-w-3xl flex-col gap-4">
      <div>
        <h2 className="text-lg font-semibold">{T.imp.title}</h2>
        <p className="text-sm text-[var(--muted)]">{T.imp.help}</p>
        <p className="mt-1 text-xs text-[var(--muted)]">{T.imp.csvHelp}</p>
      </div>
      {error ? <Danger>{error}</Danger> : null}
      <div className="flex flex-wrap items-center gap-2">
        {/* native: hidden file picker opened from a HeroUI Button; HeroUI has no file trigger */}
        <input ref={input} type="file" accept=".sql,.csv,.txt,text/plain,text/csv" className="hidden" data-testid="iptv-import-file" onChange={(e) => void onFile(e.target.files?.[0])} />
        <Button variant="secondary" onPress={() => input.current?.click()} isDisabled={!isAdmin || reading || busy !== ""} isPending={reading}><Upload size={14} aria-hidden /> {T.imp.pick}</Button>
        {fileName ? <span className="min-w-0 break-words text-sm text-[var(--muted)]">{reading ? T.imp.reading : fileName}</span> : null}
      </div>
      <TextField value={fileName ? "" : data} onChange={(v) => { setData(v); setFileName(""); setReport(null); setMap({}); }} isDisabled={!isAdmin || Boolean(fileName) || busy !== ""}>
        <Label>{T.imp.paste}</Label>
        <TextArea rows={5} spellCheck={false} className="font-mono text-xs" data-testid="iptv-import-text" />
      </TextField>
      <div className="flex flex-wrap gap-2">
        <Button variant="secondary" isPending={busy === "simulate"} isDisabled={!isAdmin || !data.trim() || reading || busy !== ""} onPress={() => void run(true)}>{changed ? T.imp.simulateAgain : T.imp.simulate}</Button>
        <Button variant="primary" isPending={busy === "run"} isDisabled={!isAdmin || !report?.dryRun || busy !== ""} onPress={confirmState.open}>{T.imp.run}</Button>
      </div>
      {busy ? (
        <div className="flex items-center gap-3 rounded-xl border border-[var(--border)] px-4 py-3 text-sm" role="status" data-testid="iptv-import-busy">
          <Spinner size="sm" />
          <span>{busy === "run" ? T.imp.running : T.imp.simulating}</span>
        </div>
      ) : null}

      {report ? (
        <Card data-testid="iptv-import-report" className={busy ? "opacity-60" : undefined}>
          <Card.Header><Card.Title>{T.imp.report}</Card.Title></Card.Header>
          <Card.Content className="flex flex-col gap-3">
            <p className="text-sm">{report.dryRun ? T.imp.dryRun : T.imp.done}</p>
            <div className="flex flex-wrap gap-2">
              <Chip variant="soft" color="success">{fmt(T.imp.lines, { n: report.lines })}</Chip>
              {report.linesSkipped ? <Chip variant="soft" color="warning">{fmt(T.imp.skipped, { n: report.linesSkipped })}</Chip> : null}
              <Chip variant="soft">{report.bouquets} {T.tabs.bouquets.toLowerCase()}</Chip>
              <Chip variant="soft">{report.categories} {T.tabs.categories.toLowerCase()}</Chip>
              <Chip variant="soft">{fmt(T.imp.matched, { n: report.channelsMatched })}</Chip>
              {similar ? <Chip variant="soft" color="accent">{fmt(T.imp.similarCount, { n: similar })}</Chip> : null}
              {without ? <Chip variant="soft" color="warning">{fmt(T.imp.withoutCount, { n: without })}</Chip> : null}
            </div>
            {report.resellers?.length ? (
              <div className="flex flex-col gap-1" data-testid="iptv-import-resellers">
                <p className="text-sm font-medium">{fmt(T.imp.resellers, { n: report.resellers.length })}</p>
                <p className="text-xs text-[var(--muted)]">{T.imp.resellersHelp}</p>
                <ul className="flex flex-col gap-0.5 text-sm">
                  {report.resellers.map((r) => (
                    <li key={r.username} className="break-words">{fmt(r.exists ? T.imp.resellerExists : T.imp.resellerRow, { user: r.username, lines: r.lines, credits: r.credits })}</li>
                  ))}
                </ul>
              </div>
            ) : null}
            {rows.length > 0 && report.dryRun ? (
              <div className="flex flex-col gap-2" data-testid="iptv-import-review">
                <p className="text-sm font-medium">{fmt(T.imp.review, { n: rows.length })}</p>
                <p className="text-xs text-[var(--muted)]">{T.imp.reviewHelp}</p>
                <div className="flex flex-wrap items-center gap-2">
                  <SearchField value={query} onChange={(v) => { setQuery(v); setShown(REVIEW_PAGE); }} aria-label={T.imp.reviewSearch} className="min-w-0 flex-1 basis-48">
                    <SearchField.Group>
                      <SearchField.SearchIcon />
                      <SearchField.Input placeholder={T.imp.reviewSearch} />
                      <SearchField.ClearButton />
                    </SearchField.Group>
                  </SearchField>
                  <div className="flex flex-wrap gap-1" role="group" aria-label={T.imp.reviewFilter}>
                    {(["all", "none", "similar"] as const).map((f) => (
                      <Button key={f} size="sm" variant={filter === f ? "primary" : "ghost"} onPress={() => { setFilter(f); setShown(REVIEW_PAGE); }}>
                        {f === "all" ? T.imp.filterAll : f === "none" ? T.imp.filterNone : T.imp.filterSimilar}
                      </Button>
                    ))}
                  </div>
                </div>
                {visible.length === 0 ? <p className="text-sm text-[var(--muted)]">{T.form.searchNone}</p> : (
                  <ul className="flex flex-col divide-y divide-[var(--border)]">
                    {visible.slice(0, shown).map((r) => {
                      const c = reviewChoice(r, map);
                      return (
                        <li key={r.id} className="grid gap-2 py-2 text-sm sm:grid-cols-[minmax(0,1fr)_16rem] sm:items-center">
                          <div className="flex min-w-0 flex-wrap items-center gap-x-2 gap-y-1">
                            <span className="font-mono text-xs text-[var(--muted)]">{r.id}</span>
                            <span className="min-w-0 break-words">{r.name}</span>
                            {r.why === "similar" && map[r.id] === undefined ? <Chip size="sm" variant="soft" color="accent">{fmt(T.imp.similar, { n: r.score ?? 0 })}</Chip> : null}
                            {!c || c === "-" ? <Chip size="sm" variant="soft" color="warning">{c === "-" ? T.imp.leftOut : T.imp.noService}</Chip> : null}
                          </div>
                          <ServicePick value={c} channels={catalog.channels} taken={taken} disabled={!isAdmin || busy !== ""}
                            label={fmt(T.imp.pickFor, { name: r.name })} onChange={(v) => choose(r.id, v)} />
                        </li>
                      );
                    })}
                  </ul>
                )}
                {visible.length > shown ? (
                  <Button size="sm" variant="secondary" className="self-start" onPress={() => setShown(shown + REVIEW_PAGE)}>
                    {fmt(T.imp.more, { n: Math.min(REVIEW_PAGE, visible.length - shown), left: visible.length - shown })}
                  </Button>
                ) : null}
                {changed ? <p className="text-xs text-[var(--muted)]">{T.imp.changedHelp}</p> : null}
              </div>
            ) : null}
            {report.errors.length > 0 ? (
              <details>
                <summary className="cursor-pointer text-sm">{T.imp.errors} ({report.errors.length})</summary>
                <ul className="mt-1 max-h-48 overflow-y-auto break-words font-mono text-xs text-[var(--muted)]">{report.errors.map((e, i) => <li key={i}>{e}</li>)}</ul>
              </details>
            ) : null}
          </Card.Content>
        </Card>
      ) : null}

      <Confirm state={confirmState} danger={false} title={T.imp.confirmTitle} action={T.imp.run}
        body={fmt(T.imp.confirmBody, { lines: report?.lines ?? 0, bouquets: report?.bouquets ?? 0, categories: report?.categories ?? 0 })}
        onConfirm={() => run(false)} />
    </div>
  );
}

// ---------------------------------------------------------------------------------------------------------------
// Settings

/** The reconciliation with Argos: the last sweep, what it found, and a button to sweep now. */
export function ArgosSyncCard({ api, connected }: { api: IptvApi; connected: boolean }) {
  const [v, setV] = useState<ArgosSync | null>(null);
  const [pending, setPending] = useState(false);
  useEffect(() => {
    void api.argosSync().then(setV, () => setV(null));
  }, [api]);
  const list = (title: string, items: string[], help?: string) => items.length ? (
    <div className="flex flex-col gap-1">
      <span className="text-sm font-medium">{fmt(title, { n: items.length })}</span>
      {help ? <span className="text-xs text-[var(--muted)]">{help}</span> : null}
      <ul className="max-h-32 overflow-y-auto font-mono text-xs">{items.map((s) => <li key={s}>{s}</li>)}</ul>
    </div>
  ) : null;
  return (
    <Card data-testid="iptv-sync">
      <Card.Header>
        <Card.Title>{T.set.syncTitle}</Card.Title>
        <Card.Description>{T.set.syncHelp}</Card.Description>
      </Card.Header>
      <Card.Content className="flex flex-col gap-3">
        {!connected ? <Alert status="warning"><Alert.Indicator /><Alert.Content><Alert.Description>{T.set.outNotConnected}</Alert.Description></Alert.Content></Alert> : null}
        <div className="flex flex-wrap items-center gap-2">
          <span className="text-sm">
            {v?.started ? fmt(T.set.syncLast, { when: when(v.started), read: v.read, applied: v.applied }) + (v.full ? ` · ${T.set.syncFull}` : "") : T.set.syncNever}
          </span>
          <Button size="sm" variant="secondary" className="ml-auto" isPending={pending} isDisabled={!connected} onPress={async () => {
            setPending(true);
            try {
              const r = await api.syncArgosNow();
              setV(r);
              if (r.error) toast.danger(r.error);
              else toast.success(fmt(T.set.syncDone, { applied: r.applied }));
            } catch (e) {
              toast.danger(errorText(e));
            } finally {
              setPending(false);
            }
          }}>{T.set.syncNow}</Button>
        </div>
        {v?.error ? <Danger>{v.error}</Danger> : null}
        {v ? (
          <>
            {list(T.set.syncUnknown, v.unknown ?? [], T.set.syncUnknownHelp)}
            {list(T.set.syncMissing, v.missing ?? [], T.set.syncMissingHelp)}
            {list(T.set.syncProblems, v.problems ?? [])}
          </>
        ) : null}
      </Card.Content>
    </Card>
  );
}

/** The notices to Argos: what is queued, what Argos refused, and a way to send those again. */
export function ArgosOutboxCard({ api, connected }: { api: IptvApi; connected: boolean }) {
  const [v, setV] = useState<ArgosOutbox | null>(null);
  const load = useCallback(async () => {
    try {
      setV(await api.argosOutbox());
    } catch {
      setV(null);
    }
  }, [api]);
  useEffect(() => {
    void load();
    const timer = window.setInterval(() => void load(), 15_000);
    return () => window.clearInterval(timer);
  }, [load]);
  return (
    <Card data-testid="iptv-outbox">
      <Card.Header>
        <Card.Title>{T.set.outTitle}</Card.Title>
        <Card.Description>{T.set.outHelp}</Card.Description>
      </Card.Header>
      <Card.Content className="flex flex-col gap-3">
        {!connected ? <Alert status="warning"><Alert.Indicator /><Alert.Content><Alert.Description>{T.set.outNotConnected}</Alert.Description></Alert.Content></Alert> : null}
        {v ? (
          <>
            <div className="flex flex-wrap items-center gap-2">
              <Chip variant="soft">{fmt(T.set.outPending, { n: v.pending })}</Chip>
              <Chip variant="soft" color={v.failed ? "danger" : "default"}>{fmt(T.set.outFailed, { n: v.failed })}</Chip>
              <Chip variant="soft" color="success">{fmt(T.set.outSent, { n: v.sentDay })}</Chip>
              {v.failed ? (
                <Button size="sm" variant="secondary" className="ml-auto" onPress={async () => {
                  try {
                    const r = await api.retryArgosOutbox();
                    toast.success(fmt(T.set.outRetried, { n: r.retried }));
                    void load();
                  } catch (e) {
                    toast.danger(errorText(e));
                  }
                }}>{T.set.outRetry}</Button>
              ) : null}
            </div>
            {v.items.length === 0 ? <p className="text-sm text-[var(--muted)]">{T.set.outEmpty}</p> : (
              <ul className="max-h-60 overflow-y-auto text-sm">
                {v.items.map((n) => (
                  <li key={n.id} className="flex flex-col border-b border-[var(--border)] py-1 last:border-0">
                    <span className="flex flex-wrap items-center gap-2">
                      <span className="min-w-0 flex-1 truncate">{n.what}</span>
                      <span className={`text-xs ${n.failed ? "text-[var(--danger)]" : "text-[var(--muted)]"}`}>
                        {n.failed ? T.set.outRefused : n.doneAt ? fmt(T.set.outDone, { when: when(n.doneAt) }) : fmt(T.set.outNext, { when: when(n.nextAt) })}
                      </span>
                    </span>
                    {n.lastError && !n.doneAt ? <span className="text-xs text-[var(--muted)]">{n.lastError}</span> : null}
                  </li>
                ))}
              </ul>
            )}
          </>
        ) : null}
      </Card.Content>
    </Card>
  );
}
