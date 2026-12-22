import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { InputPidsButton } from "../components/InputPidsOverlay";
import { AlertDialog, Alert, Button, Checkbox, Chip, EmptyState, Input, TextField, toast, useOverlayState } from "@heroui/react";
import { ArrowRight, ChevronDown, ChevronRight, Eye, FileUp, History, Pencil, Play, Plus, Search, Square, Trash2, Waypoints } from "lucide-react";
import { AgentError, MIXED_CONTENT, type AgentClient } from "../core/agent/api";
import { hasProblem, matches, type Filter } from "../core/agent/servicesView";
import type { AgentMapEntry, AgentView, MapState } from "../core/agent/types";
import { AstraImportOverlay } from "../components/AstraImportOverlay";
import { ServiceEditor } from "../components/ServiceEditor";
import { ServicePreview } from "../components/ServicePreview";
import { useActiveAgent } from "../hooks/useAgentClient";
import { fmt, t } from "../i18n/es";
import { LoadingView } from "../components/StateViews";
import { RowMenu } from "../components/RowMenu";
import { hrefFor } from "../router";
import { usePrefs } from "../store/prefs";

type Problem = "unreachable" | "mixed" | "unauthorized" | "limited" | null;

function problemOf(error: unknown): Problem {
  if (!(error instanceof AgentError)) return "unreachable";
  if (error.status === 401 || error.status === 403) return "unauthorized";
  if (error.status === 429) return "limited";
  if (error.status === MIXED_CONTENT) return "mixed";
  return "unreachable";
}

function failureText(error: unknown): string | undefined {
  return error instanceof AgentError ? (error.detail ?? undefined) : undefined;
}

/** Numbered services first by number, the rest by name. */
function byNumber(list: AgentView[]): AgentView[] {
  return [...list].sort((a, b) => {
    const x = a.service.number ?? 0;
    const y = b.service.number ?? 0;
    if ((x > 0) !== (y > 0)) return x > 0 ? -1 : 1;
    return x - y || a.service.name.localeCompare(b.service.name);
  });
}

function duration(seconds: number): string {
  const h = Math.floor(seconds / 3600);
  const m = Math.floor((seconds % 3600) / 60);
  return h > 0 ? `${h} h ${m} min` : m > 0 ? `${m} min` : `${seconds} s`;
}

const STATE_COLOR: Record<MapState, "success" | "warning" | "danger"> = { ok: "success", fallback: "warning", missing: "danger" };
const STATE_LABEL: Record<MapState, string> = { ok: t.services.stateOk, fallback: t.services.stateFallback, missing: t.services.stateMissing };
const KIND_LABEL: Record<string, string> = { video: t.services.video, audio: t.services.audio, subtitle: t.services.subtitles, data: t.services.data };

export default function ServicesPage() {
  const { server, agent, client } = useActiveAgent();
  if (!server) {
    return (
      <Shell>
        <EmptyState className="py-16 text-center text-sm text-[var(--muted)]">{t.services.noServer}</EmptyState>
      </Shell>
    );
  }
  if (!agent || !client) {
    return (
      <Shell>
        <EmptyState className="flex flex-col items-center gap-2 py-16 text-center">
          <Waypoints size={32} aria-hidden className="text-[var(--muted)]" />
          <p className="font-semibold">{t.services.noAgentTitle}</p>
          <p className="max-w-sm text-sm text-[var(--muted)]">{t.services.noAgentBody}</p>
          <a href={hrefFor({ name: "servers" })} className="text-sm font-medium text-[var(--accent)] underline">
            {t.services.noAgentAction}
          </a>
        </EmptyState>
      </Shell>
    );
  }
  return <ServicesList key={server.id} client={client} />;
}

function Shell({ children, action }: { children: React.ReactNode; action?: React.ReactNode }) {
  return (
    <div className="flex flex-col gap-5">
      <div className="flex flex-wrap items-start gap-3">
        <div className="min-w-[14rem] flex-1">
          <h1 className="page-title">{t.services.title}</h1>
          <p className="text-sm text-[var(--muted)]">{t.services.subtitle}</p>
        </div>
        {action}
      </div>
      {children}
    </div>
  );
}

