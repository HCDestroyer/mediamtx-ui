import { useCallback, useEffect, useMemo, useState, type ReactNode } from "react";
import { AlertDialog, Alert, Button, Card, Chip, Input, Label, Spinner, Switch, TextArea, TextField, toast, useOverlayState } from "@heroui/react";
import { Copy, Download, KeyRound, Pencil, Radio, Square } from "lucide-react";
import { AgentError } from "../core/agent/api";
import { bytesText, checkVerdict, download, gatewayUrl, lines, multicastApi, type CheckResult, type GatewayView, type GatewayGroup, type McChannel, type McPlan, type McWarning, type MulticastApi, type TestStatus } from "../core/agent/multicast";
import { FormTabs } from "../components/FormTabs";
import { ResponsiveOverlay } from "../components/ResponsiveOverlay";
import { SwitchField } from "../components/SwitchField";
import { useActiveAgent } from "../hooks/useAgentClient";
import { fmt, t } from "../i18n/es";
import { ErrorView, LoadingView, problemOf } from "../components/StateViews";
import { hrefFor } from "../router";
import { useAccount } from "../store/account";
import { useHasModule } from "../store/agentInfo";
import { copyText } from "../core/clipboard";

const T = t.multicast;

function errorText(e: unknown): string {
  return e instanceof AgentError ? e.detail || T.failed : T.failed;
}

async function copy(text: string) {
  if (await copyText(text)) toast.success(T.gw.copied);
  else toast.danger(T.failed);
}

function Field({ label, value, onChange, help, mode = "text", disabled, placeholder, testId }: {
  label: string; value: string; onChange: (v: string) => void; help?: string; mode?: "text" | "numeric"; disabled?: boolean; placeholder?: string; testId?: string;
}) {
  return (
    <TextField value={value} onChange={onChange} isDisabled={disabled}>
      <Label>{label}</Label>
      <Input inputMode={mode} autoCapitalize="none" autoCorrect="off" spellCheck={false} placeholder={placeholder} data-testid={testId} />
      {help ? <p className="text-xs text-[var(--muted)]">{help}</p> : null}
    </TextField>
  );
}

function warningText(w: McWarning): string {
  return fmt(T.warn[w.code] ?? w.code, { value: w.value ?? "" });
}

function Warnings({ list }: { list: McWarning[] }) {
  if (list.length === 0) return null;
  return (
    <Alert status="warning">
      <Alert.Indicator />
      <Alert.Content>
        <Alert.Title>{T.warnings}</Alert.Title>
        <Alert.Description><ul className="list-disc pl-4">{list.map((w) => <li key={w.code + (w.value ?? "")}>{warningText(w)}</li>)}</ul></Alert.Description>
      </Alert.Content>
    </Alert>
  );
}

function Confirm({ state, title, body, action, onConfirm }: { state: ReturnType<typeof useOverlayState>; title: string; body: ReactNode; action: string; onConfirm: () => Promise<void> }) {
  const [pending, setPending] = useState(false);
  return (
    <AlertDialog isOpen={state.isOpen} onOpenChange={state.setOpen}>
      <AlertDialog.Backdrop>
        <AlertDialog.Container>
          <AlertDialog.Dialog>
            <AlertDialog.Header><AlertDialog.Heading>{title}</AlertDialog.Heading></AlertDialog.Header>
            <AlertDialog.Body>{body}</AlertDialog.Body>
            <AlertDialog.Footer>
              <Button variant="secondary" onPress={state.close}>{T.cancel}</Button>
              <Button variant="primary" isPending={pending} onPress={async () => {
                setPending(true);
                await onConfirm();
                setPending(false);
                state.close();
              }}>{action}</Button>
            </AlertDialog.Footer>
          </AlertDialog.Dialog>
        </AlertDialog.Container>
      </AlertDialog.Backdrop>
    </AlertDialog>
  );
}

