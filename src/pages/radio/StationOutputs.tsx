import { Chip } from "@heroui/react";
import { AudioLines } from "lucide-react";
import { linkError, listenUrl, outputName, type RadioEndpoint, type RadioStationView } from "../../core/agent/radio";
import { fmt } from "../../i18n/es";
import { CopyRow, R } from "./common";

const S = R.stations;

/** The station's other qualities: where each one is heard, how many listen, and how it is doing. */
export function Outputs({ station: s, ep }: { station: RadioStationView; ep: RadioEndpoint | null }) {
  if (!s.outputs?.length) return null;
  return (
    <div className="flex flex-col gap-1.5" data-testid={`radio-outputs-${s.id}`}>
      <span className="text-sm font-semibold">{S.outputs}</span>
      <ul className="flex flex-col gap-1.5">
        {s.outputs.map((o) => {
          const st = s.links?.[`out/${o.id}`];
          const live = s.outputsLive?.[o.id];
          const [label, color] = o.disabled ? [S.forwardOff, "default" as const]
            : live?.onAir ? [S.outputOn, "success" as const]
            : st?.error ? [S.outputFailing, "warning" as const]
            : [S.outputWaiting, "default" as const];
          return (
            <li key={o.id} className="flex flex-col gap-2 rounded-xl border border-[var(--border)] px-3 py-2">
              <div className="flex flex-wrap items-center gap-x-3 gap-y-1">
                <AudioLines size={14} aria-hidden className="shrink-0 text-[var(--muted)]" />
                <span className="min-w-0 flex-1 basis-40">
                  <span className="block break-words font-medium">{outputName(o, R.form.outputMono)}</span>
                  <span className="block text-xs text-[var(--muted)]">
                    /{o.id}{live?.onAir ? ` · ${fmt(S.outputListeners, { n: live.listeners })}` : ""}
                  </span>
                  {!o.disabled && !live?.onAir && st?.error ? <span className="block break-words text-xs text-[var(--warning)]">{linkError(st.error)}</span> : null}
                </span>
                <Chip size="sm" variant="soft" color={color} data-testid={`radio-output-state-${s.id}-${o.id}`}>{label}</Chip>
              </div>
              {ep && !o.disabled ? <CopyRow label={S.listenAt} value={listenUrl(ep, s.outputPaths?.[o.id] ?? `/${o.id}`)} /> : null}
            </li>
          );
        })}
      </ul>
    </div>
  );
}
