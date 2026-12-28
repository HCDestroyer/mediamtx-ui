import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { AlertDialog, Button, ProgressBar, Spinner, ToggleButton, toast } from "@heroui/react";
import { Check, Film, Trash2, Upload } from "lucide-react";
import { AgentError, UNREACHABLE, type AgentClient } from "../core/agent/api";
import { isBusy, isVideoFile, videoOfAddress, videosApi, type LoopVideo, type VideoQuality, type VideosState } from "../core/agent/videos";
import { formatBytes } from "../core/format";
import { fmt, t } from "../i18n/es";
import { Choice } from "./Choice";

const V = t.videos;
const QUALITIES: VideoQuality[] = ["light", "normal", "high"];

const clock = (sec: number) => {
  const s = Math.max(1, Math.round(sec));
  const two = (n: number) => String(n).padStart(2, "0");
  return s >= 3600 ? `${Math.floor(s / 3600)}:${two(Math.floor(s / 60) % 60)}:${two(s % 60)}` : `${Math.floor(s / 60)}:${two(s % 60)}`;
};

/** What to tell when the agent does not take a video. */
export function videoProblem(e: unknown, maxBytes: number): string {
  if (!(e instanceof AgentError)) return V.failed;
  switch (e.status) {
    case 409: return /plays this video/.test(e.detail ?? "") ? V.errors.used : /already/.test(e.detail ?? "") ? V.errors.full : V.failed;
    case 413: return fmt(V.errors.tooBig, { size: formatBytes(maxBytes) });
    case 415: return V.errors.format;
    case 507: return V.errors.space;
    case UNREACHABLE: return V.errors.network;
    default: return e.detail || V.failed;
  }
}

function Poster({ client, video }: { client: AgentClient; video: LoopVideo }) {
  const [src, setSrc] = useState("");
  const ready = video.state === "ready";
  useEffect(() => {
    if (!ready) return;
    let live = true;
    videosApi(client).poster(video.id).then((url) => live && setSrc(url), () => undefined);
    return () => { live = false; };
  }, [client, video.id, ready]);
  return (
    <span className="grid h-12 w-20 shrink-0 place-items-center overflow-hidden rounded-lg bg-[var(--surface-tertiary,var(--surface-secondary))] text-[var(--muted)]">
      {src ? <img src={src} alt="" className="size-full object-cover" /> : <Film size={18} aria-hidden />}
    </span>
  );
}

/** What is known of a video, in a line. */
function about(v: LoopVideo): string {
  switch (v.state) {
    case "uploading": return fmt(V.uploading, { n: Math.floor((v.received * 100) / Math.max(1, v.size)) });
    case "queued": return V.queued;
    case "converting": return v.percent ? fmt(V.converting, { n: v.percent }) : V.convertingStart;
    case "failed": return V.why[v.why ?? ""] ?? V.failed;
    default: {
      const lighter = (v.finalSize ?? 0) < v.size * 0.95;
      return [`${v.height}p`, clock(v.durationSec ?? 0), formatBytes(v.finalSize ?? 0) + (lighter ? ` (${fmt(V.was, { size: formatBytes(v.size) })})` : "")].join(" · ");
    }
  }
}

interface Props {
  client: AgentClient;
  /** The address of the input: the chosen video is the one it plays. */
  value: string;
  onChange: (address: string) => void;
}

/**
 * The videos of the server for an input in a loop: one already there, or a new one in any format, which the agent
 * converts. The address is written alone when it is ready. An agent without videos shows nothing here.
 */
