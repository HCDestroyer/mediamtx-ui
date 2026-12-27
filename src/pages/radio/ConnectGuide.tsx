import { useState, type ReactNode } from "react";
import { Button, Card, Chip, Label, ListBox, Select, Spinner, ToggleButton, toast, type UseOverlayStateReturn } from "@heroui/react";
import { KeyRound, Plus } from "lucide-react";
import {
  encoderSetup, hasHls, listenUrl, phoneLink, type EncoderKind, type RadioApi, type RadioEndpoint, type RadioInput, type RadioStationView,
} from "../../core/agent/radio";
import { boothName, boothState, cabinaAddress, pick } from "../../core/agent/radioConnect";
import { Choice } from "../../components/Choice";
import { QrImage } from "../../components/QrImage";
import { ResponsiveOverlay } from "../../components/ResponsiveOverlay";
import { fmt } from "../../i18n/es";
import { AddBooth } from "./AddBooth";
import { More } from "../../components/More";
import { CopyRow, errorText, R } from "./common";

const G = R.guide;
type Kind = EncoderKind | "pc" | "phone";
const KINDS: Kind[] = ["pc", "phone", "zara", "butt", "radioboss", "mixxx", "srt", "ffmpeg"];
const STATE_COLOR = { waiting: "default", onAir: "success", ready: "accent", stalled: "warning" } as const;

/** Where the connect screen opens: a station, one of its booths, or the form for a new one. */
export interface GuideStart {
  station: string;
  booth?: string;
  adding?: boolean;
}

/**
 * How to connect a booth: which one, with which program, and what to type there. It reads the stations as they are now,
 * so a booth made a moment ago is there, and its state says when it arrives.
 */
export function ConnectGuide({ state, api, stations, start, ep, onChanged }: {
  state: UseOverlayStateReturn; api: RadioApi; stations: readonly RadioStationView[]; start: GuideStart; ep: RadioEndpoint; onChanged: () => void;
}) {
  const [stationId, setStationId] = useState(start.station);
  const [boothId, setBoothId] = useState(start.booth ?? "");
  const [adding, setAdding] = useState(Boolean(start.adding));
  const [kind, setKind] = useState<Kind>("pc");
  const { station, booth, booths } = pick(stations, stationId, boothId);
  // Once shown, a booth stays chosen: another one added above it meanwhile does not change the details on screen.
  if (!boothId && booth) setBoothId(booth.id);
  const choose = (id: string) => { setBoothId(id); setAdding(false); };
  const changeStation = (id: string) => { setStationId(id); setBoothId(""); setAdding(false); };
  const open = station && (adding || booths.length === 0);
  return (
    <ResponsiveOverlay state={state} size="xl" title={fmt(G.title, { name: station?.name ?? stationId })} cancel={G.close} footer={null}>
      <div className="flex flex-col gap-5" data-testid="radio-guide">
        {stations.length > 1 ? (
          <Select selectedKey={stationId} onSelectionChange={(k) => k !== null && changeStation(String(k))} className="w-full sm:max-w-sm" data-testid="radio-guide-station">
            <Label>{G.station}</Label>
            <Select.Trigger><Select.Value className="min-w-0 truncate" /><Select.Indicator /></Select.Trigger>
            <Select.Popover>
              <ListBox>
                {stations.map((s) => <ListBox.Item key={s.id} id={s.id} textValue={s.name}>{s.name}<ListBox.ItemIndicator /></ListBox.Item>)}
              </ListBox>
            </Select.Popover>
          </Select>
        ) : null}
        {!station ? <Waiting /> : (
          <>
            <Step title={G.input}>
              <div className="flex flex-wrap items-center gap-2">
                {booths.length ? (
                  <Choice value={adding ? null : (booth?.id ?? null)} onChange={choose} aria-label={G.input} className="flex flex-wrap justify-start gap-2">
                    {booths.map((i) => <ToggleButton key={i.id} id={i.id} data-testid={`radio-guide-booth-${i.id}`}>{boothName(i)}</ToggleButton>)}
                  </Choice>
                ) : null}
                {!open && station.inputs.length < 20 ? (
                  <Button variant="ghost" onPress={() => setAdding(true)} data-testid="radio-guide-add"><Plus size={16} aria-hidden /> {R.form.addInput}</Button>
                ) : null}
              </div>
              {booths.length === 0 ? <p className="text-sm text-[var(--muted)]">{G.noBooths}</p> : null}
              {station.disabled ? <p className="text-sm text-[var(--warning)]">{G.stationOff}</p> : null}
            </Step>
            {open ? (
              <AddBooth api={api} station={station} onCancel={booths.length ? () => setAdding(false) : undefined}
                onAdded={(id) => { choose(id); onChanged(); }} />
            ) : booth ? (
              <>
                <Step title={G.program}>
                  <Choice value={kind} onChange={setKind} aria-label={G.program} className="flex flex-wrap justify-start gap-2">
                    {KINDS.map((k) => <ToggleButton key={k} id={k} data-testid={`radio-guide-${k}`}>{G.programs[k]}</ToggleButton>)}
                  </Choice>
                </Step>
                <Step title={fmt(G.details, { name: boothName(booth) })} aside={<Arrival station={station} booth={booth} />}>
                  {kind === "pc" ? <CabinaGuide ep={ep} station={station} booth={booth} />
                    : kind === "phone" ? <PhoneGuide ep={ep} station={station} booth={booth} />
                    : <EncoderGuide kind={kind} ep={ep} station={station} booth={booth} />}
                </Step>
              </>
            ) : <Waiting />}
            <Listen api={api} station={station} ep={ep} onChanged={onChanged} />
          </>
        )}
      </div>
    </ResponsiveOverlay>
  );
}

