import { useEffect, useState } from "react";
import { PageSections, useSection } from "../components/PageSections";
import { Alert, Button, Card, Chip, EmptyState, Spinner } from "@heroui/react";
import { Cpu } from "lucide-react";
import { AgentError } from "../core/agent/api";
import { gigabytes, linkSpeed, mbps, memoryUsed, sortFindings, splitInterfaces } from "../core/agent/hostFormat";
import type { BenchResult, HostFinding, HostInterface, HostView } from "../core/agent/types";
import { useActiveAgent } from "../hooks/useAgentClient";
import { fmt, t } from "../i18n/es";
import { LoadingView } from "../components/StateViews";
import { ExitsCard } from "../components/ExitsCard";
import { hrefFor } from "../router";
import { usePrefs } from "../store/prefs";

function duration(seconds: number): string {
  const d = Math.floor(seconds / 86400);
  const h = Math.floor((seconds % 86400) / 3600);
  const m = Math.floor((seconds % 3600) / 60);
  return d > 0 ? `${d} d ${h} h` : h > 0 ? `${h} h ${m} min` : `${m} min`;
}

function Frame({ children }: { children: React.ReactNode }) {
  return (
    <div className="mx-auto flex w-full max-w-4xl flex-col gap-5">
      <div>
        <h1 className="page-title">{t.system.title}</h1>
        <p className="text-sm text-[var(--muted)]">{t.system.subtitle}</p>
      </div>
      {children}
    </div>
  );
}

export default function SystemPage() {
  const { agent, client } = useActiveAgent();
  const pollMs = usePrefs((s) => s.pollIntervalMs);
  const [view, setView] = useState<HostView | null>(null);
  const [problem, setProblem] = useState<"unreachable" | "unauthorized" | "disabled" | null>(null);
  const [section, setSection] = useSection("system", ["summary", "benchmark", "network", "hardware"]);

  useEffect(() => {
    if (!client) return;
    let alive = true;
    setView(null);
    const load = async () => {
      try {
        const next = await client.host();
        if (!alive) return;
        setView(next);
        setProblem(null);
      } catch (error) {
        if (!alive) return;
        const status = error instanceof AgentError ? error.status : 0;
        setProblem(status === 404 ? "disabled" : status === 401 || status === 403 ? "unauthorized" : "unreachable");
      }
    };
    void load();
    const id = setInterval(() => void load(), Math.max(pollMs, 2000));
    return () => {
      alive = false;
      clearInterval(id);
    };
  }, [client, pollMs]);

  if (!agent || !client) {
    return (
      <Frame>
        <EmptyState className="flex flex-col items-center gap-2 py-16 text-center">
          <Cpu size={32} aria-hidden className="text-[var(--muted)]" />
          <p className="font-semibold">{t.system.noAgentTitle}</p>
          <p className="max-w-sm text-sm text-[var(--muted)]">{t.system.noAgentBody}</p>
          <a href={hrefFor({ name: "servers" })} className="text-sm font-medium text-[var(--accent)] underline">
            {t.system.noAgentAction}
          </a>
        </EmptyState>
      </Frame>
    );
  }
  if (problem && !view) {
    return (
      <Frame>
        <Alert status="warning">
          <Alert.Content>
            <Alert.Description>
              {problem === "disabled" ? t.system.notEnabled : problem === "unauthorized" ? t.system.unauthorized : t.system.unreachable}
            </Alert.Description>
          </Alert.Content>
        </Alert>
      </Frame>
    );
  }
  if (!view) {
    return (
      <Frame>
        <LoadingView variant="page" rows={3} />
      </Frame>
    );
  }

  return (
    <Frame>
      {problem ? (
        <Alert status="warning">
          <Alert.Content>
            <Alert.Description>{t.system.unreachable}</Alert.Description>
          </Alert.Content>
        </Alert>
      ) : null}
      <PageSections
        selected={section} onSelect={setSection} label={t.system.title}
        sections={[
          { id: "summary", label: t.system.sections.summary, content: (<>
            <Recommendations findings={view.findings} tunable={view.tunable ?? []} />
            <Resources view={view} />
          </>) },
          { id: "benchmark", label: t.system.sections.benchmark, content: <Benchmark /> },
          { id: "network", label: t.system.sections.network, content: (<><Network view={view} /><ExitsCard view={view} /></>) },
          { id: "hardware", label: t.system.sections.hardware, content: <Hardware view={view} /> },
        ]}
      />
    </Frame>
  );
}

type Dict = Record<string, { title: string; titleWarn?: string; why: string; action: string }>;