export function VideoPicker({ client, value, onChange }: Props) {
  const api = useMemo(() => videosApi(client), [client]);
  const file = useRef<HTMLInputElement>(null);
  const [state, setState] = useState<VideosState | null>(null);
  const [absent, setAbsent] = useState(false);
  /** Times that the agent did not answer in a row: without an answer it is asked again. */
  const [lost, setLost] = useState(0);
  const [quality, setQuality] = useState<VideoQuality>("normal");
  const [sending, setSending] = useState<string | null>(null);
  const [leaving, setLeaving] = useState<LoopVideo | null>(null);
  /** The one that was just uploaded: it is chosen when it is ready. */
  const [wanted, setWanted] = useState("");
  const choose = useRef(onChange);
  useEffect(() => {
    choose.current = onChange;
  });

  const load = useCallback(async () => {
    try {
      setState(await api.list());
      setLost(0);
    } catch (e) {
      if (e instanceof AgentError && e.status === 404) setAbsent(true);
      else setLost((n) => n + 1);
    }
  }, [api]);
  useEffect(() => void load(), [load]);

  useEffect(() => {
    if (!lost) return;
    const timer = setTimeout(() => void load(), 3000);
    return () => clearTimeout(timer);
  }, [lost, load]);

  const list = useMemo(() => state?.videos ?? [], [state]);
  const busy = list.some(isBusy);
  useEffect(() => {
    if (!busy) return;
    const timer = setInterval(() => void load(), 1500);
    return () => clearInterval(timer);
  }, [busy, load]);
  useEffect(() => {
    const v = list.find((x) => x.id === wanted);
    if (!v || isBusy(v)) return;
    setWanted("");
    if (!v.url) return;
    choose.current(v.url);
    toast.success(fmt(V.ready, { name: v.name }));
  }, [list, wanted]);

  if (absent) return null;
  const upload = async (picked: File | undefined) => {
    if (!picked || !state) return;
    if (!isVideoFile(picked)) return void toast.danger(V.errors.format);
    if (picked.size > state.maxBytes) return void toast.danger(fmt(V.errors.tooBig, { size: formatBytes(state.maxBytes) }));
    try {
      await api.upload(picked, {
        quality,
        onStart: (v) => {
          setWanted(v.id);
          setSending(v.id);
          void load();
        },
      });
    } catch (e) {
      if (!(e instanceof AgentError && e.status === 404)) toast.danger(videoProblem(e, state.maxBytes)); // 404: it was cancelled
    } finally {
      setSending(null);
      void load();
    }
  };
  const remove = async (v: LoopVideo) => {
    setLeaving(null);
    try {
      await api.remove(v.id);
      toast.success(V.removed);
    } catch (e) {
      toast.danger(videoProblem(e, 0));
    }
    void load();
  };
  const chosen = videoOfAddress(value, list);

  return (
    <div className="flex min-w-0 basis-full flex-col gap-3 rounded-xl border border-[var(--border)] bg-[var(--surface)] p-3" data-testid="video-picker">
      <div className="flex min-w-0 flex-wrap items-start justify-between gap-3">
        <div className="min-w-0 flex-1 basis-60">
          <p className="text-sm font-semibold">{V.title}</p>
          <p className="text-xs text-[var(--muted)]">{V.help}</p>
        </div>
        <Button size="sm" onPress={() => file.current?.click()} isPending={sending !== null} isDisabled={!state?.available}>
          <Upload size={14} aria-hidden />
          {V.upload}
        </Button>
        {/* native: hidden file picker opened from a HeroUI Button; HeroUI has no file trigger */}
        <input
          ref={file} type="file" hidden data-testid="video-file" accept="video/*,.ts,.mts,.m2ts,.mkv,.avi,.wmv,.flv,.mpg,.vob"
          onChange={(e) => {
            void upload(e.target.files?.[0]);
            e.target.value = "";
          }}
        />
      </div>
      {state && !state.available ? <p className="text-sm text-[var(--warning)]" role="status">{V.unavailable}</p> : null}
      {state?.available ? (
        <div className="flex min-w-0 flex-col gap-1.5">
          <p className="text-xs font-medium">{V.quality}</p>
          <Choice value={quality} onChange={setQuality} size="sm" isDetached aria-label={V.quality} className="flex flex-wrap gap-2">
            {QUALITIES.map((q) => <ToggleButton key={q} id={q}>{V.qualities[q].name}</ToggleButton>)}
          </Choice>
          <p className="text-xs text-[var(--muted)]">{V.qualities[quality].text}. {V.qualityHelp}</p>
        </div>
      ) : null}
      {sending ? <p className="text-xs text-[var(--warning)]" role="status">{V.keepOpen}</p> : null}
      {busy && wanted ? <p className="text-xs text-[var(--muted)]" role="status">{V.willUse}</p> : null}
      {!state ? <p className="flex items-center gap-2 text-sm text-[var(--muted)]"><Spinner size="sm" /> {lost ? V.noAnswer : V.loading}</p> : null}
      {state && list.length === 0 ? <p className="text-sm text-[var(--muted)]">{V.empty}</p> : null}
      {list.length > 0 ? (
        <ul className="flex max-h-80 min-w-0 flex-col divide-y divide-[var(--separator,var(--border))] overflow-y-auto" data-testid="video-list">
          {list.map((v) => (
            <li key={v.id} className="flex min-w-0 flex-wrap items-center gap-3 py-2.5" data-testid={`video-${v.state}`}>
              <Poster client={client} video={v} />
              <div className="flex min-w-0 flex-1 basis-40 flex-col gap-1">
                <span className="break-words text-sm font-medium">{v.name}</span>
                <span className={`text-xs ${v.state === "failed" ? "text-[var(--danger)]" : "text-[var(--muted)]"}`}>{about(v)}</span>
                {isBusy(v) && v.state !== "queued" ? (
                  <ProgressBar aria-label={v.name} size="sm" value={v.state === "uploading" ? (v.received * 100) / Math.max(1, v.size) : v.percent ?? 0} className="w-full">
                    <ProgressBar.Track><ProgressBar.Fill /></ProgressBar.Track>
                  </ProgressBar>
                ) : null}
              </div>
              <div className="flex shrink-0 items-center gap-1">
                {v.url ? (
                  <Button size="sm" variant={chosen?.id === v.id ? "primary" : "secondary"} aria-pressed={chosen?.id === v.id} aria-label={fmt(V.useName, { name: v.name })} onPress={() => onChange(v.url!)}>
                    {chosen?.id === v.id ? <><Check size={14} aria-hidden /> {V.inUse}</> : V.use}
                  </Button>
                ) : null}
                <Button isIconOnly size="sm" variant="ghost" aria-label={`${isBusy(v) ? V.cancel : V.remove} ${v.name}`} onPress={() => (isBusy(v) || v.state === "failed" ? void remove(v) : setLeaving(v))}>
                  <Trash2 size={14} aria-hidden />
                </Button>
              </div>
            </li>
          ))}
        </ul>
      ) : null}
      {state?.freeMB !== undefined ? <p className="text-xs text-[var(--muted)]">{fmt(V.free, { size: formatBytes(state.freeMB * 2 ** 20) })}</p> : null}
      <p className="text-xs text-[var(--muted)]">{V.byHand}</p>
      <AlertDialog isOpen={leaving !== null} onOpenChange={(open) => !open && setLeaving(null)}>
        <AlertDialog.Backdrop><AlertDialog.Container>
          <AlertDialog.Dialog>
            <AlertDialog.Header><AlertDialog.Icon status="danger" /><AlertDialog.Heading>{fmt(V.removeTitle, { name: leaving?.name ?? "" })}</AlertDialog.Heading></AlertDialog.Header>
            <AlertDialog.Body><p className="text-sm">{V.removeText}</p></AlertDialog.Body>
            <AlertDialog.Footer>
              <Button variant="tertiary" onPress={() => setLeaving(null)}>{V.cancel}</Button>
              <Button variant="danger" onPress={() => leaving && void remove(leaving)}>{V.remove}</Button>
            </AlertDialog.Footer>
          </AlertDialog.Dialog>
        </AlertDialog.Container></AlertDialog.Backdrop>
      </AlertDialog>
    </div>
  );
}
