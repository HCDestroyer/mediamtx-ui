import { useCallback, useMemo, useState } from "react";
import { Button, Card, Chip, toast, useOverlayState } from "@heroui/react";
import { CircleDot, Globe, Headphones, Pencil, Plug, Plus, RadioTower, Send, Square, Trash2, TriangleAlert, Unplug, Users, VolumeX } from "lucide-react";
import {
  byPriority, canAddStation, linkError, listenUrl, radioEndpoint, recordError, since, type RadioApi, type RadioEndpoint, type RadioSource, type RadioStationView,
} from "../../core/agent/radio";
import { RowMenu } from "../../components/RowMenu";
import { EmptyView, ErrorView, LoadingView, problemOf } from "../../components/StateViews";
import { fmt } from "../../i18n/es";
import { Confirm, R, errorText, formatName, useLoad } from "./common";
import { ConnectGuide, type GuideStart } from "./ConnectGuide";
import { ListenersOverlay } from "./ListenersOverlay";
import { PageOverlay } from "./PageOverlay";
import { RecordingsOverlay } from "./RecordingsOverlay";
import { StationForm } from "./StationForm";
import { Outputs } from "./StationOutputs";
import { LicenseBanner } from "./LicenseCard";

const S = R.stations;

/** The state of a station as a chip: on the air with a booth, with the waiting audio, off the air or disabled. */
export function stationState(s: RadioStationView): { label: string; color: "success" | "warning" | "danger" | "default" } {
  if (s.disabled) return { label: S.disabled, color: "default" };
  if (!s.live.onAir) return { label: S.offAir, color: "danger" };
  if (s.live.input === "hold") return { label: S.onHold, color: "warning" };
  if (s.live.sources.some((x) => x.onAir && x.silent)) return { label: S.onAirSilent, color: "warning" };
  return { label: S.onAir, color: "success" };
}

/** Formats of the connected booths when they differ: switching between them may cut some players. */
export function mixedFormats(sources: readonly RadioSource[]): string[] {
  const seen = new Set<string>();
  for (const s of sources) if (!s.hold && s.format) seen.add(`${formatName(s.format)}${s.kbps ? ` ${s.kbps}k` : ""}`);
  return seen.size > 1 ? [...seen] : [];
}

export function StationsView({ api, panelUrl }: { api: RadioApi; panelUrl: string }) {
  const { data, error, reload } = useLoad(useCallback(() => api.stations(), [api]), 2000);
  const settings = useLoad(useCallback(() => api.settings(), [api]));
  const license = useLoad(useCallback(() => api.license(), [api]), 15000);
  const canAdd = canAddStation(license.data);
  const [editing, setEditing] = useState<RadioStationView | null>(null);
  const [guide, setGuide] = useState<GuideStart | null>(null);
  const [people, setPeople] = useState<RadioStationView | null>(null);
  const [target, setTarget] = useState<RadioStationView | null>(null);
  const [playing, setPlaying] = useState<string | null>(null);
  const [records, setRecords] = useState<string | null>(null);
  const [page, setPage] = useState<string | null>(null);
  const form = useOverlayState();
  const pageOverlay = useOverlayState();
  const recordsState = useOverlayState();
  const guideState = useOverlayState();
  const peopleState = useOverlayState();
  const del = useOverlayState();
  const paged = data?.find((s) => s.id === page);
  const recorded = data?.find((s) => s.id === records); // from the list, so its state keeps moving while it is open
  const ep = useMemo(() => (settings.data ? radioEndpoint(settings.data, panelUrl) : null), [settings.data, panelUrl]);

  const connect = (start: GuideStart) => { setGuide(start); guideState.open(); };

  const remove = async () => {
    if (!target) return;
    try {
      await api.removeStation(target.id);
      toast.success(S.removed);
      reload();
      license.reload();
    } catch (e) {
      toast.danger(R.failed, { description: errorText(e) });
    }
  };
  const kick = async (s: RadioStationView, input: string) => {
    try {
      await api.kick(s.id, input);
      toast.success(S.kicked);
      reload();
    } catch (e) {
      toast.danger(R.failed, { description: errorText(e) });
    }
  };

  if (error && !data) return <ErrorView title={R.failed} problem={problemOf(error)} onRetry={reload} />;
  return (
    <section className="flex flex-col gap-4">
      <LicenseBanner license={license.data} />
      <div className="flex flex-wrap items-center justify-end gap-2">
        {!canAdd ? <span className="text-sm text-[var(--muted)]">{R.license.full}</span> : null}
        <Button variant="primary" isDisabled={!canAdd} onPress={() => { setEditing(null); form.open(); }} data-testid="radio-add"><Plus size={16} aria-hidden /> {S.add}</Button>
      </div>
      {!data ? <LoadingView label={R.loading} variant="cards" /> : null}
      {data && data.length === 0 ? (
        <EmptyView icon={RadioTower} title={S.empty} text={S.emptyHint}
          action={<Button variant="primary" onPress={() => { setEditing(null); form.open(); }}><Plus size={16} aria-hidden /> {S.add}</Button>} />
      ) : null}
      {data && data.length > 0 ? (
        <ul className="grid gap-4 xl:grid-cols-2" data-testid="radio-stations">
          {data.map((s) => (
            <li key={s.id}>
              <StationCard station={s} ep={ep} playing={playing === s.id}
                onPlay={() => setPlaying(playing === s.id ? null : s.id)}
                onEdit={() => { setEditing(s); form.open(); }}
                onGuide={(more) => connect({ station: s.id, ...more })}
                onPeople={() => { setPeople(s); peopleState.open(); }}
                onRecordings={() => { setRecords(s.id); recordsState.open(); }}
                onPage={() => { setPage(s.id); pageOverlay.open(); }}
                onRemove={() => { setTarget(s); del.open(); }}
                onKick={(input) => void kick(s, input)} />
            </li>
          ))}
        </ul>
      ) : null}
      {form.isOpen ? <StationForm api={api} state={form} station={editing} others={data ?? []}
        transcode={settings.data?.transcode ?? true} onSaved={() => { reload(); license.reload(); }} onCreated={(id) => connect({ station: id })} /> : null}
      {guideState.isOpen && guide && ep ? (
        <ConnectGuide state={guideState} api={api} stations={data ?? []} start={guide} ep={ep} onChanged={reload} />
      ) : null}
      {peopleState.isOpen && people ? <ListenersOverlay api={api} state={peopleState} station={people} /> : null}
      {pageOverlay.isOpen && paged && ep ? (
        <PageOverlay state={pageOverlay} station={paged} ep={ep} onEdit={() => { pageOverlay.close(); setEditing(paged); form.open(); }} />
      ) : null}
      {recordsState.isOpen && recorded ? <RecordingsOverlay api={api} state={recordsState} station={recorded} panelUrl={panelUrl} /> : null}
      <Confirm state={del} title={fmt(S.removeTitle, { name: target?.name ?? "" })} body={S.removeText} action={S.remove} onConfirm={() => void remove()} />
    </section>
  );
}