function Recommendations({ findings, tunable }: { findings: HostFinding[]; tunable: string[] }) {
  const { client } = useActiveAgent();
  const [busy, setBusy] = useState("");
  const [done, setDone] = useState<Record<string, string>>({});
  const texts = t.system.findings as Dict;
  const tune = async (id: string) => {
    if (!client) return;
    setBusy(id);
    try {
      await client.tune(id);
      setDone((d) => ({ ...d, [id]: t.system.applied }));
    } catch (e) {
      // The agent's reason, not "HTTP 422": a setting the kernel keeps read-only (a container) has its own text.
      const reason = e instanceof AgentError && e.detail
        ? (/container \(LXC\)/.test(e.detail) ? t.system.readOnly : e.detail)
        : e instanceof Error ? e.message : String(e);
      setDone((d) => ({ ...d, [id]: fmt(t.system.applyFailed, { error: reason }) }));
    } finally {
      setBusy("");
    }
  };
  const shown = sortFindings(findings).filter((f) => texts[f.id]);
  return (
    <Card data-testid="recommendations">
      <Card.Header>
        <Card.Title>{t.system.recommendations}</Card.Title>
      </Card.Header>
      <Card.Content className="flex flex-col gap-4">
        {shown.length === 0 ? (
          <p className="text-sm text-[var(--muted)]">{t.system.allGood}</p>
        ) : (
          shown.map((f, i) => {
            const text = texts[f.id]!;
            // The agent sends vendor ids ("tbs"); people read brand names ("TBS").
            const params = { ...f.params };
            if (typeof params.vendor === "string") params.vendor = vendor(params.vendor);
            const title = f.level === "warn" && text.titleWarn ? text.titleWarn : text.title;
            return (
              <div key={`${f.id}-${i}`} data-testid={`finding-${f.id}`} className="flex flex-col gap-1 border-b border-[var(--border)] pb-4 last:border-0 last:pb-0">
                <div className="flex items-start gap-2">
                  <Chip size="sm" variant="soft" color={f.level === "warn" ? "warning" : f.level === "ok" ? "success" : "default"}>
                    {f.level === "warn" ? t.system.levelWarn : f.level === "ok" ? t.system.levelOk : t.system.levelInfo}
                  </Chip>
                  <p className="min-w-0 flex-1 font-semibold">{fmt(title, params)}</p>
                </div>
                <p className="text-sm text-[var(--muted)]">
                  <span className="font-medium text-[var(--foreground)]">{t.system.why}: </span>
                  {fmt(text.why, params)}
                </p>
                <p className="text-sm">
                  <span className="font-medium">{t.system.action}: </span>
                  <span className="text-[var(--muted)]">{fmt(text.action, params)}</span>
                </p>
                {tunable.includes(f.id) ? (
                  <div className="flex items-center gap-3">
                    <Button size="sm" variant="secondary" isDisabled={busy !== ""} onPress={() => void tune(f.id)} data-testid={`apply-${f.id}`}>
                      {busy === f.id ? <Spinner size="sm" /> : null}
                      {t.system.apply}
                    </Button>
                    {done[f.id] ? <span role="status" className="text-sm text-[var(--muted)]">{done[f.id]}</span> : null}
                  </div>
                ) : null}
              </div>
            );
          })
        )}
      </Card.Content>
    </Card>
  );
}

function Bar({ label, percent, detail }: { label: string; percent: number; detail: string }) {
  const clamped = Math.min(100, Math.max(0, percent));
  const color = clamped > 90 ? "var(--danger)" : clamped > 75 ? "var(--warning)" : "var(--accent)";
  return (
    <div className="flex flex-col gap-1">
      <div className="flex items-baseline justify-between text-sm">
        <span className="font-medium">{label}</span>
        <span className="text-[var(--muted)]">{detail}</span>
      </div>
      <div role="meter" aria-label={label} aria-valuemin={0} aria-valuemax={100} aria-valuenow={Math.round(clamped)} className="h-2 overflow-hidden rounded-full bg-[var(--surface-secondary)]">
        <div className="h-full rounded-full" style={{ width: `${clamped}%`, background: color }} />
      </div>
    </div>
  );
}

function Resources({ view }: { view: HostView }) {
  const used = memoryUsed(view.memory.totalKB, view.memory.availableKB);
  return (
    <Card>
      <Card.Header>
        <Card.Title>{t.system.resources}</Card.Title>
      </Card.Header>
      <Card.Content className="grid grid-cols-1 gap-4 sm:grid-cols-2">
        <Bar label={t.system.cpu} percent={view.cpuUsage} detail={`${Math.round(view.cpuUsage)} % · ${fmt(t.system.cores, { n: view.cpu.cores })}`} />
        <Bar
          label={t.system.memory}
          percent={used}
          detail={fmt(t.system.memoryOf, { used: gigabytes(view.memory.totalKB - view.memory.availableKB), total: gigabytes(view.memory.totalKB) })}
        />
        <p className="text-xs text-[var(--muted)] sm:col-span-2">
          {view.cpu.model} · {t.system.load} {view.load.map((n) => n.toFixed(2)).join(" · ")} · {fmt(t.system.uptime, { time: duration(view.uptimeSec) })}
        </p>
      </Card.Content>
    </Card>
  );
}

