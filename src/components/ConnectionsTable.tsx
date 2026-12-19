import { memo, useCallback } from "react";
import { Button, Chip, toast } from "@heroui/react";
import { ArrowDown, ArrowUp, ChevronDown, ChevronRight, Copy, UserX } from "lucide-react";
import { health, nextSort, type ConnGroup, type ConnRow, type Health, type ProtoKey, type Sort, type SortKey } from "../core/connectionsView";
import { formatBytes, formatMbps, formatSince } from "../core/format";
import { fmt, t } from "../i18n/es";
import { copyText as copyToClipboard } from "../core/clipboard";

const PROTO_COLOR: Record<ProtoKey, "accent" | "success" | "warning" | "default"> = {
  rtsp: "accent", rtsps: "accent", rtmp: "warning", rtmps: "warning", srt: "success", webrtc: "default", hls: "default",
  "srt-in": "success", "srt-out": "success", play: "default", "iptv-ts": "accent", "iptv-hls": "success",
};
const HEALTH_COLOR: Record<Health, "success" | "warning" | "danger"> = { ok: "success", warn: "warning", bad: "danger" };

export function protoLabel(proto: ProtoKey): string {
  if (proto === "iptv-ts" || proto === "iptv-hls") return t.connections.iptv[proto];
  return proto === "srt-in" || proto === "srt-out" || proto === "play" ? t.connections.channels.kind[proto] : t.connections.protocols[proto];
}

// The client column never goes below what an IPv4 address and port need, so "192.168.1.16:41050" stays on one line.
const GRID_GROUPED = "xl:grid xl:grid-cols-[9.5rem_minmax(10.5rem,1fr)_6rem_5.5rem_5.5rem_2rem] xl:items-start xl:gap-x-3";
const GRID_FLAT = "xl:grid xl:grid-cols-[9.5rem_minmax(0,.7fr)_minmax(10.5rem,1fr)_6rem_5.5rem_5.5rem_2rem] xl:items-start xl:gap-x-3";

interface Props {
  groups: ConnGroup[] | null;
  rows: ConnRow[];
  now: number;
  sort: Sort | null;
  onSort: (sort: Sort | null) => void;
  collapsed: ReadonlySet<string>;
  onToggle: (id: string) => void;
  onKick: (row: ConnRow) => void;
}

/** The unified list: grouped by channel or flat, sortable, with cards on narrow screens. */
export function ConnectionsTable({ groups, rows, now, sort, onSort, collapsed, onToggle, onKick }: Props) {
  const grid = groups ? GRID_GROUPED : GRID_FLAT;
  return (
    <div role="table" aria-label={t.connections.title} className="flex flex-col gap-2 xl:gap-0">
      <div role="row" className={`${grid} hidden border-b border-[var(--border)] pb-2 text-xs font-medium text-[var(--muted)]`}>
        <span role="columnheader">{t.connections.colProtocol}</span>
        {groups ? null : <span role="columnheader">{t.connections.colChannel}</span>}
        <SortHead label={t.connections.colClient} k="address" sort={sort} onSort={onSort} />
        <SortHead label={t.connections.colTime} k="time" sort={sort} onSort={onSort} />
        <SortHead label={t.connections.colIn} k="rate" sort={sort} onSort={onSort} align="right" />
        <SortHead label={t.connections.colOut} k="rate" sort={sort} onSort={onSort} align="right" />
        <span role="columnheader" aria-hidden />
      </div>
      {groups
        ? groups.map((g) => {
            const open = !collapsed.has(g.id);
            return (
              <div key={g.id} role="rowgroup" data-testid={`group-${g.id || "none"}`} className="flex flex-col gap-2 xl:gap-0">
                <GroupHeader group={g} open={open} onToggle={onToggle} />
                {open ? g.rows.map((r) => <Row key={r.key} row={r} now={now} grouped onKick={onKick} />) : null}
              </div>
            );
          })
        : rows.map((r) => <Row key={r.key} row={r} now={now} grouped={false} onKick={onKick} />)}
    </div>
  );
}

