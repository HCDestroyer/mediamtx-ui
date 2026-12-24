import { useCallback, useEffect, useRef, useState } from "react";
import { Label, ListBox, Select, Slider } from "@heroui/react";
import { SwitchField } from "../components/SwitchField";
import { boothAuto } from "../i18n/es/boothAuto";
import type { MicLevels as Levels, MicStatus } from "./api";
import { engineError, fmt } from "./common";

const M = boothAuto.mic;
const SEND_EVERY = 80;
const HOLD = 1500;

export const decibels = (v: number) => `${v > 0 ? "+" : v < 0 ? "−" : ""}${Math.abs(v)} dB`;

/**
 * Sends the levels one request at a time, a few a second: what changes meanwhile goes together in the next one, so the
 * last value is always the one the booth keeps.
 */
export function useLevelSender(send: (l: Partial<Levels>) => Promise<unknown>): (l: Partial<Levels>) => void {
  const next = useRef<Partial<Levels>>({});
  const busy = useRef(false);
  const latest = useRef(send);
  useEffect(() => { latest.current = send; });
  return useCallback((l) => {
    Object.assign(next.current, l);
    if (busy.current) return;
    busy.current = true;
    void (async () => {
      while (Object.keys(next.current).length > 0) {
        const now = next.current;
        next.current = {};
        await latest.current(now).catch(() => undefined);
        await new Promise((r) => window.setTimeout(r, SEND_EVERY));
      }
      busy.current = false;
    })();
  }, []);
}

/** A level that is heard while it is dragged. What the booth says moves it only when nobody has just touched it. */
function Level({ label, help, value, min, max, step = 1, say, onSet, testId }: {
  label: string; help?: string; value: number; min: number; max: number; step?: number; say: (v: number) => string; onSet: (v: number) => void; testId: string;
}) {
  const [held, setHeld] = useState<number | null>(null);
  const timer = useRef<number | undefined>(undefined);
  useEffect(() => () => window.clearTimeout(timer.current), []);
  const move = (v: number) => {
    setHeld(v);
    window.clearTimeout(timer.current);
    timer.current = window.setTimeout(() => setHeld(null), HOLD);
    onSet(v);
  };
  const shown = held ?? value;
  return (
    <div className="flex min-w-0 flex-col gap-1" data-testid={testId}>
      <Slider value={shown} minValue={min} maxValue={max} step={step} onChange={(v) => move(Array.isArray(v) ? v[0] ?? min : v)} className="w-full">
        <Label className="text-sm font-medium">{label}</Label>
        <Slider.Output className="text-sm font-semibold tabular-nums">{say(shown)}</Slider.Output>
        <Slider.Track>
          <Slider.Fill />
          <Slider.Thumb />
        </Slider.Track>
      </Slider>
      {help ? <p className="text-xs text-[var(--muted)]">{help}</p> : null}
    </div>
  );
}

/** The microphone's levels, and the announcer's own voice in the headphones (on the computer with the sound card). */
export function MicLevels({ st, outputs, onSet }: { st: MicStatus; outputs: Array<{ id: string; label: string }> | null; onSet: (l: Partial<Levels>) => void }) {
  return (
    <div className="flex flex-col gap-4 border-t border-[var(--separator)] pt-4">
      <Level label={M.level} help={M.levelHelp} value={st.gain} min={-20} max={30} say={decibels} onSet={(gain) => onSet({ gain })} testId="booth-mic-gain" />
      <Level label={M.duck} help={M.duckHelp} value={st.duck} min={-40} max={0} say={(v) => (v === 0 ? M.duckNone : decibels(v))} onSet={(duck) => onSet({ duck })} testId="booth-mic-duck" />
      {outputs ? (
        <div className="flex flex-col gap-3">
          <SwitchField label={M.listen} help={M.listenHelp} isSelected={st.listen} onChange={(listen) => onSet({ listen })} />
          {st.listen ? (
            <>
              <Select selectedKey={st.listenDevice || "default"} onSelectionChange={(k) => k !== null && onSet({ listenDevice: k === "default" ? "" : String(k) })}
                className="flex min-w-0 flex-col gap-1.5" data-testid="booth-mic-listen-device">
                <Label>{M.listenDevice}</Label>
                <Select.Trigger><Select.Value /><Select.Indicator /></Select.Trigger>
                <Select.Popover>
                  <ListBox>{outputs.map((o) => <ListBox.Item key={o.id} id={o.id} textValue={o.label}>{o.label}</ListBox.Item>)}</ListBox>
                </Select.Popover>
              </Select>
              <Level label={M.listenVolume} value={st.listenVolume} min={0} max={100} step={5} say={(v) => `${v} %`} onSet={(listenVolume) => onSet({ listenVolume })} testId="booth-mic-listen-volume" />
              {st.ear?.air ? <p className="text-xs text-[var(--muted)]">{M.listenAir}</p>
                : st.ear?.error ? <p className="break-words text-sm text-[var(--warning)]">{engineError(st.ear.error)}</p>
                  : st.ear?.name ? <p className="text-xs text-[var(--muted)]">{fmt(M.listenOn, { name: st.ear.name })}</p> : null}
            </>
          ) : null}
        </div>
      ) : null}
    </div>
  );
}
