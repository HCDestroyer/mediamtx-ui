import { Chip } from "@heroui/react";
import type { ServiceRejection } from "../core/agent/serviceConnections";
import { formatSince } from "../core/format";
import { fmt, t } from "../i18n/es";

/** Refused SRT attempts of every channel (wrong passphrase, wrong stream id…), newest first. */
export default function RejectedAttempts({ list, now }: { list: ServiceRejection[]; now: number }) {
  return (
    <div className="flex flex-col gap-2" data-testid="rejected">
      <p className="text-xs text-[var(--muted)]">{t.connections.channels.rejectedHelp}</p>
      {list.length === 0 ? <p className="py-6 text-center text-sm text-[var(--muted)]">{t.connections.view.rejectedNone}</p> : null}
      {list.map((r) => (
        <div key={r.key} className="flex flex-wrap items-center gap-x-3 gap-y-1 rounded-xl bg-[var(--surface-secondary)] px-3 py-2 text-sm">
          <span className="min-w-0 flex-1 basis-40 break-words font-medium">
            {r.serviceNumber ? <span className="mr-1.5 font-mono text-xs text-[var(--muted)]">{r.serviceNumber}</span> : null}
            {r.serviceName}
          </span>
          <span className="break-all font-mono text-xs">{r.host}</span>
          <Chip size="sm" variant="soft" color="warning">
            {t.connections.channels.reasons[r.reason] ?? r.reason}
          </Chip>
          <span className="text-xs text-[var(--muted)]">
            {fmt(t.connections.channels.rejectedCount, { n: r.count })} · {formatSince(new Date(r.last).toISOString(), now)}
          </span>
        </div>
      ))}
    </div>
  );
}