function speedText(i: HostInterface): string {
  const s = linkSpeed(i.speedMbps);
  if (!s) return t.system.unknownSpeed;
  return fmt(s.unit === "gbps" ? t.system.gbps : t.system.mbps, { n: s.value });
}

function Network({ view }: { view: HostView }) {
  const { physical, virtual } = splitInterfaces(view.rates);
  const row = (i: HostInterface) => (
    <tr key={i.name} data-testid={`iface-${i.name}`} className="border-t border-[var(--border)]">
      <td data-label={t.system.iface} className="py-2 pr-3 font-mono text-xs">{i.name}</td>
      <td data-label={t.system.addresses} className="py-2 pr-3 font-mono text-xs text-[var(--muted)]">{i.addrs?.length ? i.addrs.join(", ") : "—"}</td>
      <td data-label={t.system.state} className="py-2 pr-3">
        <Chip size="sm" variant="soft" color={i.up ? "success" : "default"}>
          {i.up ? t.system.linkUp : t.system.linkDown}
        </Chip>
      </td>
      <td data-label={t.system.speed} className="py-2 pr-3 text-right tabular-nums">{speedText(i)}</td>
      <td data-label={`${t.system.down} Mbps`} className="py-2 pr-3 text-right tabular-nums">{mbps(i.rxBps)}</td>
      <td data-label={`${t.system.up} Mbps`} className="py-2 pr-3 text-right tabular-nums">{mbps(i.txBps)}</td>
      <td data-label={t.system.errors} className={`py-2 pr-3 text-right tabular-nums ${i.recentErrors > 0 ? "text-[var(--danger)]" : ""}`}>{i.recentErrors}</td>
      <td data-label={t.system.drops} className="py-2 text-right tabular-nums text-[var(--muted)]" title={t.system.dropsHint}>
        {i.recentDrops ?? "—"}
      </td>
    </tr>
  );
  const table = (rows: HostInterface[]) => (
    <div className="min-w-0">
      <table className="stack-table w-full text-sm">
        <thead className="text-left text-xs text-[var(--muted)]">
          <tr>
            <th className="pb-2 pr-3 font-medium">{t.system.iface}</th>
            <th className="pb-2 pr-3 font-medium">{t.system.addresses}</th>
            <th className="pb-2 pr-3 font-medium">{t.system.state}</th>
            <th className="pb-2 pr-3 text-right font-medium">{t.system.speed}</th>
            <th className="pb-2 pr-3 text-right font-medium">{t.system.down} Mbps</th>
            <th className="pb-2 pr-3 text-right font-medium">{t.system.up} Mbps</th>
            <th className="pb-2 pr-3 text-right font-medium">{t.system.errors}</th>
            <th className="pb-2 text-right font-medium" title={t.system.dropsHint}>
              {t.system.drops}
            </th>
          </tr>
        </thead>
        <tbody>{rows.map(row)}</tbody>
      </table>
    </div>
  );
  return (
    <Card>
      <Card.Header>
        <Card.Title>{t.system.network}</Card.Title>
      </Card.Header>
      <Card.Content className="flex flex-col gap-3">
        {table(physical)}
        {view.recentUdpDrops > 0 ? (
          <p role="status" className="text-sm text-[var(--warning)]">
            {fmt(t.system.udpDrops, { n: view.recentUdpDrops })}
          </p>
        ) : null}
        {(view.recentUdpSendDrops ?? 0) > 0 ? (
          <p role="status" className="text-sm text-[var(--warning)]">
            {fmt(t.system.udpSendDrops, { n: view.recentUdpSendDrops ?? 0 })}
          </p>
        ) : null}
        {virtual.length > 0 ? (
          <details className="text-sm">
            <summary className="cursor-pointer text-[var(--muted)]">{t.system.virtualIfaces}</summary>
            <div className="mt-2">{table(virtual)}</div>
          </details>
        ) : null}
      </Card.Content>
    </Card>
  );
}

const vendor = (v: string | undefined) => (t.system.vendors as Record<string, string>)[v ?? "other"] ?? v ?? "";