function SortHead({ label, k, sort, onSort, align }: { label: string; k: SortKey; sort: Sort | null; onSort: (s: Sort | null) => void; align?: "right" }) {
  const active = sort?.key === k ? sort : null;
  return (
    <span role="columnheader" aria-sort={active ? (active.dir === "asc" ? "ascending" : "descending") : "none"} className={align === "right" ? "text-right" : ""}>
      <button
        type="button"
        onClick={() => onSort(nextSort(sort, k))}
        aria-label={`${fmt(t.connections.view.sortBy, { col: label })}${active ? ` (${active.dir === "asc" ? t.connections.view.sortAsc : t.connections.view.sortDesc})` : ""}`}
        className={`inline-flex items-center gap-1 rounded hover:text-[var(--foreground)] focus-visible:outline-2 focus-visible:outline-[var(--focus)] ${active ? "text-[var(--foreground)]" : ""}`}
      >
        {label}
        {active ? active.dir === "asc" ? <ArrowUp size={12} aria-hidden /> : <ArrowDown size={12} aria-hidden /> : null}
      </button>
    </span>
  );
}

function GroupHeader({ group: g, open, onToggle }: { group: ConnGroup; open: boolean; onToggle: (id: string) => void }) {
  const name = g.name || t.connections.noPath;
  return (
    <button
      type="button"
      onClick={() => onToggle(g.id)}
      aria-expanded={open}
      aria-label={fmt(t.connections.view.toggleGroup, { name })}
      className="flex flex-wrap items-center gap-x-3 gap-y-1 rounded-xl bg-[var(--surface-secondary)] px-3 py-2 text-left text-sm xl:mt-3 xl:rounded-lg"
    >
      {open ? <ChevronDown size={16} aria-hidden className="text-[var(--muted)]" /> : <ChevronRight size={16} aria-hidden className="text-[var(--muted)]" />}
      {g.number ? <span className="font-mono text-xs text-[var(--muted)]">{g.number}</span> : null}
      <span className={`min-w-0 flex-1 truncate font-semibold ${g.name ? "" : "text-[var(--muted)]"}`}>{name}</span>
      {g.health !== "ok" ? (
        <Chip size="sm" variant="soft" color={HEALTH_COLOR[g.health]}>
          {g.health === "bad" ? t.connections.view.health.bad : t.connections.view.health.warn}
        </Chip>
      ) : null}
      <span className="text-xs text-[var(--muted)]">{fmt(t.connections.view.groupCount, { n: g.rows.length })}</span>
      {g.inMbps > 0 || g.outMbps > 0 ? (
        <span className="text-xs tabular-nums text-[var(--muted)]">{fmt(t.connections.view.groupRate, { inn: formatMbps(g.inMbps), out: formatMbps(g.outMbps) })}</span>
      ) : null}
    </button>
  );
}

async function copyText(text: string) {
  if (await copyToClipboard(text)) toast.success(t.connections.view.copied);
  else toast.danger(t.connections.view.copyFailed);
}