function StationCard({ station: s, ep, playing, onPlay, onEdit, onGuide, onPeople, onRecordings, onPage, onRemove, onKick }: {
  station: RadioStationView; ep: RadioEndpoint | null; playing: boolean; onPlay: () => void; onEdit: () => void; onGuide: (more?: Partial<GuideStart>) => void;
  onPeople: () => void; onRecordings: () => void; onPage: () => void; onRemove: () => void; onKick: (input: string) => void;
}) {
  const state = stationState(s);
  const mixed = mixedFormats(s.live.sources);
  return (
    <Card className="h-full" data-testid={`radio-station-${s.id}`}>
      <Card.Header className="flex flex-row flex-wrap items-start gap-3">
        <span aria-hidden className={`grid size-11 shrink-0 place-items-center rounded-2xl ${s.live.onAir ? "bg-[var(--accent-soft)] text-[var(--accent-soft-foreground)]" : "bg-[var(--surface-secondary)] text-[var(--muted)]"}`}>
          <RadioTower size={22} />
        </span>
        <div className="min-w-0 flex-1 basis-40">
          <Card.Title className="break-words">{s.name}</Card.Title>
          <Card.Description className="break-all">/{s.id}{s.genre ? ` · ${s.genre}` : ""}</Card.Description>
        </div>
        {s.recording?.active ? <Chip size="sm" variant="soft" color="danger" data-testid={`radio-recording-${s.id}`}><CircleDot size={12} aria-hidden /> {S.recording}</Chip> : null}
        <Chip size="sm" variant="soft" color={state.color} data-testid={`radio-state-${s.id}`}>{state.label}</Chip>
        <RowMenu label={fmt(S.menu, { name: s.name })} actions={[
          { id: "edit", label: S.edit, icon: Pencil, onAction: onEdit },
          { id: "people", label: S.people, icon: Users, onAction: onPeople },
          { id: "recordings", label: S.recordings, icon: CircleDot, onAction: onRecordings },
          { id: "page", label: S.page, icon: Globe, onAction: onPage },
          { id: "remove", label: S.remove, icon: Trash2, danger: true, onAction: onRemove },
        ]} />
      </Card.Header>
      <Card.Content className="flex flex-col gap-4">
        <div className="flex flex-col gap-0.5">
          <span className="text-xs font-medium text-[var(--muted)]">{S.nowPlaying}</span>
          <span className="break-words text-lg font-semibold" data-testid={`radio-title-${s.id}`}>{s.live.onAir ? (s.live.title || S.noTitle) : "—"}</span>
          <span className="text-sm text-[var(--muted)]">
            {fmt(S.listeners, { n: s.live.listeners })} · {fmt(S.peak, { n: s.live.peak })}
            {s.live.format ? ` · ${fmt(S.format, { format: formatName(s.live.format), kbps: s.live.kbps ?? "?" })}` : ""}
          </span>
        </div>
        <Layers station={s} onKick={onKick} onGuide={onGuide} />
        <Outputs station={s} ep={ep} />
        <Forwards station={s} />
        {mixed.length ? (
          <p className="flex items-start gap-2 text-sm text-[var(--warning)]"><TriangleAlert size={16} aria-hidden className="mt-0.5 shrink-0" /> {fmt(S.mixedFormats, { list: mixed.join(", ") })}</p>
        ) : null}
        {s.recording?.error ? (
          <p className="flex items-start gap-2 text-sm text-[var(--danger)]"><TriangleAlert size={16} aria-hidden className="mt-0.5 shrink-0" /> <span className="min-w-0 break-words">{fmt(S.recordFailing, { error: recordError(s.recording.error) })}</span></p>
        ) : null}
        {playing && ep ? (
          // A plain player is enough to check the station by ear; it is the one element HeroUI does not cover.
          <audio src={listenUrl(ep, s.listenPath)} autoPlay controls className="w-full" data-testid={`radio-player-${s.id}`} />
        ) : null}
        <div className="flex flex-wrap gap-2">
          <Button variant="primary" onPress={() => onGuide()} data-testid={`radio-guide-${s.id}`}><Plug size={16} aria-hidden /> {S.connect}</Button>
          <Button variant="secondary" onPress={onPlay} isDisabled={!s.live.onAir || !ep}>
            {playing ? <Square size={16} aria-hidden /> : <Headphones size={16} aria-hidden />} {playing ? S.stopListen : S.listen}
          </Button>
          <Button variant="ghost" onPress={onPeople}><Users size={16} aria-hidden /> {S.people}</Button>
          <Button variant="ghost" onPress={onRecordings} data-testid={`radio-recordings-${s.id}`}><CircleDot size={16} aria-hidden /> {S.recordings}</Button>
          <Button variant="ghost" onPress={onPage} data-testid={`radio-page-${s.id}`}><Globe size={16} aria-hidden /> {S.page}</Button>
        </div>
      </Card.Content>
    </Card>
  );
}

