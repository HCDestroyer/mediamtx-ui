import { useState } from "react";
import { Button, Card, Chip, FieldError, Label, TextArea, TextField, toast } from "@heroui/react";
import { ArrowRightLeft, Link2, ShieldCheck, Unlink } from "lucide-react";
import { api, inNetworks, outputHost, withHost, type Settings, type TunnelStatus, type TunnelView } from "./api";
import { B, errorText, fmt, num, usePoll } from "./common";

const T = B.tunnel;

/** The tunnel's errors and notices (in English from the program) in the interface's words. */
function tunnelText(raw: string): string {
  const m = raw.toLowerCase();
  if (m.includes("join code")) return T.badCode;
  if (m.includes("refused the code")) return T.refusedCode;
  if (m.includes("cannot find the server")) return T.noServer;
  if (m.includes("timeout") || m.includes("deadline") || m.includes("registering")) return T.noAnswer;
  return raw;
}

function bytes(n: number): string {
  if (n < 1024) return `${num(n)} B`;
  return n >= 1 << 20 ? `${num(n / (1 << 20), 1)} MiB` : `${num(n / 1024)} KiB`;
}

type Props = { settings: Settings; onSaved: () => void };

/** The booth's own WireGuard link to its Nodo server: paste the server's join code, then see how it is doing and
 * move the outputs onto it. */
export function TunnelCard({ settings, onSaved }: Props) {
  const { data, reload } = usePoll(api.tunnel, 2000);
  const [code, setCode] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [sure, setSure] = useState(false);

  const join = async () => {
    setBusy(true);
    setError("");
    try {
      await api.joinTunnel(code);
      setCode("");
      toast.success(T.joined);
      reload();
    } catch (e) {
      setError(tunnelText(errorText(e)));
    } finally {
      setBusy(false);
    }
  };
  const leave = async () => {
    if (!sure) {
      setSure(true);
      return;
    }
    setBusy(true);
    try {
      await api.leaveTunnel();
      toast.success(T.left);
      reload();
    } catch (e) {
      toast.danger(B.failed, { description: errorText(e) });
    } finally {
      setBusy(false);
      setSure(false);
    }
  };

  return (
    <Card data-testid="booth-tunnel">
      <Card.Header className="flex flex-row flex-wrap items-center gap-2">
        <ShieldCheck size={16} aria-hidden className="text-[var(--muted)]" />
        <Card.Title className="min-w-0 flex-1">{T.title}</Card.Title>
        {data?.status ? <State s={data.status} /> : null}
        <Card.Description className="basis-full">{T.help}</Card.Description>
      </Card.Header>
      <Card.Content className="flex flex-col gap-4">
        {data?.error ? <p role="alert" className="text-sm text-[var(--danger)]">{tunnelText(data.error)}</p> : null}
        {!data ? null : !data.joined ? (
          <div className="flex flex-col gap-3">
            <p className="text-sm text-[var(--muted)]">{T.how}</p>
            <TextField value={code} onChange={(v) => { setCode(v); setError(""); }} validationBehavior="aria" isInvalid={!!error}>
              <Label>{T.code}</Label>
              <TextArea rows={3} spellCheck={false} className="font-mono text-xs" placeholder="nodo-wg1:…" autoComplete="off" data-testid="booth-tunnel-code" />
              <FieldError>{error}</FieldError>
            </TextField>
            <div>
              <Button variant="primary" isDisabled={!code.trim() || busy} isPending={busy} onPress={() => void join()} data-testid="booth-tunnel-join">
                <Link2 size={16} aria-hidden />{T.join}
              </Button>
            </div>
          </div>
        ) : data.status ? (
          <Joined view={data} s={data.status} settings={settings} onSaved={onSaved} />
        ) : null}
        {data?.joined ? (
          <div className="flex flex-wrap items-center gap-x-3 gap-y-1 border-t border-[var(--border)] pt-3">
            <Button variant={sure ? "danger" : "ghost"} size="sm" isPending={busy} onPress={() => void leave()} data-testid="booth-tunnel-leave">
              <Unlink size={14} aria-hidden />{sure ? T.leaveSure : T.leave}
            </Button>
            <span className="min-w-0 flex-1 basis-56 text-xs text-[var(--muted)]">{T.leaveHelp}</span>
          </div>
        ) : null}
      </Card.Content>
    </Card>
  );
}

function State({ s }: { s: TunnelStatus }) {
  if (s.connected && s.registered) return <Chip color="success" size="sm" variant="soft">{T.connected}</Chip>;
  if (!s.registered) return <Chip color="accent" size="sm" variant="soft">{T.registering}</Chip>;
  return <Chip color="warning" size="sm" variant="soft">{T.waiting}</Chip>;
}

function Joined({ view, s, settings, onSaved }: { view: TunnelView; s: TunnelStatus; settings: Settings; onSaved: () => void }) {
  const [moving, setMoving] = useState(false);
  const via = settings.outputs.filter((o) => inNetworks(outputHost(o.url), s.networks));
  const publicHost = s.endpoint.replace(/:\d+$/, "").replace(/^\[|\]$/g, "");
  const movable = settings.outputs.filter((o) => publicHost && outputHost(o.url).toLowerCase() === publicHost.toLowerCase());
  const move = async () => {
    setMoving(true);
    try {
      await api.save({ ...settings, outputs: settings.outputs.map((o) => (movable.includes(o) ? { ...o, url: withHost(o.url, outputHost(o.url), s.server) } : o)) });
      toast.success(T.moved);
      onSaved();
    } catch (e) {
      toast.danger(B.failed, { description: errorText(e) });
    } finally {
      setMoving(false);
    }
  };
  return (
    <div className="flex flex-col gap-3" data-joined={view.joined}>
      {s.notice && !s.connected ? <p role="status" className="text-sm text-[var(--warning)]">{tunnelText(s.notice)}</p> : null}
      <div className="flex flex-wrap gap-x-8 gap-y-2">
        <Item label={T.server} value={s.server} strong />
        <Item label={T.address} value={s.address} />
        <Item label={T.endpoint} value={s.endpoint} />
        <Item label={T.handshake} value={s.handshakeAgoS < 0 ? T.never : fmt(T.ago, { s: s.handshakeAgoS })} />
        <Item label={T.traffic} value={`${bytes(s.rxBytes)} / ${bytes(s.txBytes)}`} />
      </div>
      <p className="text-sm" data-testid="booth-tunnel-outputs">
        {via.length ? fmt(T.some, { n: via.length, total: settings.outputs.length }) : fmt(T.none, { server: s.server })}
      </p>
      {movable.length ? (
        <div className="flex flex-wrap items-center gap-x-3 gap-y-1">
          <Button variant="secondary" size="sm" isPending={moving} onPress={() => void move()} data-testid="booth-tunnel-move">
            <ArrowRightLeft size={14} aria-hidden />{T.move}
          </Button>
          <span className="min-w-0 flex-1 basis-56 text-xs text-[var(--muted)]">{fmt(T.moveHelp, { host: publicHost, server: s.server })}</span>
        </div>
      ) : null}
    </div>
  );
}

function Item({ label, value, strong }: { label: string; value: string; strong?: boolean }) {
  return (
    <span className="flex min-w-0 flex-col">
      <span className="text-xs text-[var(--muted)]">{label}</span>
      <span className={`break-all tabular-nums ${strong ? "font-black" : "font-semibold"}`}>{value}</span>
    </span>
  );
}