function ServicesList({ client }: { client: AgentClient }) {
  const pollIntervalMs = usePrefs((s) => s.pollIntervalMs);
  const [views, setViews] = useState<AgentView[] | null>(null);
  const [problem, setProblem] = useState<Problem>(null);
  const [editing, setEditing] = useState<AgentView | null>(null);
  const [deleting, setDeleting] = useState<AgentView | null>(null);
  const editor = useOverlayState();
  const confirm = useOverlayState();
  const astra = useOverlayState();
  const bulkConfirm = useOverlayState();
  const previewOverlay = useOverlayState();
  const [previewing, setPreviewing] = useState<AgentView | null>(null);
  const alive = useRef(true);
  const [filter, setFilter] = useState<Filter>("all");
  const [query, setQuery] = useState("");
  const [open, setOpen] = useState<Set<string>>(new Set());
  const [selected, setSelected] = useState<Set<string>>(new Set());

  const refresh = useCallback(async () => {
    try {
      const list = await client.list();
      if (!alive.current) return;
      setViews(byNumber(list));
      setProblem(null);
    } catch (error) {
      if (alive.current) setProblem(problemOf(error));
    }
  }, [client]);

  useEffect(() => {
    alive.current = true;
    void refresh();
    const id = setInterval(() => void refresh(), pollIntervalMs);
    return () => {
      alive.current = false;
      clearInterval(id);
    };
  }, [refresh, pollIntervalMs]);

  const act = async (work: () => Promise<unknown>, success?: string) => {
    try {
      await work();
      if (success) toast.success(success);
      await refresh();
    } catch (error) {
      toast.danger(t.services.failed, { description: failureText(error) });
    }
  };

  const shown = useMemo(() => (views ?? []).filter((v) => matches(v, filter, query)), [views, filter, query]);
  const counts = useMemo(() => {
    const list = views ?? [];
    return {
      all: list.length,
      running: list.filter((v) => v.status.state === "running").length,
      stopped: list.filter((v) => v.status.state !== "running").length,
      problems: list.filter(hasProblem).length,
    };
  }, [views]);

  /** Starts or stops every selected service, a few at a time so 100 of them do not flood the agent. */
  const bulk = async (on: boolean) => {
    const ids = [...selected].filter((id) => {
      const v = views?.find((x) => x.service.id === id);
      return v && (v.status.state === "running") !== on;
    });
    let failed = 0;
    for (let i = 0; i < ids.length; i += 4) {
      const results = await Promise.allSettled(ids.slice(i, i + 4).map((id) => client.setEnabled(id, on)));
      failed += results.filter((r) => r.status === "rejected").length;
    }
    if (failed) toast.danger(t.services.failed, { description: fmt(t.services.bulkFailed, { n: failed }) });
    else toast.success(fmt(on ? t.services.bulkStarted : t.services.bulkStopped, { n: ids.length }));
    setSelected(new Set());
    await refresh();
  };

  /** Deletes every selected service, a few at a time. */
  const bulkDelete = async () => {
    const ids = [...selected];
    let failed = 0;
    for (let i = 0; i < ids.length; i += 4) {
      const results = await Promise.allSettled(ids.slice(i, i + 4).map((id) => client.remove(id)));
      failed += results.filter((r) => r.status === "rejected").length;
    }
    if (failed) toast.danger(t.services.failed, { description: fmt(t.services.bulkFailed, { n: failed }) });
    else toast.success(fmt(t.services.bulkDeleted, { n: ids.length }));
    setSelected(new Set());
    await refresh();
  };

  const openEditor = (view: AgentView | null) => {
    setEditing(view);
    editor.open();
  };

  return (
    <Shell
      action={
        <div className="flex gap-2">
          <Button variant="secondary" onPress={astra.open} isDisabled={views === null}>
            <FileUp size={16} aria-hidden />
            {t.astraImport.button}
          </Button>
          <Button variant="primary" onPress={() => openEditor(null)} isDisabled={views === null}>
            <Plus size={16} aria-hidden />
            {t.services.add}
          </Button>
        </div>
      }
    >
      {problem ? (
        <Alert status="warning">
          <Alert.Content>
            <Alert.Description>{problem === "mixed" ? t.services.mixed : problem === "unauthorized" ? t.services.unauthorized : problem === "limited" ? t.services.limited : t.services.unreachable}</Alert.Description>
          </Alert.Content>
        </Alert>
      ) : null}

      {views === null ? (
        problem ? null : (
          <LoadingView rows={4} />
        )
      ) : views.length === 0 ? (
        <EmptyState className="flex flex-col items-center gap-2 py-16 text-center">
          <Waypoints size={32} aria-hidden className="text-[var(--muted)]" />
          <p className="font-semibold">{t.services.emptyTitle}</p>
          <p className="max-w-sm text-sm text-[var(--muted)]">{t.services.emptyBody}</p>
        </EmptyState>
      ) : (
        <>
          <Toolbar
            filter={filter}
            onFilter={setFilter}
            query={query}
            onQuery={setQuery}
            counts={counts}
            shown={shown.length}
            total={views.length}
            selected={selected.size}
            onAll={() => setSelected(selected.size === shown.length ? new Set() : new Set(shown.map((v) => v.service.id)))}
            onBulk={(on) => void bulk(on)}
            onBulkDelete={bulkConfirm.open}
            onClearSelection={() => setSelected(new Set())}
          />
          {shown.length === 0 ? (
            <p className="py-10 text-center text-sm text-[var(--muted)]">{t.services.noMatches}</p>
          ) : (
            <ul className="flex flex-col divide-y divide-[var(--border)] rounded-lg border border-[var(--border)]" data-testid="service-list">
              {shown.map((view) => (
                <ServiceRow
                  key={view.service.id}
                  view={view}
                  open={open.has(view.service.id)}
                  selected={selected.has(view.service.id)}
                  onOpen={() => setOpen(toggled(open, view.service.id))}
                  onSelect={() => setSelected(toggled(selected, view.service.id))}
                  onToggle={() => void act(() => client.setEnabled(view.service.id, view.status.state !== "running"))}
                  onSwitch={(input) => {
                    void act(() => client.switchInput(view.service.id, input), t.services.switched);
                    const lacking = view.status.inputs[input]?.compat;
                    if (lacking && (lacking.state === "missing" || lacking.state === "empty")) {
                      toast.warning(fmt(t.services.compat.warnSwitch, { n: input + 1, list: missingText(lacking) }));
                    }
                  }}
                  onRelease={() => void act(() => client.releaseInput(view.service.id), t.services.released)}
                  onEdit={() => openEditor(view)}
                  onPreview={() => {
                    setPreviewing(view);
                    previewOverlay.open();
                  }}
                  onDelete={() => {
                    setDeleting(view);
                    confirm.open();
                  }}
                />
              ))}
            </ul>
          )}
        </>
      )}

      <ServicePreview state={previewOverlay} view={previewing ?? undefined} />

      <AstraImportOverlay
        state={astra}
        client={client}
        onImported={(created) => {
          toast.success(fmt(t.astraImport.done, { n: created }));
          void refresh();
        }}
      />

      <ServiceEditor
        state={editor}
        service={editing?.service}
        program={editing ? views?.find((v) => v.service.id === editing.service.id)?.status.inputs[0]?.program : undefined}
        status={editing ? ((views ?? []).find((v) => v.service.id === editing.service.id) ?? editing).status : undefined}
        takenNumbers={Object.fromEntries((views ?? []).filter((v) => v.service.number && v.service.id !== editing?.service.id).map((v) => [v.service.number as number, v.service.name]))}
        onSave={async (service) => {
          if (editing) await client.update({ ...service, id: editing.service.id });
          else await client.create(service);
          toast.success(t.services.saved);
          await refresh();
        }}
      />

      <AlertDialog isOpen={confirm.isOpen} onOpenChange={confirm.setOpen}>
        <AlertDialog.Backdrop>
          <AlertDialog.Container>
            <AlertDialog.Dialog>
              <AlertDialog.Header>
                <AlertDialog.Heading>{t.services.deleteTitle}</AlertDialog.Heading>
              </AlertDialog.Header>
              <AlertDialog.Body>
                <p>{fmt(t.services.deleteBody, { name: deleting?.service.name ?? "" })}</p>
              </AlertDialog.Body>
              <AlertDialog.Footer>
                <Button variant="tertiary" onPress={confirm.close}>
                  {t.services.cancel}
                </Button>
                <Button
                  variant="danger"
                  onPress={() => {
                    const target = deleting;
                    confirm.close();
                    if (target) void act(() => client.remove(target.service.id), t.services.deleted);
                  }}
                >
                  {t.services.confirmDelete}
                </Button>
              </AlertDialog.Footer>
            </AlertDialog.Dialog>
          </AlertDialog.Container>
        </AlertDialog.Backdrop>
      </AlertDialog>
      <AlertDialog isOpen={bulkConfirm.isOpen} onOpenChange={bulkConfirm.setOpen}>
        <AlertDialog.Backdrop>
          <AlertDialog.Container>
            <AlertDialog.Dialog>
              <AlertDialog.Header>
                <AlertDialog.Heading>{fmt(t.services.bulkDeleteTitle, { n: selected.size })}</AlertDialog.Heading>
              </AlertDialog.Header>
              <AlertDialog.Body>
                <p>{t.services.bulkDeleteBody}</p>
              </AlertDialog.Body>
              <AlertDialog.Footer>
                <Button variant="tertiary" onPress={bulkConfirm.close}>
                  {t.services.cancel}
                </Button>
                <Button
                  variant="danger"
                  onPress={() => {
                    bulkConfirm.close();
                    void bulkDelete();
                  }}
                >
                  {t.services.confirmDelete}
                </Button>
              </AlertDialog.Footer>
            </AlertDialog.Dialog>
          </AlertDialog.Container>
        </AlertDialog.Backdrop>
      </AlertDialog>
    </Shell>
  );
}