function Step({ title, aside, children }: { title: string; aside?: ReactNode; children: ReactNode }) {
  return (
    <section className="flex flex-col gap-2">
      <div className="flex flex-wrap items-center gap-x-3 gap-y-1">
        <h3 className="min-w-0 break-words text-sm font-semibold">{title}</h3>
        {aside}
      </div>
      {children}
    </section>
  );
}

function Waiting() {
  return <p className="flex items-center gap-2 text-sm text-[var(--muted)]" data-testid="radio-guide-waiting"><Spinner size="sm" /> {G.loading}</p>;
}

/** Whether the booth being connected has arrived. */
function Arrival({ station, booth }: { station: RadioStationView; booth: RadioInput }) {
  const s = boothState(station, booth);
  return <Chip size="sm" variant="soft" color={STATE_COLOR[s]} data-testid="radio-guide-state">{G.states[s]}</Chip>;
}

/** Nodo Radio Cabina on a PC: one address with everything in it. */
function CabinaGuide({ ep, station, booth }: { ep: RadioEndpoint; station: RadioStationView; booth: RadioInput }) {
  const address = cabinaAddress(ep, station, booth);
  return (
    <Card>
      <Card.Content className="flex flex-col gap-4">
        <ol className="flex list-decimal flex-col gap-3 pl-5 text-sm marker:font-semibold">
          <li>{G.pcOpen}</li>
          <li>
            <span className="mb-2 block">{G.pcPaste}</span>
            <CopyRow label={G.pcAddress} value={address.main} testId="radio-guide-address" />
          </li>
          <li>{G.pcStart}</li>
        </ol>
        <p className="text-xs text-[var(--warning)]">{fmt(G.secret, { name: boothName(booth) })}</p>
        {address.other ? (
          <More title={G.pcOther} testId="radio-guide-other">
            <p className="text-sm text-[var(--muted)]">{G.pcOtherHelp}</p>
            <CopyRow label={G.pcAddress} value={address.other} testId="radio-guide-address-icecast" />
          </More>
        ) : null}
      </Card.Content>
    </Card>
  );
}

/** The QR the phone app reads, and the same to type. */
function PhoneGuide({ ep, station, booth }: { ep: RadioEndpoint; station: RadioStationView; booth: RadioInput }) {
  return (
    <Card data-testid="radio-guide-phone-card">
      <Card.Content className="flex flex-wrap items-start gap-5">
        <QrImage text={phoneLink(ep, station, booth)} label={G.phoneQr} testId="radio-guide-qr" />
        <div className="flex min-w-0 flex-1 basis-64 flex-col gap-3">
          <p className="text-sm text-[var(--muted)]">{G.hints.phone}</p>
          <p className="font-semibold">{G.phoneScan}</p>
          <p className="text-xs text-[var(--warning)]">{fmt(G.secret, { name: boothName(booth) })}</p>
          <More title={G.phoneTyped} testId="radio-guide-typed">
            <p className="text-sm text-[var(--muted)]">{G.phoneTypedHelp}</p>
            <CopyRow label={G.host} value={ep.direct.replace(/^http:\/\//, "")} testId="radio-guide-host" />
            <CopyRow label={G.mount} value={station.id} testId="radio-guide-mount" />
            <CopyRow label={G.password} value={booth.password} testId="radio-guide-password" />
          </More>
        </div>
      </Card.Content>
    </Card>
  );
}

/** What any other program asks for, in its own words. */
function EncoderGuide({ kind, ep, station, booth }: { kind: EncoderKind; ep: RadioEndpoint; station: RadioStationView; booth: RadioInput }) {
  const setup = encoderSetup(kind, ep, station.id, booth);
  if (kind === "srt" && !ep.srtPort) return <p className="text-sm text-[var(--warning)]">{G.srtOff}</p>;
  return (
    <>
      <p className="text-sm text-[var(--muted)]">{G.hints[kind]}</p>
      {kind === "zara" && !ep.shoutcastPort ? <p className="text-sm text-[var(--warning)]">{G.shoutcastOff}</p> : null}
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
    </>
  );
}

/** The addresses to give listeners: not needed to connect a booth, so they wait folded. */
function Listen({ api, station, ep, onChanged }: { api: RadioApi; station: RadioStationView; ep: RadioEndpoint; onChanged: () => void }) {
  const [sure, setSure] = useState(false);
  const [rekeying, setRekeying] = useState(false);
  const url = listenUrl(ep, station.listenPath);
  const rekey = async () => {
    if (!sure) {
      setSure(true);
      return;
    }
    setRekeying(true);
    try {
      await api.rekey(station.id);
      onChanged();
      toast.success(G.rekeyed);
    } catch (e) {
      toast.danger(R.failed, { description: errorText(e) });
    } finally {
      setRekeying(false);
      setSure(false);
    }
  };
  return (
    <div className="border-t border-[var(--border)] pt-4">
      <More title={G.listenTitle} testId="radio-guide-listen">
        <p className="text-xs text-[var(--muted)]">{G.listenHelp}</p>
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
      </More>
    </div>
  );
}
