import { useCallback, useRef, useState } from "react";
import { Button, Chip, toast, useOverlayState, type UseOverlayStateReturn } from "@heroui/react";
import { ChevronDown, ChevronRight, CircleDot, Download, HardDrive, Play, Square, Trash2, TriangleAlert } from "lucide-react";
import {
  RECORD_DAYS, recordError, recordedSpan, recordingUrl, type RadioApi, type RadioRecordedDay, type RadioRecordedFile, type RadioStationView,
} from "../../core/agent/radio";
import { humanBytes } from "../../core/agent/service";
import { ResponsiveOverlay } from "../../components/ResponsiveOverlay";
import { EmptyView, ErrorView, LoadingView, problemOf } from "../../components/StateViews";
import { fmt } from "../../i18n/es";
import { Confirm, R, errorText, useLoad } from "./common";

const G = R.recordings;

function dayName(day: string): string {
  const s = new Date(`${day}T12:00:00`).toLocaleDateString("es", { weekday: "long", day: "numeric", month: "long", year: "numeric" });
  return s.charAt(0).toUpperCase() + s.slice(1);
}

/** "3 h 25 min" */
function long(seconds: number): string {
  const min = Math.round(seconds / 60);
  if (min < 1) return `${Math.round(seconds)} s`;
  const h = Math.floor(min / 60);
  return h ? `${h} h${min % 60 ? ` ${min % 60} min` : ""}` : `${min} min`;
}

function spanOf(f: RadioRecordedFile): string {
  return fmt(G.span, recordedSpan(f));
}

interface Heard { day: string; file: RadioRecordedFile; url: string }

/** The recordings of a station's air: by day, each hour to listen to, download or delete. */
export function RecordingsOverlay({ api, state, station, panelUrl }: {
  api: RadioApi; state: UseOverlayStateReturn; station: RadioStationView; panelUrl: string;
}) {
  const { data, error, reload } = useLoad(useCallback(() => api.recordings(station.id), [api, station.id]), 10000);
  const [open, setOpen] = useState<string | null | undefined>(undefined);
  const [heard, setHeard] = useState<Heard | null>(null);
  const [target, setTarget] = useState<{ day: string; file?: RadioRecordedFile } | null>(null);
  const [version, setVersion] = useState(0);
  const confirm = useOverlayState();
  const content = useRef<HTMLDivElement>(null);
  // The newest day starts open; null is every day closed.
  const shown = open === undefined ? data?.days[0]?.day ?? null : open;

  const ask = (day: string, file?: RadioRecordedFile) => { setTarget({ day, file }); confirm.open(); };
  const remove = async () => {
    if (!target) return;
    try {
      await api.removeRecordings(station.id, target.day, target.file?.name);
      if (heard && heard.day === target.day && (!target.file || target.file.name === heard.file.name)) setHeard(null);
      toast.success(G.removed);
      content.current?.focus(); // the button that had the focus goes with its row
      setVersion((v) => v + 1);
      reload();
    } catch (e) {
      toast.danger(R.failed, { description: errorText(e) });
    }
  };
  const url = (day: string, file: string, download = false) => recordingUrl(panelUrl, station.id, day, file, data?.token ?? "", download);
  const download = (day: string, file: string) => {
    const a = document.createElement("a");
    a.href = url(day, file, true);
    a.download = ""; // the server gives the name
    a.click();
  };

  return (
    <ResponsiveOverlay state={state} size="xl" title={fmt(G.title, { name: station.name })} cancel={G.close} footer={null}>
      <div ref={content} tabIndex={-1} className="flex flex-col gap-4 outline-none" data-testid="radio-recordings">
        <Status station={station} />
        {error && !data ? <ErrorView title={R.failed} problem={problemOf(error)} onRetry={reload} /> : null}
        {!data && !error ? <LoadingView label={R.loading} rows={3} /> : null}
        {data ? (
          <p className="flex flex-wrap items-center gap-x-2 gap-y-1 text-sm text-[var(--muted)]">
            <HardDrive size={14} aria-hidden /> {fmt(G.used, { size: humanBytes(data.bytes) })}
            {data.free !== undefined ? <span>· {fmt(G.free, { size: humanBytes(data.free) })}</span> : null}
            <span>· {fmt(G.kept, { days: station.record?.days || RECORD_DAYS })}</span>
          </p>
        ) : null}
        {heard ? (
          <div className="sticky top-0 z-10 flex flex-col gap-2 rounded-2xl border border-[var(--border)] bg-[var(--surface-secondary)] p-3">
            <span className="text-sm font-medium">{fmt(G.playing, { day: dayName(heard.day).toLowerCase(), span: spanOf(heard.file) })}</span>
            {/* The browser's player: HeroUI has none, and this one moves around the hour. */}
            <audio key={heard.url} src={heard.url} autoPlay controls className="w-full" data-testid="radio-recording-player" />
          </div>
        ) : null}
        {data && data.days.length === 0 ? <EmptyView icon={CircleDot} title={G.empty} text={station.record?.on ? G.emptyHint : G.turnOn} /> : null}
        {data && data.days.length > 0 ? (
          <ul className="flex flex-col gap-2">
            {data.days.map((d) => (
              <li key={d.day} className="rounded-2xl border border-[var(--border)]">
                <DayHead day={d} open={shown === d.day} onToggle={() => setOpen(shown === d.day ? null : d.day)} />
                {shown === d.day ? (
                  <DayFiles key={version} api={api} station={station.id} day={d.day} playing={heard?.day === d.day ? heard.file.name : ""}
                    onPlay={(file) => setHeard(heard?.day === d.day && heard.file.name === file.name ? null : { day: d.day, file, url: url(d.day, file.name) })}
                    onDownload={(file) => download(d.day, file.name)} onRemove={(file) => ask(d.day, file)} onRemoveDay={() => ask(d.day)} />
                ) : null}
              </li>
            ))}
          </ul>
        ) : null}
        {data && data.days.length > 0 ? <p className="text-xs text-[var(--muted)]">{G.clock}</p> : null}
      </div>
      <Confirm state={confirm} title={target?.file ? G.removeTitle : G.removeDayTitle} action={G.removeAction} onConfirm={() => void remove()}
        body={target ? target.file ? fmt(G.removeText, { day: dayName(target.day).toLowerCase(), span: spanOf(target.file) })
          : fmt(G.removeDayText, { day: dayName(target.day).toLowerCase() }) : ""} />
    </ResponsiveOverlay>
  );
}