function GroupForm({ state, api, channel, onDone }: { state: ReturnType<typeof useOverlayState>; api: MulticastApi; channel: McChannel; onDone: () => void }) {
  const [ip, setIp] = useState(channel.ip ?? "");
  const [port, setPort] = useState(String(channel.port ?? ""));
  const [error, setError] = useState("");
  const [pending, setPending] = useState(false);
  return (
    <ResponsiveOverlay state={state} title={`${T.editGroup}: ${channel.name}`} footer={
      <Button variant="primary" isPending={pending} onPress={async () => {
        setPending(true);
        try {
          await api.setChannel(channel.id, { ip: ip.trim(), port: Number.parseInt(port, 10) || 0 });
          toast.success(T.saved);
          onDone();
          state.close();
        } catch (e) {
          setError(errorText(e));
          setPending(false);
        }
      }}>{T.save}</Button>}>
      <div className="flex flex-col gap-3">
        {error ? <Alert status="danger"><Alert.Indicator /><Alert.Content><Alert.Description>{error}</Alert.Description></Alert.Content></Alert> : null}
        <div className="grid grid-cols-[1fr_8rem] gap-3">
          <Field label={T.group} value={ip} onChange={setIp} placeholder="239.10.0.5" testId="mc-group-ip" />
          <Field label={T.port} value={port} onChange={setPort} mode="numeric" />
        </div>
        {channel.on ? <p className="text-xs text-[var(--muted)]">{T.restartHint}</p> : null}
      </div>
    </ResponsiveOverlay>
  );
}