function toggled(set: Set<string>, id: string): Set<string> {
  const next = new Set(set);
  if (!next.delete(id)) next.add(id);
  return next;
}

const FILTERS: Filter[] = ["all", "running", "stopped", "problems"];

interface ToolbarProps {
  filter: Filter;
  onFilter: (f: Filter) => void;
  query: string;
  onQuery: (q: string) => void;
  counts: Record<Filter, number>;
  shown: number;
  total: number;
  selected: number;
  onAll: () => void;
  onBulk: (on: boolean) => void;
  onBulkDelete: () => void;
  onClearSelection: () => void;
}

function Toolbar({ filter, onFilter, query, onQuery, counts, shown, total, selected, onAll, onBulk, onBulkDelete, onClearSelection }: ToolbarProps) {
  return (
    <div className="sticky top-sticky z-20 -mx-4 flex flex-col gap-2 border-b border-[var(--border)] bg-[var(--background)] px-4 pb-2 pt-3 lg:-mx-6 lg:px-6">
      <div className="flex flex-wrap items-center gap-2">
        <TextField className="min-w-52 flex-1" aria-label={t.services.search}>
          <div className="relative">
            <Search size={14} aria-hidden className="pointer-events-none absolute left-2.5 top-1/2 -translate-y-1/2 text-[var(--muted)]" />
            <Input value={query} onChange={(e) => onQuery(e.target.value)} placeholder={t.services.searchPlaceholder} aria-label={t.services.search} className="w-full pl-8" />
          </div>
        </TextField>
        <div className="flex flex-wrap gap-1" role="group" aria-label={t.services.filters}>
          {FILTERS.map((f) => (
            <Button key={f} size="sm" variant={filter === f ? "primary" : "secondary"} onPress={() => onFilter(f)} data-testid={`filter-${f}`}>
              {t.services.filter[f]} <span className="tabular-nums opacity-70">{counts[f]}</span>
            </Button>
          ))}
        </div>
      </div>
      <div className="flex flex-wrap items-center gap-2 text-xs text-[var(--muted)]">
        <Checkbox isSelected={shown > 0 && selected === shown} onChange={onAll} aria-label={t.services.selectAll}>
          <Checkbox.Content className="flex items-center gap-1.5 text-xs font-normal text-[var(--muted)]">
            <Checkbox.Control><Checkbox.Indicator /></Checkbox.Control>
            {selected > 0 ? fmt(t.services.selected, { n: selected }) : fmt(t.services.showing, { shown, total })}
          </Checkbox.Content>
        </Checkbox>
        {selected > 0 && (
          <>
            <Button size="sm" variant="secondary" onPress={() => onBulk(true)}>
              <Play size={14} aria-hidden /> {t.services.start}
            </Button>
            <Button size="sm" variant="secondary" onPress={() => onBulk(false)}>
              <Square size={14} aria-hidden /> {t.services.stop}
            </Button>
            <Button size="sm" variant="danger-soft" onPress={onBulkDelete}>
              <Trash2 size={14} aria-hidden /> {t.services.delete}
            </Button>
            <Button size="sm" variant="ghost" onPress={onClearSelection}>
              {t.services.clearSelection}
            </Button>
          </>
        )}
      </div>
      <div aria-hidden className="hidden items-center gap-2 border border-transparent px-2 text-[11px] font-semibold uppercase tracking-wider text-[var(--muted)] sm:flex">
        <span className="w-4 shrink-0" />
        <span className="w-4 shrink-0" />
        <span className="w-12 shrink-0 text-right">{t.services.cols.number}</span>
        <span className="w-2.5 shrink-0" />
        <span className="min-w-24 flex-1">{t.services.cols.name}</span>
        <span className="hidden w-44 shrink-0 xl:block">{t.services.cols.input}</span>
        <span className="w-20 shrink-0 text-right">{t.services.cols.rate}</span>
        <span className="hidden w-14 shrink-0 text-right lg:block">{t.services.cols.outputs}</span>
        <span className="hidden w-14 shrink-0 text-right lg:block">{t.services.cols.loss}</span>
        <span className="w-40 shrink-0" />
      </div>
    </div>
  );
}

