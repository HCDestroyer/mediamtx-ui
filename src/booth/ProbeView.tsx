import { Check, Minus, X } from "lucide-react";
import type { ProbeResult } from "./api";
import { B, engineError, fmt, num } from "./common";

const N = B.network;

export function Stat({ label, value }: { label: string; value: string }) {
  return (
    <span className="flex flex-col">
      <span className="text-xs text-[var(--muted)]">{label}</span>
      <span className="font-semibold tabular-nums">{value}</span>
    </span>
  );
}

/** What a test of an output found: each step of the way, and the upload when it was measured. */
export function ProbeView({ r, srt }: { r: ProbeResult; srt: boolean }) {
  const up = r.upKbps ?? 0;
  const ratio = up && r.needKbps ? up / r.needKbps : 0;
  const advice = !up ? "" : ratio >= 4 ? N.plenty : ratio >= 1.5 ? N.tight : N.short;
  const latency = Math.max(120, Math.ceil((4 * r.rttMs) / 10) * 10);
  return (
    <div className="flex flex-col gap-3" data-testid="booth-probe-result">
      <ul className="flex flex-col gap-1.5">
        {r.steps.map((s) => (
          <li key={s.id} className="flex flex-wrap items-center gap-x-3 gap-y-0.5 text-sm">
            <span aria-hidden className={`flex size-5 items-center justify-center rounded-full ${s.ok ? "bg-[var(--success)]" : s.skipped ? "bg-[var(--surface-tertiary)]" : "bg-[var(--danger)]"} text-[var(--background)]`}>
              {s.ok ? <Check size={12} /> : s.skipped ? <Minus size={12} /> : <X size={12} />}
            </span>
            <span className="min-w-0 flex-1 font-semibold">{N.steps[s.id]}</span>
            <span className="tabular-nums text-[var(--muted)]">{s.ms} ms</span>
            {s.error ? <span className="basis-full break-words pl-8 text-xs text-[var(--danger)]">{engineError(s.error)}</span> : null}
            {s.skipped ? <span className="basis-full pl-8 text-xs text-[var(--muted)]">{N.skipped}</span> : null}
          </li>
        ))}
      </ul>
      <div className="flex flex-wrap gap-x-8 gap-y-2">
        {r.rttMs > 0 ? <Stat label={N.rtt} value={`${num(r.rttMs)} ms`} /> : null}
        {up ? <Stat label={N.up} value={`${num(up / 1000, 1)} Mbit/s`} /> : null}
        <Stat label={N.need} value={`${r.needKbps} kbit/s`} />
      </div>
      {advice ? <p className={`text-sm font-semibold ${ratio >= 4 ? "text-[var(--success)]" : "text-[var(--warning)]"}`}>{advice}</p> : null}
      {srt && r.rttMs > 0 ? <p className="text-xs text-[var(--muted)]">{fmt(N.latency, { ms: latency })}</p> : null}
    </div>
  );
}