function ChannelsSection({ api, plan, reload, gateway, host }: { api: MulticastApi; plan: McPlan; reload: () => void; gateway: GatewayView | null; host: string }) {
  const [busy, setBusy] = useState<string | null>(null);
  const [editing, setEditing] = useState<McChannel | null>(null);
  const [allOn, setAllOn] = useState(true);
  const formState = useOverlayState();
  const allState = useOverlayState();
  const visible = plan.channels.filter((c) => !c.hidden);
  const onCount = visible.filter((c) => c.on).length;

  const toggle = async (c: McChannel, on: boolean) => {
    setBusy(c.id);
    try {
      await api.setChannel(c.id, { on });
      reload();
    } catch (e) {
      toast.danger(errorText(e));
    }
    setBusy(null);
  };

  // The multicast switch and the row's buttons, shared by the phone list and the wide table.
  const outputSwitch = (c: (typeof visible)[number]) => (
    <span className="inline-flex items-center">
      <Switch isSelected={c.on} isDisabled={busy !== null || !c.ip || Boolean(c.conflict)} onChange={(v) => void toggle(c, v)} aria-label={`${T.on}: ${c.name}`}>
        <Switch.Content className="flex flex-row items-center"><Switch.Control><Switch.Thumb /></Switch.Control></Switch.Content>
      </Switch>
      {busy === c.id ? <Spinner size="sm" className="ml-2" /> : null}
    </span>
  );
  const rowActions = (c: (typeof visible)[number]) => (
    <>
      {c.on && gateway?.listening && c.ip ? (
        <Button isIconOnly size="sm" variant="ghost" aria-label={`${T.gw.copyUrl}: ${c.name}`}
          onPress={() => void copy(gatewayUrl(gateway.listen, host, `${c.ip}:${c.port}`, plan.rtp))}><Copy size={14} /></Button>
      ) : null}
      <Button isIconOnly size="sm" variant="ghost" aria-label={`${T.editGroup}: ${c.name}`} onPress={() => { setEditing(c); formState.open(); }}><Pencil size={14} /></Button>
    </>
  );

  return (
    <div className="flex flex-col gap-3">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <p className="text-sm text-[var(--muted)]" data-testid="mc-summary">{fmt(T.summary, { on: onCount, total: visible.length, range: plan.range, capacity: plan.capacity })}</p>
        {/* Two even columns on a phone, a row from sm up. */}
        <div className="grid w-full grid-cols-2 gap-2 sm:flex sm:w-auto sm:flex-wrap">
          <Button size="sm" variant="secondary" onPress={() => { setAllOn(true); allState.open(); }}>{T.allOn}</Button>
          <Button size="sm" variant="ghost" onPress={() => { setAllOn(false); allState.open(); }}>{T.allOff}</Button>
          <Button size="sm" variant="ghost" onPress={async () => { try { download("plan-multicast.csv", await api.exportCsv(), "text/csv"); } catch (e) { toast.danger(errorText(e)); } }}>
            <Download size={14} aria-hidden /> {T.exportCsv}
          </Button>
          <Button size="sm" variant="ghost" onPress={async () => { try { download("multicast.m3u", await api.playlist(), "audio/x-mpegurl"); } catch (e) { toast.danger(errorText(e)); } }}>
            <Download size={14} aria-hidden /> {T.exportM3u}
          </Button>
        </div>
      </div>
      <Warnings list={plan.warnings} />
      {visible.length === 0 ? <p className="py-6 text-center text-sm text-[var(--muted)]">{T.empty} <a className="underline" href={hrefFor({ name: "services" })}>{t.nav.services}</a></p> : null}
      {/* Phones and tablets: one compact line per channel (number, name, group; the switch and the actions at the
          end), so a screen shows a dozen channels instead of three tall cards. Wide screens keep the table. */}
      <ul className="flex flex-col gap-2 lg:hidden" data-testid="mc-channels-list">
        {visible.map((c) => (
          <li key={c.id} className="flex items-center gap-3 rounded-2xl border border-[var(--border)] bg-[var(--surface)] px-3 py-2.5">
            <span className="grid h-9 min-w-9 shrink-0 place-items-center rounded-lg bg-[var(--surface-secondary)] px-1.5 text-xs font-semibold tabular-nums text-[var(--muted)]">{c.number ?? "—"}</span>
            <div className="min-w-0 flex-1">
              <div className="truncate text-sm font-semibold">{c.name}</div>
              <div className="flex flex-wrap items-center gap-x-2 gap-y-0.5 text-xs text-[var(--muted)]">
                <span className="font-mono">{c.ip ? `${c.ip}:${c.port}` : "—"}</span>
                {c.manual ? <Chip size="sm" variant="soft">{T.manual}</Chip> : null}
                {c.serviceId ? <span className="tabular-nums">SID {c.serviceId}</span> : null}
                {plan.lcn ? <span className="tabular-nums">{T.lcnCol} {c.lcn || "—"}</span> : null}
              </div>
              {c.conflict ? <p className="text-xs text-[var(--danger)]">{fmt(T.conflict, { other: c.conflict })}</p> : null}
              {c.others?.length ? <p className="text-xs text-[var(--muted)]">{fmt(T.others, { list: c.others.join(", ") })}</p> : null}
            </div>
            <div className="flex shrink-0 items-center">
              {outputSwitch(c)}
              {rowActions(c)}
            </div>
          </li>
        ))}
      </ul>
      <div className="hidden min-w-0 lg:block">
        <table className="w-full text-sm" data-testid="mc-channels">
          <thead className="text-left text-xs text-[var(--muted)]">
            <tr><th className="p-2">#</th><th className="p-2">{T.channelCol}</th><th className="p-2">{T.group}</th><th className="p-2">SID</th>{plan.lcn ? <th className="p-2">{T.lcnCol}</th> : null}<th className="p-2">{T.on}</th><th className="p-2" /></tr>
          </thead>
          <tbody>
            {visible.map((c) => (
              <tr key={c.id} className="border-t border-[var(--border)]" data-testid={`mc-${c.id}`}>
                <td className="p-2 tabular-nums text-[var(--muted)]">{c.number ?? ""}</td>
                <td className="p-2">
                  <div>{c.name}</div>
                  {c.conflict ? <p className="text-xs text-[var(--danger)]">{fmt(T.conflict, { other: c.conflict })}</p> : null}
                  {c.others?.length ? <p className="text-xs text-[var(--muted)]">{fmt(T.others, { list: c.others.join(", ") })}</p> : null}
                </td>
                <td className="p-2 font-mono text-xs">
                  {c.ip ? `${c.ip}:${c.port}` : "—"}
                  {c.manual ? <Chip size="sm" variant="soft" className="ml-1">{T.manual}</Chip> : null}
                </td>
                <td className="p-2 tabular-nums text-xs text-[var(--muted)]">{c.serviceId || ""}</td>
                {plan.lcn ? <td className="p-2 tabular-nums text-xs" data-testid={`mc-lcn-${c.id}`}>{c.lcn || "—"}</td> : null}
                <td className="p-2">{outputSwitch(c)}</td>
                <td className="p-2 text-right whitespace-nowrap">{rowActions(c)}</td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
      {formState.isOpen && editing ? <GroupForm key={editing.id} state={formState} api={api} channel={editing} onDone={reload} /> : null}
      <Confirm state={allState} title={allOn ? T.allOnTitle : T.allOffTitle} body={allOn ? T.allOnBody : T.allOffBody} action={allOn ? T.allOn : T.allOff} onConfirm={async () => {
        try {
          const v = await api.setAll(allOn);
          const failed = v.warnings.filter((w) => w.code === "update_failed");
          if (failed.length) toast.warning(warningText(failed[0]!));
          reload();
        } catch (e) {
          toast.danger(errorText(e));
        }
      }} />
    </div>
  );
}

function SettingsSection({ api, plan, isAdmin, onSaved }: { api: MulticastApi; plan: McPlan; isAdmin: boolean; onSaved: () => void }) {
  const [range, setRange] = useState(plan.range);
  const [port, setPort] = useState(String(plan.port));
  const [ttl, setTtl] = useState(String(plan.ttl));
  const [iface, setIface] = useState(plan.interface ?? "");
  const [rtp, setRtp] = useState(plan.rtp);
  const [lcn, setLcn] = useState(Boolean(plan.lcn));
  const [dscp, setDscp] = useState(plan.dscp ? String(plan.dscp) : "");
  const [reassign, setReassign] = useState(false);
  const [error, setError] = useState("");
  const [pending, setPending] = useState(false);
  return (
    <div className="flex max-w-2xl flex-col gap-4">
      {error ? <Alert status="danger"><Alert.Indicator /><Alert.Content><Alert.Description>{error}</Alert.Description></Alert.Content></Alert> : null}
      <Warnings list={plan.warnings} />
      <div className="grid gap-3 sm:grid-cols-2">
        <Field label={T.range} help={T.rangeHelp} value={range} onChange={setRange} disabled={!isAdmin} testId="mc-range" />
        <Field label={T.defaultPort} value={port} onChange={setPort} mode="numeric" disabled={!isAdmin} />
        <Field label={T.iface} help={T.ifaceHelp} value={iface} onChange={setIface} disabled={!isAdmin} placeholder="eth1" testId="mc-iface" />
        <Field label={T.ttl} help={T.ttlHelp} value={ttl} onChange={setTtl} mode="numeric" disabled={!isAdmin} />
        <Field label={T.dscp} help={T.dscpHelp} value={dscp} onChange={setDscp} mode="numeric" disabled={!isAdmin} placeholder="34" />
      </div>
      <SwitchField label={T.rtp} help={T.rtpHelp} isSelected={rtp} onChange={setRtp} isDisabled={!isAdmin} />
      <SwitchField label={T.lcn} help={T.lcnHelp} isSelected={lcn} onChange={setLcn} isDisabled={!isAdmin} />
      <SwitchField label={T.reassign} help={T.reassignHelp} isSelected={reassign} onChange={setReassign} isDisabled={!isAdmin} />
      <div>
        <Button variant="primary" isPending={pending} isDisabled={!isAdmin} onPress={async () => {
          setPending(true);
          setError("");
          try {
            await api.saveSettings({ range: range.trim(), port: Number.parseInt(port, 10) || 0, ttl: Number.parseInt(ttl, 10) || 0, interface: iface.trim(), rtp, lcn, dscp: Number.parseInt(dscp, 10) || 0 }, reassign);
            toast.success(T.saved);
            onSaved();
          } catch (e) {
            setError(errorText(e));
          }
          setPending(false);
        }}>{T.save}</Button>
      </div>
    </div>
  );
}

function GatewaySection({ api, isAdmin, host, plan }: { api: MulticastApi; isAdmin: boolean; host: string; plan: McPlan }) {
  const [view, setView] = useState<GatewayView | null>(null);
  const [status, setStatus] = useState<GatewayGroup[]>([]);
  const [listen, setListen] = useState("");
  const [iface, setIface] = useState("");
  const [allow, setAllow] = useState("");
  const [extra, setExtra] = useState("");
  const [max, setMax] = useState("");
  const [token, setToken] = useState("");
  const [error, setError] = useState("");
  const [pending, setPending] = useState(false);

  const fill = (v: GatewayView) => {
    setView(v);
    setListen(v.listen ?? "");
    setIface(v.interface ?? "");
    setAllow((v.allowIps ?? []).join("\n"));
    setExtra((v.extraGroups ?? []).join("\n"));
    setMax(v.maxClients ? String(v.maxClients) : "");
  };

  useEffect(() => {
    void api.gateway().then(fill).catch((e: unknown) => setError(errorText(e)));
    const poll = () => void api.gatewayStatus().then(setStatus).catch(() => undefined);
    poll();
    const timer = window.setInterval(poll, 4000);
    return () => window.clearInterval(timer);
  }, [api]);

  if (!view) return error ? <ErrorView title={T.loadFailed} detail={error} /> : <LoadingView rows={2} />;

  const firstOn = plan.channels.find((c) => c.on && c.ip);
  return (
    <div className="flex max-w-2xl flex-col gap-4">
      <p className="text-sm text-[var(--muted)]">{T.gw.help}</p>
      {error ? <Alert status="danger"><Alert.Indicator /><Alert.Content><Alert.Description>{error}</Alert.Description></Alert.Content></Alert> : null}
      <div className="flex items-center gap-2">
        <Chip variant="soft" color={view.listening ? "success" : "default"} data-testid="gw-state">{view.listening ? `${T.gw.listening} · ${view.listen}` : T.gw.off}</Chip>
        {view.listening && firstOn ? (
          <Button size="sm" variant="ghost" onPress={() => void copy(gatewayUrl(view.listen, host, `${firstOn.ip}:${firstOn.port}`, plan.rtp))}><Copy size={14} aria-hidden /> {T.gw.copyUrl}</Button>
        ) : null}
      </div>
      <div className="grid gap-3 sm:grid-cols-2">
        <Field label={T.gw.listen} help={T.gw.listenHelp} value={listen} onChange={setListen} disabled={!isAdmin} placeholder=":4022" testId="gw-listen" />
        <Field label={T.gw.iface} value={iface} onChange={setIface} disabled={!isAdmin} placeholder="eth1" />
        <TextField value={allow} onChange={setAllow} isDisabled={!isAdmin}>
          <Label>{T.gw.allowIps}</Label>
          <TextArea rows={3} spellCheck={false} className="font-mono text-xs" data-testid="gw-allow" />
          <p className="text-xs text-[var(--muted)]">{T.gw.allowHelp}</p>
        </TextField>
        <TextField value={extra} onChange={setExtra} isDisabled={!isAdmin}>
          <Label>{T.gw.extraGroups}</Label>
          <TextArea rows={3} spellCheck={false} className="font-mono text-xs" />
          <p className="text-xs text-[var(--muted)]">{T.gw.extraHelp}</p>
        </TextField>
        <Field label={T.gw.maxClients} help={T.gw.maxHelp} value={max} onChange={setMax} mode="numeric" disabled={!isAdmin} />
      </div>
      <div>
        <Button variant="primary" isPending={pending} isDisabled={!isAdmin} onPress={async () => {
          setPending(true);
          setError("");
          try {
            fill(await api.saveGateway({ listen: listen.trim(), interface: iface.trim(), allowIps: lines(allow), extraGroups: lines(extra), maxClients: Number.parseInt(max, 10) || 0 }));
            toast.success(T.saved);
          } catch (e) {
            setError(errorText(e));
          }
          setPending(false);
        }}>{T.save}</Button>
      </div>

      <Card>
        <Card.Header><Card.Title>{T.gw.token}</Card.Title><Card.Description>{view.hasToken ? T.gw.hasToken : T.gw.noToken}</Card.Description></Card.Header>
        <Card.Content className="flex flex-col gap-2">
          <div><Button variant="secondary" isDisabled={!isAdmin} onPress={async () => {
            try {
              const r = await api.rotateGatewayToken();
              setToken(r.token);
              setView({ ...view, hasToken: true });
            } catch (e) {
              setError(errorText(e));
            }
          }}><KeyRound size={14} aria-hidden /> {T.gw.rotate}</Button></div>
          {token ? (
            <div className="flex flex-col gap-1 text-sm">
              <span>{T.gw.rotated}</span>
              <div className="flex items-center gap-2">
                <code className="break-all rounded bg-[var(--surface-secondary)] px-2 py-1 text-xs" data-testid="gw-token">{token}</code>
                <Button isIconOnly size="sm" variant="ghost" aria-label={T.gw.token} onPress={() => void copy(token)}><Copy size={12} /></Button>
              </div>
              {view.listening ? (
                <Button size="sm" variant="ghost" className="self-start" onPress={() => void copy(gatewayUrl(view.listen, host, "", false, token).replace(/\/udp\/\?/, "/playlist.m3u?"))}>
                  <Copy size={14} aria-hidden /> {T.gw.playlist}
                </Button>
              ) : null}
            </div>
          ) : null}
        </Card.Content>
      </Card>

      <Card>
        <Card.Header><Card.Title>{T.gw.status}</Card.Title></Card.Header>
        <Card.Content>
          {status.length === 0 ? <p className="text-sm text-[var(--muted)]">{T.gw.none}</p> : (
            <ul className="flex flex-col gap-1 text-sm" data-testid="gw-status">
              {status.map((g) => (
                <li key={g.group} className="flex flex-wrap items-center gap-2">
                  <span className="font-mono text-xs">{g.rtp ? "rtp" : "udp"}://{g.group}</span>
                  <Chip size="sm" variant="soft">{fmt(T.gw.viewers, { n: g.viewers.length })}</Chip>
                  <span className="text-xs text-[var(--muted)]">{bytesText(g.bytes)} · {g.viewers.join(", ")}</span>
                  {g.error ? <span className="text-xs text-[var(--danger)]">{g.error}</span> : null}
                </li>
              ))}
            </ul>
          )}
        </Card.Content>
      </Card>
    </div>
  );
}

function CheckResultCard({ r }: { r: CheckResult }) {
  const C = T.chk;
  const verdict = checkVerdict(r);
  if (verdict === "none") {
    return <Alert status="danger" data-testid="chk-result"><Alert.Indicator /><Alert.Content><Alert.Description>{fmt(C.none, { s: Math.round(r.seconds) })}</Alert.Description></Alert.Content></Alert>;
  }
  const facts = [
    fmt(C.rate, { kbps: r.kbps }),
    fmt(C.firstAfter, { ms: r.firstMs }),
    r.sources.length ? fmt(C.from, { list: r.sources.join(", ") }) : "",
    r.rtp ? C.rtpNote : "",
    r.ccErrors ? fmt(C.cc, { n: r.ccErrors }) : "",
  ].filter(Boolean);
  const about = [
    r.service ? fmt(C.channel, { name: r.service }) : "",
    r.provider ? fmt(C.provider, { name: r.provider }) : "",
    r.lcn ? fmt(C.lcn, { n: r.lcn }) : "",
    r.streams?.length ? fmt(C.streams, { list: r.streams.join(", ") }) : "",
  ].filter(Boolean);
  return (
    <Card data-testid="chk-result">
      <Card.Content className="flex flex-col gap-2 text-sm">
        <div className="flex flex-wrap items-center gap-2">
          <Chip variant="soft" color={verdict === "ok" ? "success" : "warning"}>{verdict === "ok" ? C.ok : C.lossy}</Chip>
          <span className="font-mono text-xs">{r.group}{r.interface ? ` · ${r.interface}` : ""}</span>
        </div>
        <p className="text-[var(--muted)]">{facts.join(" · ")}</p>
        {about.length ? <p>{about.join(" · ")}</p> : null}
        {r.test ? (
          <p data-testid="chk-test">
            {fmt(C.test, { received: r.test.received, lost: r.test.lost, pct: r.test.lossPct })}
            {r.test.delayMs > 0 ? ` · ${fmt(C.delay, { ms: r.test.delayMs })}` : ""}
          </p>
        ) : null}
      </Card.Content>
    </Card>
  );
}

function CheckSection({ api, isAdmin, plan }: { api: MulticastApi; isAdmin: boolean; plan: McPlan }) {
  const C = T.chk;
  const firstOn = plan.channels.find((c) => c.on && c.ip);
  const [group, setGroup] = useState(firstOn ? `${firstOn.ip}:${firstOn.port}` : "");
  const [iface, setIface] = useState("");
  const [seconds, setSeconds] = useState("5");
  const [running, setRunning] = useState(0);
  const [result, setResult] = useState<CheckResult | null>(null);
  const [error, setError] = useState("");
  const [test, setTest] = useState<TestStatus | null>(null);
  const [testGroup, setTestGroup] = useState("");
  const [kbps, setKbps] = useState("2000");
  const [minutes, setMinutes] = useState("10");
  const [pending, setPending] = useState(false);

  useEffect(() => {
    let first = true;
    const poll = () => void api.testStatus().then((s) => {
      setTest(s);
      if (first && s.suggested) setTestGroup(s.active && s.group ? s.group : s.suggested);
      first = false;
    }).catch(() => undefined);
    poll();
    const timer = window.setInterval(poll, 3000);
    return () => window.clearInterval(timer);
  }, [api]);

  const listen = async (g = group) => {
    const s = Math.min(30, Math.max(1, Number.parseInt(seconds, 10) || 5));
    setRunning(s);
    setError("");
    setResult(null);
    try {
      setResult(await api.check(g.trim(), iface.trim(), s));
    } catch (e) {
      setError(errorText(e));
    }
    setRunning(0);
  };

  return (
    <div className="flex max-w-2xl flex-col gap-6">
      <section className="flex flex-col gap-3">
        <div>
          <h2 className="font-semibold">{C.listenTitle}</h2>
          <p className="text-sm text-[var(--muted)]">{C.listenHelp}</p>
        </div>
        <div className="grid gap-3 sm:grid-cols-[1fr_8rem_6rem]">
          <Field label={C.group} value={group} onChange={setGroup} placeholder="239.10.0.1:1234" testId="chk-group" />
          <Field label={C.iface} help={C.ifaceHelp} value={iface} onChange={setIface} placeholder={plan.interface || "eth1"} />
          <Field label={C.seconds} value={seconds} onChange={setSeconds} mode="numeric" />
        </div>
        <div>
          <Button variant="primary" isPending={running > 0} isDisabled={!group.trim()} onPress={() => void listen()}>
            {running > 0 ? fmt(C.listening, { n: running }) : C.listen}
          </Button>
        </div>
        {error ? <Alert status="danger"><Alert.Indicator /><Alert.Content><Alert.Description>{error}</Alert.Description></Alert.Content></Alert> : null}
        {result ? <CheckResultCard r={result} /> : null}
      </section>

      <section className="flex flex-col gap-3">
        <div>
          <h2 className="font-semibold">{C.sendTitle}</h2>
          <p className="text-sm text-[var(--muted)]">{C.sendHelp}</p>
        </div>
        {test?.active ? (
          <Alert status="accent" data-testid="chk-sending">
            <Alert.Indicator />
            <Alert.Content>
              <Alert.Description>{fmt(C.sending, { group: test.group ?? "", kbps: test.kbps ?? 0, until: new Date((test.until ?? 0) * 1000).toLocaleTimeString(), packets: test.packets ?? 0 })}</Alert.Description>
            </Alert.Content>
          </Alert>
        ) : null}
        {test?.error ? <Alert status="danger"><Alert.Indicator /><Alert.Content><Alert.Description>{test.error}</Alert.Description></Alert.Content></Alert> : null}
        <div className="grid gap-3 sm:grid-cols-[1fr_8rem_6rem]">
          <Field label={C.group} value={testGroup} onChange={setTestGroup} disabled={!isAdmin || test?.active} testId="chk-test-group" />
          <Field label={C.kbps} value={kbps} onChange={setKbps} mode="numeric" disabled={!isAdmin || test?.active} />
          <Field label={C.minutes} value={minutes} onChange={setMinutes} mode="numeric" disabled={!isAdmin || test?.active} />
        </div>
        <div className="flex flex-wrap gap-2">
          {test?.active ? (
            <Button variant="danger" isDisabled={!isAdmin} onPress={async () => {
              try { setTest(await api.stopTest()); } catch (e) { setError(errorText(e)); }
            }}><Square size={14} aria-hidden /> {C.stop}</Button>
          ) : (
            <Button variant="secondary" isPending={pending} isDisabled={!isAdmin} onPress={async () => {
              setPending(true);
              setError("");
              try {
                setTest(await api.startTest(testGroup.trim(), Number.parseInt(kbps, 10) || 0, Number.parseInt(minutes, 10) || 0));
              } catch (e) {
                setError(errorText(e));
              }
              setPending(false);
            }}><Radio size={14} aria-hidden /> {C.start}</Button>
          )}
          {test?.active && test.group ? (
            <Button variant="ghost" isDisabled={running > 0} onPress={() => { setGroup(test.group!); void listen(test.group!); }}>{C.useHere}</Button>
          ) : null}
        </div>
      </section>
    </div>
  );
}

export default function MulticastPage() {
  const { client, agent } = useActiveAgent();
  const account = useAccount();
  const isAdmin = account.status !== "ready" || account.user?.role === "admin";
  const hasGateway = useHasModule("gateway");
  const api = useMemo(() => (client ? multicastApi(client) : null), [client]);
  const [plan, setPlan] = useState<McPlan | null>(null);
  const [gateway, setGateway] = useState<GatewayView | null>(null);
  const [failed, setFailed] = useState<ReturnType<typeof problemOf> | null>(null);
  const [tab, setTab] = useState("channels");
  const host = useMemo(() => {
    try {
      return new URL(agent?.url ?? window.location.href).host;
    } catch {
      return window.location.host;
    }
  }, [agent?.url]);

  const load = useCallback(async () => {
    if (!api) return;
    try {
      setPlan(await api.plan());
      setFailed(null);
      if (hasGateway) setGateway(await api.gateway().catch(() => null));
    } catch (e) {
      setFailed(problemOf(e));
    }
  }, [api, hasGateway]);

  useEffect(() => {
    void load();
  }, [load]);

  if (!client || !api) {
    return <p className="text-sm text-[var(--muted)]">{T.noServer} <a className="underline" href={hrefFor({ name: "servers" })}>{t.play.noAgentAction}</a></p>;
  }

  const tabs = plan ? [
    { id: "channels", label: T.tabs.channels, content: <ChannelsSection api={api} plan={plan} reload={() => void load()} gateway={gateway} host={host} /> },
    { id: "settings", label: T.tabs.settings, invalid: plan.warnings.length > 0, content: <SettingsSection api={api} plan={plan} isAdmin={isAdmin} onSaved={() => void load()} /> },
    { id: "check", label: T.tabs.check, content: <CheckSection api={api} isAdmin={isAdmin} plan={plan} /> },
    ...(hasGateway ? [{ id: "gateway", label: T.tabs.gateway, content: <GatewaySection api={api} isAdmin={isAdmin} host={host} plan={plan} /> }] : []),
  ] : [];

  return (
    <div className="mx-auto flex w-full max-w-5xl flex-col gap-4">
      <div>
        <h1 className="page-title">{T.title}</h1>
        <p className="text-sm text-[var(--muted)]">{T.subtitle}</p>
      </div>
      {failed && plan === null ? <ErrorView title={T.loadFailed} problem={failed} onRetry={load} autoRetry={15} /> : null}
      {failed && plan !== null ? <Alert status="warning"><Alert.Indicator /><Alert.Content><Alert.Description>{t.states.why.offline}</Alert.Description></Alert.Content></Alert> : null}
      {plan === null && !failed ? <LoadingView variant="page" rows={4} /> : null}
      {plan ? <FormTabs tabs={tabs} selected={tab} onSelect={setTab} label={T.title} /> : null}
    </div>
  );
}