function Status({ station: s }: { station: RadioStationView }) {
  const st = s.recording;
  if (st?.error) {
    return (
      <p role="alert" className="flex items-start gap-2 text-sm text-[var(--danger)]">
        <TriangleAlert size={16} aria-hidden className="mt-0.5 shrink-0" /> <span className="min-w-0 break-words">{fmt(G.failing, { error: recordError(st.error) })}</span>
      </p>
    );
  }
  const [label, color] = st?.active ? [fmt(G.active, { time: (st.file ?? "").slice(11, 16).replace("-", ":") }), "danger" as const]
    : st ? [G.waiting, "default" as const] : [G.off, "default" as const];
  return (
    <div className="flex flex-wrap items-center gap-2" data-testid="radio-recording-state">
      <Chip size="sm" variant="soft" color={color}>{label}</Chip>
      {!st && !s.record?.on ? <span className="text-sm text-[var(--muted)]">{G.turnOn}</span> : null}
    </div>
  );
}

function DayHead({ day: d, open, onToggle }: { day: RadioRecordedDay; open: boolean; onToggle: () => void }) {
  return (
    <Button variant="ghost" onPress={onToggle} aria-expanded={open} className="h-auto w-full justify-start gap-3 whitespace-normal px-3 py-2 text-left"
      data-testid={`radio-recorded-${d.day}`}>
      {open ? <ChevronDown size={16} aria-hidden className="shrink-0" /> : <ChevronRight size={16} aria-hidden className="shrink-0" />}
      <span className="min-w-0 flex-1">
        <span className="block break-words font-medium">{dayName(d.day)}</span>
        <span className="block text-xs font-normal text-[var(--muted)]">
          {fmt(d.files === 1 ? G.dayOne : G.day, { files: d.files, time: long(d.seconds), size: humanBytes(d.bytes) })}
        </span>
      </span>
    </Button>
  );
}

function DayFiles({ api, station, day, playing, onPlay, onDownload, onRemove, onRemoveDay }: {
  api: RadioApi; station: string; day: string; playing: string; onPlay: (f: RadioRecordedFile) => void;
  onDownload: (f: RadioRecordedFile) => void; onRemove: (f: RadioRecordedFile) => void; onRemoveDay: () => void;
}) {
  const { data, error, reload } = useLoad(useCallback(() => api.recordingDay(station, day), [api, station, day]), 10000);
  if (error && !data) return <ErrorView title={R.failed} problem={problemOf(error)} onRetry={reload} />;
  if (!data) return <LoadingView label={R.loading} rows={2} />;
  return (
    <div className="flex flex-col gap-2 border-t border-[var(--border)] px-3 py-2">
      <ul className="flex flex-col divide-y divide-[var(--border)]">
        {data.map((f) => {
          const time = f.start.slice(0, 5);
          const on = playing === f.name;
          return (
            <li key={f.name} className="flex flex-wrap items-center gap-x-3 gap-y-1 py-2" data-testid={`radio-recorded-${day}-${f.name}`}>
              <span className="min-w-0 flex-1 basis-24">
                <span className="block font-medium tabular-nums">{spanOf(f)}</span>
                <span className="block text-xs text-[var(--muted)]">{long(f.seconds)} · {humanBytes(f.bytes)}</span>
              </span>
              {f.live ? <Chip size="sm" variant="soft" color="danger">{G.live}</Chip> : null}
              <span className="flex gap-1">
                <Button isIconOnly variant={on ? "primary" : "secondary"} aria-label={on ? G.stop : fmt(G.listen, { time })} onPress={() => onPlay(f)}>
                  {on ? <Square size={16} aria-hidden /> : <Play size={16} aria-hidden />}
                </Button>
                <Button isIconOnly variant="ghost" aria-label={fmt(G.download, { time })} onPress={() => onDownload(f)}><Download size={16} aria-hidden /></Button>
                <Button isIconOnly variant="ghost" isDisabled={f.live} aria-label={fmt(G.remove, { time })} onPress={() => onRemove(f)}><Trash2 size={16} aria-hidden /></Button>
              </span>
            </li>
          );
        })}
      </ul>
      {data.some((f) => !f.live) ? (
        <div><Button size="sm" variant="ghost" onPress={onRemoveDay}><Trash2 size={14} aria-hidden /> {G.removeDay}</Button></div>
      ) : null}
    </div>
  );
}
