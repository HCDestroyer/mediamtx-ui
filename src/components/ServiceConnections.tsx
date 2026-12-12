import { useEffect, useMemo, useState } from "react";
import { Alert, Card, Chip, SearchField } from "@heroui/react";
import { collectRejections, collectServiceConnections, type ServiceConn, type ServiceRejection, type ServiceConnKind } from "../core/agent/serviceConnections";
import { formatBytes, formatMbps, formatSince } from "../core/format";
import { useActiveAgent } from "../hooks/useAgentClient";
import { fmt, t } from "../i18n/es";
import { usePrefs } from "../store/prefs";

const KIND_COLOR: Record<ServiceConnKind, "success" | "accent" | "default"> = { "srt-in": "success", "srt-out": "accent", play: "default" };

/** Connections that belong to the services of the agent (SRT peers, HTTP Play viewers), for auditing. */
export default function ServiceConnections() {
  const { client } = useActiveAgent();
  const pollMs = usePrefs((s) => s.pollIntervalMs);
  const [list, setList] = useState<ServiceConn[] | null>(null);
  const [rejected, setRejected] = useState<ServiceRejection[]>([]);
  const [failed, setFailed] = useState(false);
  const [query, setQuery] = useState("");
  const [now, setNow] = useState(() => Date.now());

  useEffect(() => {
    if (!client) return;
    let alive = true;
    const load = async () => {
      try {
        const [views, viewers] = await Promise.all([client.list(), client.playClients().catch(() => [])]);
        if (!alive) return;
        setList(collectServiceConnections(views, viewers));
        setRejected(collectRejections(views));
        setFailed(false);
        setNow(Date.now());
      } catch {
        if (alive) setFailed(true);
      }
    };
    void load();
    const id = setInterval(() => void load(), Math.max(pollMs, 2000));
    return () => {
      alive = false;
      clearInterval(id);
    };
  }, [client, pollMs]);

  const shown = useMemo(() => {
    const q = query.trim().toLowerCase();
    return (list ?? []).filter((c) => !q || [c.serviceName, String(c.serviceNumber ?? ""), c.remote, c.user ?? ""].some((v) => v.toLowerCase().includes(q)));
  }, [list, query]);

  if (!client) return null;
  const srt = (list ?? []).filter((c) => c.kind !== "play").length;

  return (
    <Card data-testid="service-connections">
      <Card.Header>
        <Card.Title>{t.connections.channels.title}</Card.Title>
        <Card.Description>{t.connections.channels.help}</Card.Description>
      </Card.Header>
      <Card.Content className="flex flex-col gap-3">
        {failed ? (
          <Alert status="warning">
            <Alert.Content>
              <Alert.Description>{t.connections.channels.unreachable}</Alert.Description>
            </Alert.Content>
          </Alert>
        ) : null}
        <div className="flex flex-wrap items-center gap-3">
          <p className="text-sm text-[var(--muted)]" data-testid="channels-summary">
            {fmt(t.connections.channels.summary, { n: list?.length ?? 0, srt, play: (list?.length ?? 0) - srt })}
          </p>
          <SearchField value={query} onChange={setQuery} aria-label={t.connections.channels.search} className="min-w-56 flex-1">
            <SearchField.Group>
              <SearchField.SearchIcon />
              <SearchField.Input placeholder={t.connections.channels.search} />
              <SearchField.ClearButton />
            </SearchField.Group>
          </SearchField>
        </div>
        {list !== null && shown.length === 0 ? (
          <p className="py-4 text-center text-sm text-[var(--muted)]">{list.length === 0 ? t.connections.channels.empty : t.connections.channels.noMatch}</p>
        ) : (
          <div role="table" aria-label={t.connections.channels.title} className="flex flex-col gap-2">
            {shown.map((c) => (
              <div
                key={c.key}
                role="row"
                data-testid={`svc-conn-${c.key}`}
                className="flex flex-wrap items-center gap-x-3 gap-y-1 rounded-xl bg-[var(--surface-secondary)] px-3 py-2 text-sm"
              >
                <span role="cell" className="min-w-0 flex-1 basis-40 truncate font-medium">
                  {c.serviceNumber ? <span className="mr-1.5 font-mono text-xs text-[var(--muted)]">{c.serviceNumber}</span> : null}
                  {c.serviceName}
                </span>
                <span role="cell">
                  <Chip size="sm" variant="soft" color={KIND_COLOR[c.kind]}>
                    {t.connections.channels.kind[c.kind]}
                  </Chip>
                </span>
                <span role="cell" className="font-mono text-xs">
                  {c.remote}
                  {c.user ? <span className="text-[var(--muted)]"> · {c.user}</span> : null}
                </span>
                <span role="cell" className="text-xs text-[var(--muted)]">
                  {formatSince(new Date(c.since).toISOString(), now)}
                </span>
                <span role="cell" className="text-xs tabular-nums text-[var(--muted)]">
                  {c.bytes !== undefined
                    ? fmt(t.connections.channels.traffic, { n: formatBytes(c.bytes) })
                    : `${formatMbps(c.mbps)} Mbps · ${fmt(t.connections.quality, { rtt: Math.round(c.rttMs ?? 0), loss: (c.lossPct ?? 0).toFixed(1) })}`}
                </span>
              </div>
            ))}
          </div>
        )}
        {rejected.length > 0 ? (
          <div className="flex flex-col gap-2 border-t border-[var(--border)] pt-3" data-testid="rejected">
            <div>
              <p className="text-sm font-semibold">{t.connections.channels.rejectedTitle}</p>
              <p className="text-xs text-[var(--muted)]">{t.connections.channels.rejectedHelp}</p>
            </div>
            {rejected.map((r) => (
              <div key={r.key} className="flex flex-wrap items-center gap-x-3 gap-y-1 rounded-xl bg-[var(--surface-secondary)] px-3 py-2 text-sm">
                <span className="min-w-0 flex-1 basis-40 truncate font-medium">{r.serviceName}</span>
                <span className="font-mono text-xs">{r.host}</span>
                <Chip size="sm" variant="soft" color="warning">
                  {t.connections.channels.reasons[r.reason] ?? r.reason}
                </Chip>
                <span className="text-xs text-[var(--muted)]">
                  {fmt(t.connections.channels.rejectedCount, { n: r.count })} · {formatSince(new Date(r.last).toISOString(), now)}
                </span>
              </div>
            ))}
          </div>
        ) : null}
      </Card.Content>
    </Card>
  );
}