/** The station's inputs as layers, highest priority first, with the waiting audio at the bottom. */
function Layers({ station: s, onKick, onGuide }: { station: RadioStationView; onKick: (input: string) => void; onGuide: (more?: Partial<GuideStart>) => void }) {
  const sourceOf = (id: string) => s.live.sources.find((x) => !x.hold && x.input === id);
  const holdOn = s.live.input === "hold";
  return (
    <div className="flex flex-col gap-2">
      <div>
        <span className="text-sm font-semibold">{S.layers}</span>
        <p className="text-xs text-[var(--muted)]">{S.layersHelp}</p>
      </div>
      <ol className="flex flex-col gap-1.5">
        {byPriority(s.inputs).map((input) => {
          const src = sourceOf(input.id);
          const onAir = Boolean(src?.onAir);
          const status = onAir ? S.layerOnAir : src ? (src.alive ? S.layerReady : S.layerStalled) : S.layerOff;
          const color = onAir ? "success" : src ? (src.alive ? "accent" : "warning") : "default";
          const link = input.url ? s.links?.[`in/${input.id}`] : undefined;
          const failing = link && !link.connected && link.error ? fmt(S.relayFailing, { error: linkError(link.error) }) : "";
          const quiet = src?.silent ? (src.silentSince ? fmt(S.silentFor, { t: since(src.silentSince) }) : S.layerSilent) : "";
          return (
            <li key={input.id} className={`flex flex-wrap items-center gap-x-3 gap-y-1 rounded-xl border px-3 py-2 ${onAir ? "border-[var(--success)] bg-[color-mix(in_oklab,var(--success)_10%,transparent)]" : "border-[var(--border)]"}`}
              data-testid={`radio-layer-${s.id}-${input.id}`}>
              <span className="min-w-0 flex-1 basis-32">
                <span className="block break-words font-medium">{input.name || input.id}</span>
                <span className="block text-xs text-[var(--muted)]">
                  {fmt(S.priority, { n: input.priority })}
                  {input.url ? ` · ${fmt(S.relay, { host: hostOf(input.url) })}` : ""}
                  {src ? ` · ${fmt(S.for, { t: since(src.since) })}${src.addr ? ` · ${fmt(S.from, { addr: src.addr })}` : ""}` : ""}
                  {src?.format ? ` · ${formatName(src.format)}${src.kbps ? ` ${src.kbps} kbps` : ""}` : ""}
                  {src?.agent === "SRT" ? " · SRT" : ""}
                </span>
                {quiet ? <span className="flex items-center gap-1 text-xs text-[var(--warning)]"><VolumeX size={12} aria-hidden /> {quiet}</span> : null}
                {failing ? <span className="block break-words text-xs text-[var(--warning)]" data-testid={`radio-relay-error-${s.id}-${input.id}`}>{failing}</span> : null}
              </span>
              {src?.silent ? <Chip size="sm" variant="soft" color="warning" data-testid={`radio-silent-${s.id}-${input.id}`}>{S.layerSilent}</Chip> : null}
              <Chip size="sm" variant="soft" color={color}>{status}</Chip>
              {src ? (
                <Button size="sm" variant="ghost" onPress={() => onKick(input.id)} aria-label={`${S.kick} ${input.name || input.id}`}>
                  <Unplug size={14} aria-hidden /> {S.kick}
                </Button>
              ) : !input.url ? (
                <Button size="sm" variant="ghost" onPress={() => onGuide({ booth: input.id })} aria-label={fmt(S.connectBooth, { name: input.name || input.id })}
                  data-testid={`radio-connect-${s.id}-${input.id}`}>
                  <Plug size={14} aria-hidden /> {S.connectShort}
                </Button>
              ) : null}
            </li>
          );
        })}
        <li className={`flex flex-wrap items-center gap-x-3 gap-y-1 rounded-xl border border-dashed px-3 py-2 ${holdOn ? "border-[var(--warning)] bg-[color-mix(in_oklab,var(--warning)_10%,transparent)]" : "border-[var(--border)]"}`}
          data-testid={`radio-layer-${s.id}-hold`}>
          <span className="min-w-0 flex-1 basis-32">
            <span className="block font-medium">{S.holdLayer}</span>
            <span className="block break-words text-xs text-[var(--muted)]">{holdText(s)}</span>
          </span>
          {s.holds?.length ? <Chip size="sm" variant="soft" color={holdOn ? "warning" : "default"}>{holdOn ? S.layerOnAir : S.layerReady}</Chip> : null}
        </li>
      </ol>
      {s.inputs.length < 20 ? (
        <Button size="sm" variant="ghost" className="self-start" onPress={() => onGuide({ adding: true })} data-testid={`radio-add-booth-${s.id}`}>
          <Plus size={14} aria-hidden /> {R.form.addInput}
        </Button>
      ) : null}
    </div>
  );
}

