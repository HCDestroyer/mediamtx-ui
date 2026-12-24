import { useEffect, useRef, useState } from "react";
import { Button, Card, Chip, toast } from "@heroui/react";
import { Smartphone } from "lucide-react";
import { SwitchField } from "../components/SwitchField";
import { boothRemote } from "../i18n/es/boothRemote";
import { api, minutes, type PairView, type PhoneView, type RemoteView } from "./api";
import { B, errorText, fmt, usePoll } from "./common";
import { ConfirmRemove } from "./ConfirmRemove";

const R = boothRemote.card;
/** A phone that asked something this recently is connected: it asks several times a second. */
const NOW = 6000;

/** The phones that drive this booth: on or off, pair one with a QR, and take one out. */
export function RemoteCard() {
  const remote = usePoll(api.remote, 1500);
  const [busy, setBusy] = useState(false);
  const [removing, setRemoving] = useState<PhoneView | null>(null);
  const v = remote.data;
  const run = async (f: () => Promise<RemoteView>) => {
    setBusy(true);
    try {
      await f();
    } catch (e) {
      toast.danger(B.failed, { description: errorText(e) });
    } finally {
      setBusy(false);
      remote.reload();
    }
  };
  // The code goes away when a phone uses it: say which one it was.
  const count = useRef<number | null>(null);
  useEffect(() => {
    if (!v) return;
    const last = v.phones[v.phones.length - 1];
    if (count.current !== null && v.phones.length > count.current && last) toast.success(fmt(R.paired, { name: last.name }));
    count.current = v.phones.length;
  }, [v]);
  if (!v?.supported) return null;
  return (
    <Card data-testid="booth-remote">
      <Card.Header>
        <Card.Title>{R.title}</Card.Title>
        <Card.Description>{R.help}</Card.Description>
      </Card.Header>
      <Card.Content className="flex flex-col gap-4">
        <SwitchField label={R.on} help={R.onHelp} isSelected={v.on} isPending={busy} onChange={(on) => void run(() => api.setRemote(on))} />
        {v.error ? <p role="alert" className="break-words text-sm text-[var(--danger)]">{fmt(R.failed, { error: v.error })}</p> : null}
        {v.running && v.pair ? <Pairing pair={v.pair} address={`${v.addresses[0] ?? "—"}:${v.port}`} onClose={() => void run(api.remotePairClose)} /> : null}
        {v.running && !v.pair ? (
          <Button variant="primary" className="self-start" isPending={busy} onPress={() => void run(api.remotePair)} data-testid="booth-remote-pair">
            <Smartphone size={16} aria-hidden />{R.pair}
          </Button>
        ) : null}
        {v.on ? (
          <div className="flex flex-col gap-2">
            <h3 className="text-sm font-semibold">{R.phones}</h3>
            {v.phones.length === 0 ? <p className="text-sm text-[var(--muted)]">{R.none}</p> : (
              <ul className="flex flex-col gap-1" data-testid="booth-remote-phones">
                {v.phones.map((p) => (
                  <li key={p.id} className="flex flex-wrap items-center gap-2 rounded-lg bg-[var(--surface-secondary)] px-3 py-1.5">
                    <Smartphone size={14} aria-hidden className="shrink-0 text-[var(--muted)]" />
                    <span className="min-w-0 flex-1 break-words text-sm font-medium">{p.name}</span>
                    {p.seen && Date.now() - Date.parse(p.seen) < NOW ? <Chip size="sm" color="success" variant="soft">{R.connected}</Chip>
                      : <span className="text-xs text-[var(--muted)]">{fmt(R.added, { date: new Date(p.added).toLocaleDateString("es") })}</span>}
                    <Button size="sm" variant="ghost" onPress={() => setRemoving(p)}>{R.remove}</Button>
                  </li>
                ))}
              </ul>
            )}
          </div>
        ) : null}
        {removing ? <ConfirmRemove title={fmt(R.removeTitle, { name: removing.name })} text={R.removeBody} action={R.remove}
          onConfirm={() => void run(() => api.removePhone(removing.id))} onClose={() => setRemoving(null)} /> : null}
      </Card.Content>
    </Card>
  );
}

function Pairing({ pair, address, onClose }: { pair: PairView; address: string; onClose: () => void }) {
  const [qr, setQr] = useState("");
  const [now, setNow] = useState(Date.now());
  useEffect(() => {
    let gone = false;
    void import("qrcode").then((q) => q.toString(pair.link, { type: "svg", margin: 1, width: 208 })).then((svg) => { if (!gone) setQr(svg); });
    return () => { gone = true; };
  }, [pair.link]);
  useEffect(() => {
    const t = setInterval(() => setNow(Date.now()), 1000);
    return () => clearInterval(t);
  }, []);
  return (
    <div className="flex flex-wrap items-center gap-5 rounded-2xl bg-[var(--surface-secondary)] p-4" data-testid="booth-remote-pairing">
      <div className="size-56 shrink-0 rounded-xl bg-white p-2" role="img" aria-label={R.qr} dangerouslySetInnerHTML={{ __html: qr }} />
      <div className="flex min-w-0 flex-1 basis-64 flex-col gap-3 text-sm">
        <p className="font-semibold">{R.scan}</p>
        <p className="text-[var(--muted)]">{R.typed}</p>
        <dl className="grid grid-cols-[auto_minmax(0,1fr)] gap-x-3 gap-y-1">
          <dt className="text-[var(--muted)]">{R.address}</dt><dd className="break-all font-mono font-semibold" data-testid="booth-remote-address">{address}</dd>
          <dt className="text-[var(--muted)]">{R.code}</dt><dd className="font-mono text-base font-bold tracking-wider" data-testid="booth-remote-code">{pair.code}</dd>
        </dl>
        <p className="text-xs text-[var(--muted)]">{fmt(R.left, { t: minutes((Date.parse(pair.until) - now) / 1000) })}</p>
        <Button size="sm" variant="ghost" className="self-start" onPress={onClose}>{R.close}</Button>
      </div>
    </div>
  );
}
