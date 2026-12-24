import { useState } from "react";
import { Button, Card, ToggleButton, toast, type UseOverlayStateReturn } from "@heroui/react";
import { KeyRound } from "lucide-react";
import { encoderSetup, hasHls, listenUrl, byPriority, phoneLink, type EncoderKind, type RadioEndpoint, type RadioInput, type RadioStationView } from "../../core/agent/radio";
import { Choice } from "../../components/Choice";
import { QrImage } from "../../components/QrImage";
import { ResponsiveOverlay } from "../../components/ResponsiveOverlay";
import { fmt } from "../../i18n/es";
import { CopyRow, errorText, R } from "./common";

const G = R.guide;
type Kind = EncoderKind | "phone";
const KINDS: Kind[] = ["phone", "zara", "butt", "radioboss", "mixxx", "srt", "ffmpeg"];

/** What to type into each encoder program for one input of the station, and the address to give TuneIn. */
export function ConnectGuide({ state, station, ep, onRekey }: {
  state: UseOverlayStateReturn; station: RadioStationView; ep: RadioEndpoint; onRekey: () => Promise<void>;
}) {
  const [sure, setSure] = useState(false);
  const [rekeying, setRekeying] = useState(false);
  const rekey = async () => {
    if (!sure) {
      setSure(true);
      return;
    }
    setRekeying(true);
    try {
      await onRekey();
    } catch (e) {
      toast.danger(R.failed, { description: errorText(e) });
    } finally {
      setRekeying(false);
      setSure(false);
    }
  };
  const inputs = byPriority(station.inputs);
  const [inputId, setInputId] = useState(inputs[0]?.id ?? "");
  const [kind, setKind] = useState<Kind>("zara");
  const input = inputs.find((i) => i.id === inputId) ?? inputs[0];
  const setup = input && kind !== "phone" ? encoderSetup(kind, ep, station.id, input) : null;
  const url = listenUrl(ep, station.listenPath);
  return (
    <ResponsiveOverlay state={state} size="xl" title={fmt(G.title, { name: station.name })} cancel={G.close} footer={null}>
      <div className="flex flex-col gap-5" data-testid="radio-guide">
        {inputs.length > 1 ? (
          <div className="flex flex-col gap-2">
            <span className="text-sm font-semibold">{G.input}</span>
            <Choice value={inputId} onChange={setInputId} aria-label={G.input} className="flex flex-wrap gap-2">
              {inputs.map((i) => <ToggleButton key={i.id} id={i.id}>{i.name || i.id}</ToggleButton>)}
            </Choice>
          </div>
        ) : null}
        <div className="flex flex-col gap-2">
          <span className="text-sm font-semibold">{G.program}</span>
          <Choice value={kind} onChange={setKind} aria-label={G.program} className="flex flex-wrap gap-2">
            {KINDS.map((k) => <ToggleButton key={k} id={k} data-testid={`radio-guide-${k}`}>{G.programs[k]}</ToggleButton>)}
          </Choice>
          <p className="text-sm text-[var(--muted)]">{G.hints[kind]}</p>
          {kind === "zara" && !ep.shoutcastPort ? <p className="text-sm text-[var(--warning)]">{G.shoutcastOff}</p> : null}
          {kind === "srt" && !ep.srtPort ? <p className="text-sm text-[var(--warning)]">{G.srtOff}</p> : null}
        </div>
        {setup && !(kind === "srt" && !ep.srtPort) ? (
          <Card>
            <Card.Content className="grid gap-3 sm:grid-cols-2">
              <CopyRow label={G.type} value={setup.type} mono={false} />
              {setup.url ? <div className="sm:col-span-2"><CopyRow label={G.srtUrl} value={setup.url} testId="radio-guide-srt" /></div> : null}
              {setup.streamId ? <CopyRow label={G.streamId} value={setup.streamId} /> : null}
              <CopyRow label={G.host} value={setup.host} testId="radio-guide-host" />
              <CopyRow label={G.port} value={String(setup.port)} testId="radio-guide-port" />
              {setup.mount ? <CopyRow label={G.mount} value={setup.mount} testId="radio-guide-mount" /> : null}
              {setup.user ? <CopyRow label={G.user} value={setup.user} /> : null}
              <CopyRow label={G.password} value={setup.password} testId="radio-guide-password" />
              <div className="sm:col-span-2"><CopyRow label={G.format} value={G.formatValue} mono={false} /></div>
              {setup.command ? <div className="sm:col-span-2"><CopyRow label={G.command} value={setup.command} /></div> : null}
            </Card.Content>
          </Card>
        ) : null}
        {kind === "phone" && input ? <PhoneGuide ep={ep} station={station} input={input} /> : null}
        <section className="flex flex-col gap-3">
          <div>
            <h3 className="font-semibold">{G.listenTitle}</h3>
            <p className="text-xs text-[var(--muted)]">{G.listenHelp}</p>
          </div>
          <CopyRow label={G.listenUrl} value={url} testId="radio-guide-url" />
          <div className="grid gap-3 sm:grid-cols-2">
            <CopyRow label={`${G.playlists} (M3U)`} value={`${url}.m3u`} />
            <CopyRow label={`${G.playlists} (PLS)`} value={`${url}.pls`} />
          </div>
          {hasHls(station) ? (
            <div className="flex flex-col gap-1">
              <CopyRow label={G.hls} value={`${url}.m3u8`} testId="radio-guide-hls" />
              <p className="text-xs text-[var(--muted)]">{G.hlsHelp}</p>
            </div>
          ) : null}
          {station.shortUrl ? <p className="text-xs text-[var(--warning)]">{fmt(G.shortOn, { url: listenUrl(ep, station.id) })}</p> : null}
          {station.public ? <CopyRow label={G.status} value={`${ep.url}/status-json.xsl`} /> : <p className="text-xs text-[var(--muted)]">{G.privateHelp}</p>}
          <div className="flex flex-wrap items-center gap-2">
            <Button variant="ghost" onPress={() => window.open(url, "_blank", "noopener")}>{R.stations.listen}</Button>
            <Button variant={sure ? "danger" : "ghost"} isPending={rekeying} onPress={() => void rekey()} data-testid="radio-guide-rekey">
              <KeyRound size={16} aria-hidden />{sure ? G.rekeySure : G.rekey}
            </Button>
            <span className="min-w-0 flex-1 basis-56 text-xs text-[var(--muted)]">{G.rekeyHelp}</span>
          </div>
        </section>
      </div>
    </ResponsiveOverlay>
  );
}

/** The QR the phone app reads, and the same to type. */
function PhoneGuide({ ep, station, input }: { ep: RadioEndpoint; station: RadioStationView; input: RadioInput }) {
  return (
    <Card data-testid="radio-guide-phone-card">
      <Card.Content className="flex flex-wrap items-start gap-5">
        <QrImage text={phoneLink(ep, station, input)} label={G.phoneQr} testId="radio-guide-qr" />
        <div className="flex min-w-0 flex-1 basis-64 flex-col gap-3">
          <p className="font-semibold">{G.phoneScan}</p>
          <p className="text-sm text-[var(--warning)]">{fmt(G.phoneSecret, { name: input.name || input.id })}</p>
          <p className="text-sm text-[var(--muted)]">{G.phoneTyped}</p>
          <CopyRow label={G.host} value={ep.direct.replace(/^http:\/\//, "")} testId="radio-guide-host" />
          <CopyRow label={G.mount} value={station.id} testId="radio-guide-mount" />
          <CopyRow label={G.password} value={input.password} testId="radio-guide-password" />
          {station.inputs.length === 1 ? <p className="text-sm text-[var(--muted)]">{G.phoneOver}</p> : null}
        </div>
      </Card.Content>
    </Card>
  );
}
