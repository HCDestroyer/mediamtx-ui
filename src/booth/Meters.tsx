import type { Level } from "./api";
import { meterShare } from "./api";
import { B } from "./common";

/** Peak meters for the input's channels: the brand's lime, then amber past -18 dB, red past -6 dB. */
export function Meters({ levels, clip }: { levels: Level[]; clip: boolean }) {
  const names = levels.length === 2 ? ["L", "R"] : levels.map((_, i) => String(i + 1));
  return (
    <div className="flex flex-col gap-2" data-testid="booth-meters">
      {levels.map((l, i) => {
        const share = meterShare(l.peak);
        return (
          <div key={i} className="flex items-center gap-3">
            {levels.length > 1 ? <span className="w-4 text-xs font-bold text-[var(--muted)]">{names[i]}</span> : null}
            <div
              role="meter"
              aria-label={`${B.audio.levels} ${names[i]}`}
              aria-valuemin={-60}
              aria-valuemax={0}
              aria-valuenow={Math.round(Math.max(-60, l.peak))}
              className="relative h-4 min-w-0 flex-1 overflow-hidden rounded-full bg-[var(--surface-secondary)]"
            >
              <div
                className="absolute inset-y-0 left-0 rounded-full"
                style={{
                  width: `${share * 100}%`,
                  background: "linear-gradient(to right, #b8ff3d 0%, #b8ff3d 70%, #ffc83d 80%, #ff5146 92%)",
                  backgroundSize: `${100 / Math.max(share, 0.01)}% 100%`,
                }}
              />
            </div>
            <span className="w-14 text-right text-xs font-semibold tabular-nums">{l.peak <= -90 ? "−∞" : `${Math.round(l.peak)} dB`}</span>
          </div>
        );
      })}
      {clip ? <span className="text-xs font-bold text-[var(--danger)]">{B.onAir.clip}</span> : null}
    </div>
  );
}