interface ServiceRowProps {
  view: AgentView;
  open: boolean;
  selected: boolean;
  onOpen: () => void;
  onSelect: () => void;
  onToggle: () => void;
  onSwitch: (input: number) => void;
  onRelease: () => void;
  onEdit: () => void;
  onPreview: () => void;
  onDelete: () => void;
}

function ServiceRow({ view, open, selected, onOpen, onSelect, onToggle, onSwitch, onRelease, onEdit, onPreview, onDelete }: ServiceRowProps) {
  const { service, status } = view;
  const running = status.state === "running";
  const problem = hasProblem(view);
  const active = status.inputs.find((i) => i.active);
  const down = status.outputs.filter((o) => !o.up).length;
  const worstLoss = Math.max(0, ...[...status.inputs, ...status.outputs].map((x) => x.link?.lossPct ?? 0));
  const dot = !running ? (service.enabled ? "bg-[var(--danger)]" : "bg-[var(--muted)]") : problem ? "bg-[var(--warning)]" : "bg-[var(--success)]";
  return (
    // content-visibility keeps a list of hundreds of rows cheap: the browser skips layout of the ones off screen.
    <li data-testid={`service-${service.id}`} className="[content-visibility:auto] [contain-intrinsic-size:auto_44px]">
      <div className="flex items-center gap-2 px-2 py-1.5 text-sm hover:bg-[var(--surface-secondary)]">
        <Checkbox isSelected={selected} onChange={onSelect} aria-label={fmt(t.services.select, { name: service.name })} className="shrink-0">
          <Checkbox.Content><Checkbox.Control><Checkbox.Indicator /></Checkbox.Control></Checkbox.Content>
        </Checkbox>
        <Button onPress={onOpen} aria-expanded={open} aria-label={fmt(t.services.details, { name: service.name })} className="plain shrink-0 text-[var(--muted)]">
          {open ? <ChevronDown size={16} aria-hidden /> : <ChevronRight size={16} aria-hidden />}
        </Button>
        <span className="w-8 shrink-0 text-right font-mono text-xs text-[var(--muted)] sm:w-12" data-testid="channel-number">{service.number ?? ""}</span>
        <span className={`size-2.5 shrink-0 rounded-full ${dot}`} role="img" aria-label={running ? (problem ? t.services.withProblem : t.services.running) : t.services.stopped} />
        <Button onPress={onOpen} className="plain min-w-24 flex-1 truncate text-left font-medium">
          {service.name}
        </Button>
        <span className="hidden w-44 shrink-0 truncate font-mono text-xs text-[var(--muted)] xl:block" title={active?.url}>
          {running ? (status.slate?.active ? <Chip size="sm" variant="soft" color="warning" title={status.slate.reason}>{t.services.slateChip}</Chip> : active ? `${active.index + 1}. ${active.url}` : t.services.noActive) : ""}
        </span>
        <span className="hidden w-20 shrink-0 text-right text-xs tabular-nums sm:block">{running ? fmt(t.services.outKbps, { n: Math.round(status.outKbps) }) : ""}</span>
        <span className="hidden w-14 shrink-0 text-right text-xs tabular-nums lg:block" title={t.services.outputs}>
          {service.outputs.length > 0 ? (down > 0 ? <span className="text-[var(--warning)]">{status.outputs.length - down}/{status.outputs.length}</span> : status.outputs.length) : ""}
        </span>
        <span className="hidden w-14 shrink-0 text-right text-xs tabular-nums lg:block" title={t.services.srtLoss}>
          {worstLoss >= 0.05 ? <span className={worstLoss >= 1 ? "text-[var(--warning)]" : ""}>{worstLoss.toFixed(1)}%</span> : ""}
        </span>
        {/* On a phone the row keeps start/stop in sight and the rest behind "⋯", so the name has room and no icon is cut. */}
        <div className="flex shrink-0 items-center justify-end sm:hidden">
          <Button size="sm" variant="ghost" isIconOnly aria-label={running ? t.services.stop : t.services.start} onPress={onToggle}>
            {running ? <Square size={14} aria-hidden /> : <Play size={14} aria-hidden />}
          </Button>
          <RowMenu label={fmt(t.services.moreFor, { name: service.name })} actions={[
            running && { id: "preview", label: t.services.previewShort, icon: Eye, onAction: onPreview },
            { id: "edit", label: t.services.edit, icon: Pencil, onAction: onEdit },
            { id: "history", label: t.services.historyShort, icon: History, onAction: () => { window.location.hash = `#/audit?service=${encodeURIComponent(service.id)}`; } },
            { id: "delete", label: t.services.delete, icon: Trash2, danger: true, onAction: onDelete },
          ]} />
        </div>
        <div className="hidden w-40 shrink-0 items-center justify-end sm:flex">
          <Button size="sm" variant="ghost" isIconOnly aria-label={running ? t.services.stop : t.services.start} onPress={onToggle}>
            {running ? <Square size={14} aria-hidden /> : <Play size={14} aria-hidden />}
          </Button>
          <Button size="sm" variant="ghost" isIconOnly aria-label={fmt(t.services.preview.open, { name: service.name })} onPress={onPreview} isDisabled={!running}>
            <Eye size={14} aria-hidden />
          </Button>
          <Button size="sm" variant="ghost" isIconOnly aria-label={t.services.edit} onPress={onEdit}>
            <Pencil size={14} aria-hidden />
          </Button>
          <a href={`#/audit?service=${encodeURIComponent(service.id)}`} aria-label={fmt(t.services.history, { name: service.name })} className="grid size-8 place-items-center rounded-lg text-[var(--muted)] hover:text-[var(--foreground)]">
            <History size={14} aria-hidden />
          </a>
          <Button size="sm" variant="ghost" isIconOnly aria-label={t.services.delete} onPress={onDelete}>
            <Trash2 size={14} aria-hidden />
          </Button>
        </div>
      </div>
      {open && <ServiceDetails view={view} onSwitch={onSwitch} onRelease={onRelease} />}
    </li>
  );
}

