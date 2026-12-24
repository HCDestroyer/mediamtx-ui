import { useEffect, useMemo, useRef, useState } from "react";
import { Button, Input, Label, Spinner, TextField, ToggleButton, toast, useOverlayState } from "@heroui/react";
import { Minus, Play, Plus, RotateCcw, Square } from "lucide-react";
import { api, previewUrl, trackName, type Marks, type Track, type Wave } from "./api";
import { B, errorText, fmt, num } from "./common";
import { MARKS, MAX_TRIM, gainOf, marksOf, moveMark, parseTime, timeText, viewOf, type MarkName, type View, type ViewName } from "./marks";
import { MARK_COLOR, Waveform } from "./Waveform";
import { Choice } from "../components/Choice";
import { ResponsiveOverlay } from "../components/ResponsiveOverlay";
import { boothAuto } from "../i18n/es/boothAuto";

const M = boothAuto.marks;
const HELP: Record<MarkName, string> = { in: M.inHelp, mix: M.mixHelp, out: M.outHelp };

/** Setting a track's marks by hand over its waveform: where it starts, where the next one comes in, where it ends. */
export function MarksEditor({ track, onClose }: { track: Track; onClose: () => void }) {
  const state = useOverlayState({ defaultOpen: true, onOpenChange: (open) => { if (!open) onClose(); } });
  const [wave, setWave] = useState<Wave | null>(null);
  const [marks, setMarks] = useState<Marks | null>(null);
  const [failed, setFailed] = useState("");
  const [busy, setBusy] = useState(false);
  useEffect(() => {
    let live = true;
    api.wave(track.path).then((w) => {
      if (!live) return;
      setWave(w);
      setMarks(marksOf(w.track, w.length));
    }, (e: unknown) => { if (live) setFailed(errorText(e)); });
    return () => { live = false; };
  }, [track.path]);
  const save = async (m: Marks | null) => {
    setBusy(true);
    try {
      await api.saveMarks(track.path, m);
      toast.success(m ? M.saved : M.resetDone);
      state.close();
    } catch (e) {
      toast.danger(B.failed, { description: errorText(e) });
      setBusy(false);
    }
  };
  return (
    <ResponsiveOverlay state={state} title={trackName(track)} size="xl" footer={
      <Button variant="primary" isPending={busy} isDisabled={!marks} onPress={() => void save(marks)} data-testid="booth-marks-save">{M.save}</Button>
    }>
      {failed ? <p className="break-words text-sm text-[var(--warning)]">{failed}</p>
        : !wave || !marks ? <p className="flex items-center gap-2 text-sm"><Spinner size="sm" aria-hidden />{M.loading}</p>
        : <Editor wave={wave} marks={marks} setMarks={setMarks} busy={busy} onReset={() => void save(null)} />}
    </ResponsiveOverlay>
  );
}