function holdText(s: RadioStationView): string {
  const n = s.holds?.length ?? 0;
  if (!n) return S.holdNone;
  const what = n === 1 ? s.holds?.[0]?.name ?? "" : fmt(S.holdMany, { n });
  return s.holdTitle ? `${what} · «${s.holdTitle}»` : what;
}

function hostOf(url: string): string {
  try {
    return new URL(url).host;
  } catch {
    return url;
  }
}

/** Where the station's audio is pushed, and how each destination is doing. */
function Forwards({ station: s }: { station: RadioStationView }) {
  if (!s.forwards?.length) return null;
  return (
    <div className="flex flex-col gap-1.5" data-testid={`radio-forwards-${s.id}`}>
      <span className="text-sm font-semibold">{S.forwards}</span>
      <ul className="flex flex-col gap-1.5">
        {s.forwards.map((fw) => {
          const st = s.links?.[`fw/${fw.id}`];
          const [label, color] = fw.disabled ? [S.forwardOff, "default" as const]
            : st?.connected ? [S.forwardOn, "success" as const]
            : st?.error ? [S.forwardFailing, "warning" as const]
            : [S.forwardWaiting, "default" as const];
          return (
            <li key={fw.id} className="flex flex-wrap items-center gap-x-3 gap-y-1 rounded-xl border border-[var(--border)] px-3 py-2">
              <Send size={14} aria-hidden className="shrink-0 text-[var(--muted)]" />
              <span className="min-w-0 flex-1 basis-40">
                <span className="block break-words font-medium">{fw.name || hostOf(fw.url)}</span>
                <span className="block break-all text-xs text-[var(--muted)]">
                  {fw.url}{st?.connected && st.since ? ` · ${fmt(S.for, { t: since(st.since) })}` : ""}
                </span>
                {!fw.disabled && !st?.connected && st?.error ? <span className="block break-words text-xs text-[var(--warning)]">{linkError(st.error)}</span> : null}
              </span>
              <Chip size="sm" variant="soft" color={color} data-testid={`radio-forward-state-${s.id}-${fw.id}`}>{label}</Chip>
            </li>
          );
        })}
      </ul>
    </div>
  );
}