function DescrambleLine({ d }: { d: NonNullable<AgentView["status"]["inputs"][number]["descramble"]> }) {
  const bad = d.scrambled && (d.keyAgeMs < 0 || d.ecmFailed > 0 && d.keyAgeMs > 60000);
  const text = !d.scrambled
    ? t.softcam.scrambledNo
    : d.keyAgeMs < 0
      ? t.softcam.waitingKey
      : fmt(t.softcam.keyAge, { n: Math.round(d.keyAgeMs / 1000) });
  return (
    <span className={`text-xs ${bad ? "text-[var(--warning)]" : "text-[var(--muted)]"}`} title={d.lastError} data-testid="descramble-line">
      {t.softcam.descrambling}: {text}
      {d.caid ? ` · CAID ${d.caid.toString(16).padStart(4, "0").toUpperCase()}` : ""}
      {d.dropped > 0 ? ` · ${fmt(t.softcam.dropped, { n: d.dropped })}` : ""}
    </span>
  );
}

function LinkLine({ link }: { link: NonNullable<AgentView["status"]["inputs"][number]["link"]> }) {
  return (
    <span className="text-xs text-[var(--muted)]" title={t.services.linkTitle}>
      {fmt(t.services.link, { rtt: link.rttMs.toFixed(0), mbps: link.mbps.toFixed(1), loss: link.lossPct.toFixed(2), peers: link.peers })}
    </span>
  );
}

