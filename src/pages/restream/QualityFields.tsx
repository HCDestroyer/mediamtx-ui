import { Label, ToggleButton } from "@heroui/react";
import { Choice } from "../../components/Choice";
import { SwitchField } from "../../components/SwitchField";
import type { RestreamAudio, RestreamQuality } from "../../core/agent/restream";
import { fmt } from "../../i18n/es";
import { Field } from "../radio/common";
import { Pick, X } from "./common";

const Q = X.quality;
const HEIGHTS = [2160, 1440, 1080, 720, 540, 480, 360];
const RATES = [24, 25, 30, 50, 60];

/** The quality of a broadcast, or of one of its destinations. */
export function QualityFields({ value, onChange, gpu, audio, inline }: {
  value: RestreamQuality; onChange: (q: RestreamQuality) => void; gpu: boolean; audio?: RestreamAudio[] | null;
  /** For one destination: only what usually changes. */
  inline?: boolean;
}) {
  const set = (part: Partial<RestreamQuality>) => onChange({ ...value, ...part });
  const copy = value.mode === "copy";
  const tracks = Math.max(audio?.length ?? 0, (value.audioTrack ?? 0) + 1);
  return (
    <div className="flex flex-col gap-4">
      <div className="flex flex-col gap-1.5">
        <Label>{Q.mode}</Label>
        <Choice value={value.mode} onChange={(mode) => set({ mode })} aria-label={Q.mode} className="flex-wrap" data-testid="restream-quality-mode">
          {(["auto", "encode", "copy"] as const).map((m) => <ToggleButton key={m} id={m}>{Q.modes[m]}</ToggleButton>)}
        </Choice>
        <p className="text-xs text-[var(--muted)]">{Q.modeHelp[value.mode]}</p>
      </div>
      {copy ? null : (
        <div className="grid grid-cols-1 gap-4 sm:grid-cols-3">
          <Pick label={Q.height} value={String(value.height ?? 0)} onChange={(v) => set({ height: Number(v) || undefined })} testId="restream-height"
            options={[["0", Q.heightAuto], ...HEIGHTS.map((h) => [String(h), h === 2160 ? "2160p (UHD)" : `${h}p`] as const)]} />
          <Pick label={Q.fps} value={String(value.fps ?? 0)} onChange={(v) => set({ fps: Number(v) || undefined })}
            options={[["0", Q.fpsAuto], ...RATES.map((n) => [String(n), String(n)] as const)]} />
          <Field label={Q.kbps} value={value.kbps ? String(value.kbps) : ""} mode="numeric" help={Q.kbpsHelp}
            onChange={(v) => set({ kbps: Number(v.replace(/\D/g, "").slice(0, 5)) || undefined })} />
        </div>
      )}
      {copy || inline ? null : (
        <>
          <SwitchField label={Q.vertical} help={Q.verticalHelp} isSelected={Boolean(value.vertical)} onChange={(v) => set({ vertical: v || undefined })} />
          <SwitchField label={Q.gpu} isSelected={Boolean(value.gpu)} onChange={(v) => set({ gpu: v || undefined })} isDisabled={!gpu && !value.gpu} disabledReason={Q.noGpu} />
        </>
      )}
      {tracks > 1 && !inline ? (
        <Pick label={Q.audio} value={String(value.audioTrack ?? 0)} onChange={(v) => set({ audioTrack: Number(v) || undefined })}
          options={Array.from({ length: tracks }, (_, i) => [String(i), [fmt(Q.track, { n: i + 1 }), audio?.[i]?.lang].filter(Boolean).join(" · ")] as const)} />
      ) : null}
    </div>
  );
}
