import { useMemo, useState } from "react";
import { Button, Card, Chip, Input, Label, TextField, toast } from "@heroui/react";
import { Copy, Route } from "lucide-react";
import { exitsOf, isIPv4, sourceRouting } from "../core/agent/sourceRouting";
import type { HostView } from "../core/agent/types";
import { copyText } from "../core/clipboard";
import { fmt, t } from "../i18n/es";
import { SwitchField } from "./SwitchField";

const E = t.system.exits;

/**
 * Several ways out (two routers, two sites): which exits the host has, whether each already sends its replies back
 * through its own router, and the commands to do it, now or kept in netplan. Shown only with two or more exits.
 */
export function ExitsCard({ view }: { view: HostView }) {
  const exits = useMemo(() => exitsOf(view), [view]);

  const [gateways, setGateways] = useState<Record<string, string>>({});
  const [skip, setSkip] = useState<Record<string, boolean>>({});
  const [mode, setMode] = useState<"now" | "netplan">("now");
  const gwOf = (iface: string, fallback: string) => gateways[iface] ?? fallback;
  // Exits without a router of their own start unmarked, so a LAN-only card does not ask for one.
  const on = (iface: string, gw: string) => skip[iface] === undefined ? gw !== "" : !skip[iface];

  if (exits.length < 2) return null;

  const chosen = exits.filter((e) => on(e.iface, e.gateway));
  const missing = chosen.filter((e) => !isIPv4(gwOf(e.iface, e.gateway)));
  const ready = chosen.filter((e) => isIPv4(gwOf(e.iface, e.gateway))).map((e) => ({ ...e, gateway: gwOf(e.iface, e.gateway).trim() }));
  const script = ready.length >= 2 ? sourceRouting(ready) : null;
  const text = script ? script[mode] : "";
  const allCovered = view.exits?.rulesKnown && exits.filter((e) => e.gateway).every((e) => e.covered);

  return (
    <Card data-testid="exits-card">
      <Card.Header>
        <Card.Title className="flex items-center gap-2"><Route size={18} aria-hidden className="text-[var(--accent)]" />{E.title}</Card.Title>
        <Card.Description>{E.body}</Card.Description>
      </Card.Header>
      <Card.Content className="flex min-w-0 flex-col gap-4">
        <p className="text-xs text-[var(--muted)]">{E.natNote}</p>
        <ul className="flex flex-col gap-2">
          {exits.map((e) => {
            const gw = gwOf(e.iface, e.gateway);
            const bad = gw !== "" && !isIPv4(gw);
            return (
              <li key={e.iface} data-testid={`exit-${e.iface}`}
                className="grid min-w-0 gap-3 rounded-2xl border border-[var(--border)] bg-[var(--surface-secondary)] p-3 sm:grid-cols-[auto_1fr_minmax(10rem,14rem)] sm:items-center">
                <SwitchField label="" ariaLabel={fmt(E.include, { iface: e.iface })} isSelected={on(e.iface, e.gateway)} onChange={(v) => setSkip({ ...skip, [e.iface]: !v })} />
                <div className="min-w-0">
                  <p className="flex flex-wrap items-center gap-2">
                    <span className="font-mono text-sm font-semibold">{e.iface}</span>
                    <span className="font-mono text-xs text-[var(--muted)]">{e.addr}</span>
                  </p>
                  <p className="mt-1 flex flex-wrap gap-1.5">
                    {e.main ? <Chip size="sm" variant="soft" color="accent">{E.main}</Chip> : null}
                    {view.exits?.rulesKnown ? (
                      <Chip size="sm" variant="soft" color={e.covered ? "success" : "warning"}>{e.covered ? E.covered : E.uncovered}</Chip>
                    ) : null}
                  </p>
                </div>
                <TextField value={gw} onChange={(v) => setGateways({ ...gateways, [e.iface]: v })} isInvalid={bad} aria-label={`${E.gateway} ${e.iface}`}>
                  <Label className="text-xs">{E.gateway}</Label>
                  <Input fullWidth placeholder={e.subnet.replace(/\.0\/\d+$/, ".1")} className="font-mono text-sm" inputMode="decimal" />
                </TextField>
              </li>
            );
          })}
        </ul>
        {!view.exits?.rulesKnown ? <p className="text-xs text-[var(--muted)]">{E.unknownRules}</p> : null}
        {allCovered ? <p className="text-sm text-[var(--success)]">{E.allCovered}</p> : null}
        {missing.length ? <p className="text-sm text-[var(--warning)]">{fmt(E.missingGateway, { ifaces: missing.map((m) => m.iface).join(", ") })}</p> : null}
        {script ? (
          <section className="flex min-w-0 flex-col gap-2">
            <div role="tablist" aria-label={E.title} className="flex flex-wrap gap-1.5">
              {(["now", "netplan"] as const).map((m) => (
                <button key={m} type="button" role="tab" aria-selected={mode === m} onClick={() => setMode(m)}
                  className={`rounded-xl border px-3 py-1.5 text-sm outline-none focus-visible:ring-2 focus-visible:ring-[var(--focus)] ${mode === m
                    ? "border-[var(--accent)] bg-[color-mix(in_oklab,var(--accent)_12%,var(--surface))] font-semibold" : "border-[var(--border)] bg-[var(--surface)] text-[var(--muted)]"}`}>
                  {m === "now" ? E.now : E.netplan}
                </button>
              ))}
            </div>
            <p className="text-xs text-[var(--muted)]">{mode === "now" ? E.nowHelp : E.netplanHelp}</p>
            <div className="relative min-w-0">
              <pre data-testid="exits-script" className="max-h-80 overflow-auto rounded-2xl border border-[var(--border)] bg-[var(--surface)] p-3 pr-12 font-mono text-xs leading-relaxed">{text}</pre>
              <Button isIconOnly size="sm" variant="secondary" aria-label={E.copy} className="absolute right-2 top-2"
                onPress={() => void copyText(text).then((ok) => (ok ? toast.success(E.copied) : toast.danger(t.iptv.lists.copyFailed)))}>
                <Copy size={14} aria-hidden />
              </Button>
            </div>
          </section>
        ) : <p className="text-sm text-[var(--muted)]">{E.needTwo}</p>}
      </Card.Content>
    </Card>
  );
}