/** "audio spa (PID 257), video (PID 256)": what an input lacks of the output. */
function missingText(c: NonNullable<AgentView["status"]["inputs"][number]["compat"]>): string {
  return (c.missing ?? []).map((m) => `${m.kind}${m.lang ? ` ${m.lang}` : ""} (PID ${m.outPid})`).join(", ");
}

function slateLine(s: NonNullable<AgentView["status"]["slate"]>): string {
  if (s.error) return fmt(t.services.slateFailed, { error: s.error });
  if (s.active) return fmt(t.services.slateOnAir, { time: duration(Math.max(0, Math.floor(Date.now() / 1000) - (s.since ?? 0))), reason: s.reason ?? "" });
  return s.ready ? fmt(t.services.slateReady, { n: s.afterSec }) : t.services.slateBuilding;
}

function ServiceDetails({ view, onSwitch, onRelease }: { view: AgentView; onSwitch: (input: number) => void; onRelease: () => void }) {
  const { status } = view;
  const running = status.state === "running";
  return (
    <div className="grid gap-4 border-t border-[var(--border)] bg-[var(--surface-secondary)]/40 px-4 py-3 lg:grid-cols-2">
      {running ? (
        <p className="text-xs text-[var(--muted)] lg:col-span-2">
          {fmt(t.services.uptime, { time: duration(status.uptimeSec) })} · {fmt(t.services.outKbps, { n: Math.round(status.outKbps) })}
          {status.viewers ? ` · ${fmt(t.services.viewers, { n: status.viewers })}` : ""}
          {status.cbrAuto ? ` · ${status.cbrKbps ? fmt(t.services.cbrAutoState, { n: status.cbrKbps }) : t.services.cbrAutoMeasuring}` : ""}
          {status.slate ? ` · ${slateLine(status.slate)}` : ""}
          {status.buffer
            ? ` · ${fmt(t.services.bufferState, { fill: (status.buffer.fillMs / 1000).toFixed(1), target: (status.buffer.targetMs / 1000).toFixed(0) })}${status.buffer.underruns ? ` (${fmt(t.services.bufferUnderruns, { n: status.buffer.underruns })})` : ""}`
            : ""}
          {status.pinned ? (
            <>
              {" · "}
              <span title={t.services.pinnedHelp}>{t.services.pinned}</span>{" "}
              <Button size="sm" variant="tertiary" onPress={onRelease}>{t.services.release}</Button>
            </>
          ) : null}
        </p>
      ) : null}

      <Section title={t.services.inputs}>
        {status.inputs.map((input) => {
          const active = running && input.active;
          return (
            <div key={input.index} className="flex flex-wrap items-center gap-2 rounded-lg bg-[var(--surface-secondary)] px-3 py-2 text-sm">
              <span className="min-w-0 flex-1 truncate font-mono text-xs" title={input.url}>
                {input.index + 1}. {input.url}
              </span>
              {/* An event input that has no flow is just waiting for its transmission: neutral, never a fault. */}
              <Chip size="sm" variant="soft" color={active ? "success" : input.up || input.live ? "default" : "danger"}>
                {active ? t.services.active : input.up ? t.services.standby : input.live ? t.services.live.waitingSignal : t.services.down}
              </Chip>
              {running && input.up ? <span className="text-xs text-[var(--muted)]">{Math.round(input.kbps)} kb/s</span> : null}
              {input.quality?.state === "degraded" ? (
                <Chip size="sm" variant="soft" color="warning" title={input.quality.reason}>
                  {fmt(t.services.degraded, { reason: input.quality.reason ?? "" })}
                </Chip>
              ) : null}
              {input.ccErrors > 0 ? <span className="text-xs text-[var(--warning)]">{fmt(t.services.ccErrors, { n: input.ccErrors })}</span> : null}
              {running && input.live ? (
                <Chip size="sm" variant="soft" color={input.live.onAir ? "success" : "default"} title={t.services.form.liveHelp}>
                  {t.services.live[input.live.state]}{input.live.onAir ? ` · ${t.services.live.onAir}` : ""}
                </Chip>
              ) : null}
              {running && input.up && input.compat && (input.compat.state === "missing" || input.compat.state === "empty") ? (
                <Chip size="sm" variant="soft" color="warning" title={`${missingText(input.compat)}. ${t.services.compat.idsRewritten}`}>
                  {t.services.compat[input.compat.state]}
                </Chip>
              ) : null}
              {running && !active ? (
                <Button size="sm" variant="tertiary" isDisabled={!input.up} onPress={() => onSwitch(input.index)}>
                  {t.services.useInput}
                </Button>
              ) : null}
              <InputPidsButton url={input.url} index={input.index} known={running ? input.program : undefined} look="chip" />
              {input.link && input.link.peers > 0 ? <LinkLine link={input.link} /> : null}
              {input.descramble ? <DescrambleLine d={input.descramble} /> : null}
            </div>
          );
        })}
      </Section>

      <Section title={t.services.outputs}>
        {status.outputs.map((output) => (
          <div key={output.index} className="flex flex-wrap items-center gap-2 text-xs">
            <span className={`size-2 rounded-full ${running && output.up ? "bg-[var(--success)]" : "bg-[var(--muted)]"}`} aria-hidden />
            <span className="min-w-0 flex-1 truncate font-mono" title={output.url}>
              {output.url}
            </span>
            {output.link && output.link.peers > 0 ? <LinkLine link={output.link} /> : null}
            {output.lastError ? <span className="w-full text-[var(--warning)]">{output.lastError}</span> : null}
          </div>
        ))}
      </Section>

      <Section title={t.services.mapping}>
        <div className="flex flex-col gap-1">
          {status.mapping.map((entry) => (
            <MapRow key={entry.outPid} entry={entry} />
          ))}
        </div>
      </Section>

      <Section title={t.services.events}>
        {status.events.length === 0 ? (
          <p className="text-xs text-[var(--muted)]">{t.services.noEvents}</p>
        ) : (
          <ul className="flex flex-col gap-0.5 text-xs text-[var(--muted)]">
            {status.events.slice(0, 5).map((event, i) => (
              <li key={`${event.at}${i}`}>
                <time dateTime={event.at}>{new Date(event.at).toLocaleTimeString()}</time> · {event.message}
              </li>
            ))}
          </ul>
        )}
      </Section>
    </div>
  );
}

function Section({ title, children }: { title: string; children: React.ReactNode }) {
  return (
    <section className="flex flex-col gap-1.5">
      <h3 className="text-[11px] font-semibold uppercase tracking-wider text-[var(--muted)]">{title}</h3>
      {children}
    </section>
  );
}

function MapRow({ entry }: { entry: AgentMapEntry }) {
  const label = `${KIND_LABEL[entry.kind] ?? entry.kind}${entry.lang ? ` ${entry.lang}` : ""}`;
  return (
    <div className="flex items-center gap-2 text-sm">
      <span className="w-24 shrink-0 truncate">{label}</span>
      <span className="font-mono text-xs">{entry.outPid}</span>
      <ArrowRight size={12} aria-hidden className="text-[var(--muted)]" />
      <span className="font-mono text-xs">{entry.inPid ?? "—"}</span>
      <Chip size="sm" variant="soft" color={STATE_COLOR[entry.state]} className="ml-auto">
        {STATE_LABEL[entry.state]}
      </Chip>
    </div>
  );
}
