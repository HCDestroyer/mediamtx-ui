import { useEffect, useState } from "react";
import { Card, Chip } from "@heroui/react";
import type { AgentClient } from "../core/agent/api";
import { bpsLabel, chartRange, nodeSeries } from "../core/agent/nodeMetrics";
import { shortAge } from "../core/agent/tunnels";
import type { NodeMetrics, NodeMetricsView } from "../core/agent/types";
import { fmt, t } from "../i18n/es";
import { MetricChart } from "./MetricChart";

const percent = (v: number) => `${Math.round(v)}%`;
const gb = (kb: number) => (kb / 1024 / 1024).toFixed(1);

interface NodeProps {
  node: NodeMetrics;
  range: [number, number];
  intervalSec: number;
  windowSec: number;
  nowSec: number;
}

/** One node: who it is, whether it reports, and its CPU, memory and network over the window. */
export function NodeMetricsRow({ node, range, intervalSec, windowSec, nowSec }: NodeProps) {
  const s = nodeSeries(node);
  const maxGap = intervalSec * 2.5;
  const axis = { startLabel: fmt(t.tunnels.metrics.start, { minutes: Math.round(windowSec / 60) }), endLabel: t.tunnels.metrics.now };
  const name = node.self ? t.tunnels.metrics.self : node.name;
  let note = "";
  if (!node.self && !node.reporting) {
    if (node.kind !== "nodo") note = fmt(t.tunnels.metrics.notNodo, { kind: t.tunnels.kinds[node.kind] ?? node.kind });
    else if (node.lastAt) note = fmt(t.tunnels.metrics.stale, { age: shortAge(Math.max(0, nowSec - node.lastAt)) });
    else note = t.tunnels.metrics.oldAgent;
  }
  const memTitle = node.last && node.reporting
    ? `${t.tunnels.metrics.memory} · ${fmt(t.tunnels.metrics.memoryOf, { used: gb(node.last.memUsedKB), total: gb(node.last.memTotalKB) })}`
    : t.tunnels.metrics.memory;
  const netTitle = s.net === "host" ? t.tunnels.metrics.networkHost : s.net === "tunnel" ? t.tunnels.metrics.networkTunnel : t.tunnels.metrics.network;
  const empty = node.points.length === 0 ? t.tunnels.metrics.waiting : t.tunnels.metrics.noHost;
  return (
    <div className="flex flex-col gap-3 rounded-2xl border border-[var(--border)] p-3" data-testid={`node-metrics-${node.self ? "self" : node.id}`}>
      <div className="flex flex-wrap items-center gap-2">
        <span className="font-semibold">{name}</span>
        {!node.self ? <span className="text-xs text-[var(--muted)]">{t.tunnels.kinds[node.kind] ?? node.kind}</span> : null}
        <Chip size="sm" variant="soft" color={node.reporting ? "success" : "default"}>
          {node.reporting ? t.tunnels.metrics.reporting : t.tunnels.metrics.noData}
        </Chip>
        {node.last?.version ? <span className="text-xs text-[var(--muted)]">{fmt(t.tunnels.metrics.version, { version: node.last.version })}</span> : null}
      </div>
      {note ? <p className="text-xs text-[var(--muted)]">{note}</p> : null}
      <div className="grid grid-cols-1 gap-4 md:grid-cols-3">
        <MetricChart
          title={t.tunnels.metrics.cpu}
          times={s.times}
          series={[{ label: t.tunnels.metrics.cpu, color: "var(--accent)", values: s.cpu }]}
          range={range}
          yMax={100}
          maxGap={maxGap}
          format={percent}
          empty={empty}
          {...axis}
        />
        <MetricChart
          title={memTitle}
          times={s.times}
          series={[{ label: t.tunnels.metrics.memory, color: "var(--warning)", values: s.mem }]}
          range={range}
          yMax={100}
          maxGap={maxGap}
          format={percent}
          empty={empty}
          {...axis}
        />
        <MetricChart
          title={netTitle}
          times={s.times}
          series={[
            { label: t.tunnels.metrics.down, short: "↓", color: "var(--accent)", values: s.rx },
            { label: t.tunnels.metrics.up, short: "↑", color: "var(--success)", values: s.tx },
          ]}
          range={range}
          maxGap={maxGap}
          format={bpsLabel}
          empty={node.points.length === 0 ? t.tunnels.metrics.waiting : t.tunnels.metrics.noNetwork}
          {...axis}
        />
      </div>
    </div>
  );
}

/**
 * Consumo de los servidores: shown on a tunnel server only. A client, a node without a tunnel or an agent that does
 * not know the endpoint (404) shows nothing.
 */
export function NodeMetricsCard({ client }: { client: AgentClient }) {
  const [view, setView] = useState<NodeMetricsView | null>(null);
  // Every sample once there are nodes; more often before, so the card shows up soon after the server is turned on.
  const every = view?.nodes.length ? view.intervalSec * 1000 : 5000;

  useEffect(() => {
    let live = true;
    const load = () => client.tunnelMetrics().then((v) => live && setView(v), () => live && setView(null));
    void load();
    const timer = window.setInterval(load, every);
    return () => {
      live = false;
      window.clearInterval(timer);
    };
  }, [client, every]);

  if (!view || view.nodes.length === 0) return null;
  const nowSec = Math.floor(Date.now() / 1000);
  const range = chartRange(view.nodes, view.windowSec, nowSec);
  return (
    <Card data-testid="node-metrics-card">
      <Card.Header>
        <Card.Title>{t.tunnels.metrics.title}</Card.Title>
      </Card.Header>
      <Card.Content className="flex flex-col gap-4">
        <p className="text-sm text-[var(--muted)]">{fmt(t.tunnels.metrics.help, { interval: view.intervalSec })}</p>
        {view.nodes.map((node) => (
          <NodeMetricsRow key={node.self ? "self" : node.id} node={node} range={range} intervalSec={view.intervalSec} windowSec={view.windowSec} nowSec={nowSec} />
        ))}
      </Card.Content>
    </Card>
  );
}