const Row = memo(function Row({ row: c, now, grouped, onKick }: { row: ConnRow; now: number; grouped: boolean; onKick: (row: ConnRow) => void }) {
  const h = health(c);
  const copy = useCallback(() => void copyText(c.address), [c.address]);
  const hasQuality = c.rttMs !== undefined;
  return (
    <div
      role="row"
      data-testid={c.testid}
      // Cards on narrow screens (chips + age, address, rates + kick); a table row from lg up.
      // content-visibility lets the browser skip layout of the rows that are off screen when the list is long.
      className={`${grouped ? GRID_GROUPED : GRID_FLAT} grid grid-cols-[minmax(0,1fr)_auto] items-center gap-x-3 gap-y-1.5 rounded-xl bg-[var(--surface)] p-3 text-sm [content-visibility:auto] [contain-intrinsic-size:auto_52px] xl:rounded-none xl:border-b xl:border-[var(--border)] xl:bg-transparent xl:px-1 xl:py-2.5 xl:hover:bg-[var(--surface-secondary)]/40`}
    >
      <span role="cell" className="order-1 flex flex-wrap items-center gap-1.5 xl:order-none">
        <Chip size="sm" variant="soft" color={PROTO_COLOR[c.proto]}>{protoLabel(c.proto)}</Chip>
        <Chip size="sm" variant="soft" color={c.role === "publisher" ? "warning" : "default"}>
          {c.role === "publisher" ? t.connections.publisher : t.connections.reader}
        </Chip>
        {grouped ? null : <span className="font-medium xl:hidden">{c.group || t.connections.noPath}</span>}
      </span>
      {grouped ? null : (
        <span role="cell" className="order-3 col-span-2 hidden min-w-0 break-words font-medium xl:order-none xl:col-span-1 xl:block">
          {c.group || <span className="text-[var(--muted)]">{t.connections.noPath}</span>}
        </span>
      )}
      <span role="cell" className="order-3 col-span-2 flex min-w-0 flex-col gap-1 xl:order-none xl:col-span-1">
        <span className="flex items-start gap-1">
          <span className="min-w-0 break-all font-mono text-xs leading-6 xl:truncate xl:break-normal" title={c.address}>{c.address}</span>
          <Button isIconOnly size="sm" variant="ghost" aria-label={t.connections.view.copy} onPress={copy} className="size-6 min-w-6 shrink-0" {...{ title: t.connections.view.copy }}>
            <Copy size={12} aria-hidden />
          </Button>
        </span>
        {c.user || c.transport || hasQuality ? (
          <span className="flex flex-wrap items-center gap-x-2 gap-y-1 text-xs text-[var(--muted)]">
            {c.user ? <span>{c.user}</span> : null}
            {c.transport ? <span className="font-mono">{c.transport}</span> : null}
            {hasQuality ? (
              <Chip size="sm" variant="soft" color={HEALTH_COLOR[h]}>
                {fmt(t.connections.quality, { rtt: Math.round(c.rttMs ?? 0), loss: (c.lossPct ?? 0).toFixed(1) })}
              </Chip>
            ) : null}
          </span>
        ) : null}
      </span>
      <span role="cell" className="order-2 justify-self-end text-xs text-[var(--muted)] xl:order-none xl:justify-self-start">
        {formatSince(c.since ? new Date(c.since).toISOString() : null, now)}
      </span>
      <span className="order-4 flex items-center gap-4 xl:contents">
        <span role="cell" className="tabular-nums xl:text-right">
          <span className="text-xs text-[var(--muted)]"><span aria-hidden className="xl:hidden">↓ </span><span className="sr-only xl:hidden">{t.connections.colIn}: </span></span>
          {formatMbps(c.inMbps)}
          <span className="text-xs text-[var(--muted)] xl:hidden"> Mbps</span>
        </span>
        <span role="cell" className="tabular-nums xl:text-right">
          <span className="text-xs text-[var(--muted)]"><span aria-hidden className="xl:hidden">↑ </span><span className="sr-only xl:hidden">{t.connections.colOut}: </span></span>
          {c.bytes !== undefined ? (
            <span className="text-xs text-[var(--muted)]">{fmt(t.connections.channels.traffic, { n: formatBytes(c.bytes) })}</span>
          ) : (
            <>
              {formatMbps(c.outMbps)}
              <span className="text-xs text-[var(--muted)] xl:hidden"> Mbps</span>
            </>
          )}
        </span>
      </span>
      <span role="cell" className="order-5 flex justify-end xl:order-none">
        {c.kick || c.kickSubscriber ? (
          // A native title is the tooltip: no extra tab stop and no nested "button" around the real one.
          <Button isIconOnly size="sm" variant="danger-soft" aria-label={t.connections.kick} onPress={() => onKick(c)} className="size-7 min-w-7" {...{ title: fmt(t.connections.view.kickTip, { addr: c.address }) }}>
            <UserX size={14} aria-hidden />
          </Button>
        ) : null}
      </span>
    </div>
  );
});