function Hardware({ view }: { view: HostView }) {
  return (
    <Card>
      <Card.Header>
        <Card.Title>{t.system.hardware}</Card.Title>
      </Card.Header>
      <Card.Content className="grid grid-cols-1 gap-5 sm:grid-cols-2">
        <section className="flex flex-col gap-2">
          <h3 className="text-[11px] font-semibold uppercase tracking-wider text-[var(--muted)]">{t.system.gpus}</h3>
          {view.gpus.length === 0 ? (
            <p className="text-sm text-[var(--muted)]">{t.system.noGpus}</p>
          ) : (
            view.gpus.map((g, i) => (
              <p key={i} className="text-sm">
                {vendor(g.vendor)} <span className="font-mono text-xs text-[var(--muted)]">{g.device}</span>
              </p>
            ))
          )}
        </section>
        <section className="flex flex-col gap-2">
          <h3 className="text-[11px] font-semibold uppercase tracking-wider text-[var(--muted)]">{t.system.dvb}</h3>
          {view.dvb.length === 0 && view.pciCards.length === 0 ? <p className="text-sm text-[var(--muted)]">{t.system.noDvb}</p> : null}
          {view.dvb.map((a) => (
            <p key={a.index} className="text-sm">
              {fmt(t.system.adapter, { n: a.index, frontends: a.frontends })}
              {a.vendor ? <span className="text-[var(--muted)]"> · {vendor(a.vendor)}</span> : null}
              {a.driver ? <span className="font-mono text-xs text-[var(--muted)]"> · {a.driver}</span> : null}
            </p>
          ))}
          {view.pciCards
            .filter((c) => !c.driver)
            .map((c, i) => (
              <p key={i} className="text-sm">
                {vendor(c.vendor)} <span className="font-mono text-xs text-[var(--muted)]">{c.device}</span>{" "}
                <Chip size="sm" variant="soft" color="warning">
                  {t.system.cardNoDriver}
                </Chip>
              </p>
            ))}
        </section>
      </Card.Content>
    </Card>
  );
}

function Benchmark() {
  const { client } = useActiveAgent();
  const [busy, setBusy] = useState(false);
  const [result, setResult] = useState<BenchResult | null>(null);
  const [error, setError] = useState("");
  const b = t.system.bench;

  const run = async () => {
    if (!client) return;
    setBusy(true);
    setError("");
    try {
      setResult(await client.benchmark());
    } catch (e) {
      setError(fmt(b.failed, { error: e instanceof Error ? e.message : String(e) }));
    } finally {
      setBusy(false);
    }
  };

  const rows: Array<[string, string]> = result
    ? [
        [fmt(b.cpu, { cores: result.cores }), fmt(b.cpuValue, { value: Math.round(result.cpuMBps) })],
        [b.diskWrite, result.diskWriteMBps ? fmt(b.cpuValue, { value: Math.round(result.diskWriteMBps) }) : "—"],
        [b.diskRead, result.diskReadMBps ? fmt(b.cpuValue, { value: Math.round(result.diskReadMBps) }) : "—"],
        [b.loopback, fmt(b.loopbackValue, { mbps: Math.round(result.loopbackMbps), pps: Math.round(result.loopbackPps), loss: result.loopbackLossPct.toFixed(2) })],
      ]
    : [];

  return (
    <Card data-testid="benchmark">
      <Card.Header>
        <Card.Title>{b.title}</Card.Title>
        <Card.Description>{b.body}</Card.Description>
      </Card.Header>
      <Card.Content className="flex flex-col gap-3">
        <div className="flex items-center gap-3">
          <Button onPress={() => void run()} isDisabled={busy || !client}>
            {busy ? b.running : b.run}
          </Button>
          {busy && <Spinner size="sm" />}
        </div>
        {error && <p role="alert" className="text-sm text-[var(--danger)]">{error}</p>}
        {result && (
          <>
            <dl className="grid grid-cols-[auto_1fr] gap-x-6 gap-y-1 text-sm">
              {rows.map(([k, v]) => (
                <div key={k} className="contents">
                  <dt className="text-[var(--muted)]">{k}</dt>
                  <dd className="tabular-nums">{v}</dd>
                </div>
              ))}
              <dt className="font-medium">{b.capacity}</dt>
              <dd className="font-medium" data-testid="bench-capacity">
                {fmt(b.capacityValue, { n: result.channels8Mbps })} · {b.limits[result.limit]}
              </dd>
            </dl>
            {result.notes.map((n) => <p key={n} className="text-xs text-[var(--warning)]">{n}</p>)}
            <p className="text-xs text-[var(--muted)]">{b.caveat}</p>
          </>
        )}
      </Card.Content>
    </Card>
  );
}
