import { Card, Chip, Disclosure, ToggleButton } from "@heroui/react";
import { Cable, Network as NetworkIcon, Smartphone, Wifi } from "lucide-react";
import { Choice } from "../components/Choice";
import { joined, type LinkStatus, type Network, type State, type Use } from "./api";
import { E, fmt, mbps } from "./common";

const L = E.links;
const ICONS = { wifi: Wifi, cable: Cable, mobile: Smartphone } as const;
const TONE = { live: "success", idle: "success", connecting: "warning", silent: "danger", error: "danger", off: "default" } as const;

/** The last minutes of a link at a glance; its figures are written above. */
function Spark({ values }: { values: number[] }) {
  const top = Math.max(0.1, ...values);
  const line = values.map((v, i) => `${(i / (values.length - 1)) * 100},${29 - (v / top) * 27}`).join(" ");
  return (
    <svg viewBox="0 0 100 30" preserveAspectRatio="none" aria-hidden className="h-10 w-full">
      <polygon points={`0,30 ${line} 100,30`} fill="var(--accent)" opacity="0.12" />
      <polyline points={line} fill="none" stroke="var(--accent)" strokeWidth="1.5" vectorEffect="non-scaling-stroke" />
    </svg>
  );
}

function LinkRow({ n, running, onUse }: { n: Network & { link?: LinkStatus }; running: boolean; onUse: (use: Use) => void }) {
  const Icon = ICONS[n.kind as keyof typeof ICONS] ?? NetworkIcon;
  const { link } = n;
  const state = !running || !link ? (n.use === "off" ? "off" : "") : link.state;
  const sending = state === "live" && link;
  return (
    <li className="flex flex-col gap-4 py-5 first:pt-0 last:pb-0" data-testid="link" data-id={n.id} data-state={state}>
      <div className="flex flex-wrap items-center gap-x-4 gap-y-3">
        <span className={`flex size-11 shrink-0 items-center justify-center rounded-2xl ${sending ? "bg-[var(--accent)] text-[var(--accent-foreground)]" : "bg-[var(--surface-tertiary)]"}`}><Icon size={20} aria-hidden /></span>
        <div className="min-w-0 flex-1 basis-40">
          <p className="break-words font-semibold">{n.name}</p>
          <p className="text-sm text-[var(--muted)]">{L.kind[n.kind] ?? L.kind.other} · {n.ip}</p>
        </div>
        {state ? <Chip size="sm" variant="soft" color={TONE[state]}>{L.state[state]}</Chip> : null}
        <Choice<string> value={n.use || "use"} onChange={(v) => onUse((v === "use" ? "" : v) as Use)} size="sm" aria-label={fmt(L.use, { name: n.name })}>
          {(["", "reserve", "off"] as const).map((u) => <ToggleButton key={u || "use"} id={u || "use"}>{L.uses[u]}</ToggleButton>)}
        </Choice>
      </div>
      {sending ? (
        <div className="flex flex-col gap-2">
          <div className="flex flex-wrap items-baseline justify-between gap-x-4">
            <span className="text-2xl font-semibold tabular-nums">{mbps(link.mbps)}</span>
            <span className="text-sm tabular-nums text-[var(--muted)]">{fmt(L.share, { pct: Math.round(link.share) })}</span>
          </div>
          <div className="h-2 rounded bg-[var(--surface-tertiary)]"><div className="h-2 rounded bg-[var(--accent)] transition-[width]" style={{ width: `${Math.max(1, link.share)}%` }} /></div>
          <p className="text-xs tabular-nums text-[var(--muted)]">{fmt(L.detail, { ms: Math.round(link.rttMs), loss: link.lossPct.toLocaleString("es", { maximumFractionDigits: 1 }) })}</p>
          {link.history.length > 3 ? <Spark values={link.history} /> : null}
        </div>
      ) : null}
    </li>
  );
}

/** Every network of the computer, how it takes part and what it carries now. */
export function LinksCard({ state, onUse }: { state: State; onUse: (id: string, use: Use) => void }) {
  const { main, rest } = joined(state);
  const row = (n: (typeof main)[number]) => <LinkRow key={n.id} n={n} running={state.running} onUse={(u) => onUse(n.id, u)} />;
  return (
    <Card>
      <Card.Content className="flex flex-col gap-6">
        <div>
          <h2 className="text-lg font-semibold">{L.title}</h2>
          <p className="text-sm text-[var(--muted)]">{L.help}</p>
        </div>
        {main.length ? <ul className="divide-y divide-[var(--separator)]">{main.map(row)}</ul> : <p className="text-sm">{L.none}</p>}
        {main.some((n) => n.use === "reserve") ? <p className="text-xs text-[var(--muted)]">{L.reserveHelp}</p> : null}
        {rest.length ? (
          <Disclosure>
            <Disclosure.Heading><Disclosure.Trigger className="flex items-center gap-2 text-sm font-medium" data-testid="rest">{L.rest} ({rest.length}) <Disclosure.Indicator /></Disclosure.Trigger></Disclosure.Heading>
            <Disclosure.Content><Disclosure.Body className="pt-4"><ul className="divide-y divide-[var(--separator)]">{rest.map(row)}</ul></Disclosure.Body></Disclosure.Content>
          </Disclosure>
        ) : null}
      </Card.Content>
    </Card>
  );
}