function Editor({ wave, marks, setMarks, busy, onReset }: { wave: Wave; marks: Marks; setMarks: (m: Marks) => void; busy: boolean; onReset: () => void }) {
  const { track, length } = wave;
  const peaks = useMemo(() => Uint8Array.from(atob(wave.peaks), (c) => c.charCodeAt(0)), [wave.peaks]);
  const [name, setName] = useState<ViewName>("all");
  const [view, setView] = useState<View>({ from: 0, to: length });
  const show = (n: ViewName) => { setName(n); setView(viewOf(n, marks, length)); };
  const trim = marks.trim ?? 0;
  const gain = gainOf(track, trim);
  const sound = usePreview(track.path);
  const loud = num((track.lufs ?? 0) + gain.db, 1);
  return (
    <div className="flex flex-col gap-4">
      <p className="text-sm text-[var(--muted)]">{M.help}</p>
      <Choice value={name} onChange={show} aria-label={M.view} className="flex flex-wrap gap-2" data-testid="booth-marks-view">
        {(["all", "start", "end"] as const).map((v) => <ToggleButton key={v} id={v}>{M.views[v]}</ToggleButton>)}
      </Choice>
      <div className="flex flex-col gap-1">
        <Waveform label={fmt(M.wave, { name: trackName(track) })} peaks={peaks} step={wave.step} length={length} view={view} marks={marks}
          playhead={sound.at} onMarks={setMarks} onListen={(at) => sound.play(at, 20, trim)} />
        <span className="flex justify-between text-xs tabular-nums text-[var(--muted)]"><span>{timeText(view.from)}</span><span>{timeText(view.to)}</span></span>
      </div>
      <div className="flex flex-wrap gap-2">
        <Button size="sm" variant="secondary" onPress={() => sound.play(marks.in, 8, trim)} data-testid="booth-marks-play-start"><Play size={14} aria-hidden />{M.playStart}</Button>
        <Button size="sm" variant="secondary" onPress={() => sound.play(Math.max(marks.in, marks.mix - 5), 20, trim, marks)} data-testid="booth-marks-play-mix"><Play size={14} aria-hidden />{M.playMix}</Button>
        {sound.playing ? <Button size="sm" variant="ghost" onPress={sound.stop} data-testid="booth-marks-stop"><Square size={14} aria-hidden />{M.stop}</Button> : null}
      </div>
      <div className="grid gap-3 sm:grid-cols-3">
        {MARKS.map((n) => <MarkField key={n} name={n} at={marks[n]} onMove={(at) => setMarks(moveMark(marks, n, at, length))} />)}
      </div>
      <div className="flex flex-wrap items-center gap-x-3 gap-y-2">
        <span className="text-sm font-semibold">{M.volume}</span>
        <span className="flex items-center gap-1">
          <Button isIconOnly size="sm" variant="secondary" aria-label={M.quieter} isDisabled={trim <= -MAX_TRIM} onPress={() => setMarks({ ...marks, trim: trim - 0.5 })}><Minus size={14} aria-hidden /></Button>
          <span className="w-20 text-center text-sm tabular-nums" data-testid="booth-marks-trim">{fmt(M.trim, { db: (trim > 0 ? "+" : "") + num(trim, 1) })}</span>
          <Button isIconOnly size="sm" variant="secondary" aria-label={M.louder} isDisabled={trim >= MAX_TRIM || gain.limited} onPress={() => setMarks({ ...marks, trim: trim + 0.5 })} data-testid="booth-marks-louder"><Plus size={14} aria-hidden /></Button>
        </span>
        {track.lufs !== undefined ? <span className="text-xs text-[var(--muted)]">{fmt(gain.limited ? M.limited : M.sounds, { lufs: loud })}</span> : null}
      </div>
      <div className="flex flex-wrap items-center gap-x-3 gap-y-2">
        <span className="min-w-0 flex-1 basis-56 text-xs text-[var(--muted)]">{M.onAir}</span>
        {track.marks ? <Button size="sm" variant="ghost" isDisabled={busy} onPress={onReset} data-testid="booth-marks-reset"><RotateCcw size={14} aria-hidden />{M.reset}</Button> : null}
      </div>
    </div>
  );
}

/** A mark's time: typed, or a tenth of a second at a time. */
function MarkField({ name, at, onMove }: { name: MarkName; at: number; onMove: (at: number) => void }) {
  const [text, setText] = useState<string | null>(null); // while it is being typed
  const done = () => {
    const v = text === null ? null : parseTime(text);
    if (v !== null) onMove(v);
    setText(null);
  };
  return (
    <div className="flex min-w-0 flex-col gap-1">
      <div className="flex items-end gap-1">
        <TextField value={text ?? timeText(at)} onChange={setText} onBlur={done} onKeyDown={(e) => { if (e.key === "Enter") done(); }} className="min-w-0 flex-1">
          <Label className="flex items-center gap-1.5 text-xs">
            <span aria-hidden className="size-2.5 rounded-full" style={{ background: MARK_COLOR[name] }} />{M[name]}
          </Label>
          <Input inputMode="decimal" className="tabular-nums" data-testid={`booth-mark-${name}`} />
        </TextField>
        <Button isIconOnly variant="ghost" aria-label={fmt(M.earlier, { mark: M[name] })} onPress={() => onMove(at - 0.1)}><Minus size={14} aria-hidden /></Button>
        <Button isIconOnly variant="ghost" aria-label={fmt(M.later, { mark: M[name] })} onPress={() => onMove(at + 0.1)}><Plus size={14} aria-hidden /></Button>
      </div>
      <span className="text-xs text-[var(--muted)]">{HELP[name]}</span>
    </div>
  );
}

/** Plays pieces of a track in this page, never on the air, and says where it goes. */
function usePreview(path: string) {
  const audio = useRef<HTMLAudioElement | null>(null);
  const [playing, setPlaying] = useState(false);
  const [at, setAt] = useState<number | null>(null);
  const stop = () => {
    const a = audio.current;
    audio.current = null;
    if (a) {
      a.pause();
      a.removeAttribute("src"); // lets go of a piece still loading
    }
    setPlaying(false);
    setAt(null);
  };
  useEffect(() => () => { audio.current?.pause(); audio.current = null; }, []);
  const play = (from: number, len: number, trim: number, marks?: Marks) => {
    stop();
    const a = new Audio(previewUrl(path, from, len, trim, marks));
    audio.current = a;
    setPlaying(true);
    const mine = () => audio.current === a;
    const follow = () => {
      if (!mine()) return;
      setAt(from + a.currentTime);
      requestAnimationFrame(follow);
    };
    a.onended = () => { if (mine()) stop(); };
    a.play().then(follow, () => {
      if (!mine()) return;
      stop();
      toast.danger(M.noSound);
    });
  };
  return { playing, at, play, stop };
}
