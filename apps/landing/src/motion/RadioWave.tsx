// Nodo Radio on the air: a round visualizer around the station, what is playing now, and the listeners. 8 s at
// 30 fps, looping.
import { AbsoluteFill, useCurrentFrame } from "remotion";
import { FONT, TAU, alpha, ease, groupNum, phase, wave, type MotionProps } from "./shared";

export const RADIO = { width: 1200, height: 760, fps: 30, durationInFrames: 240 } as const;

const SONGS = [
  { title: "Amanecer en la ciudad", artist: "Banda Local" },
  { title: "Cuña: Ferretería El Puente", artist: "Tanda de las 10:00" },
  { title: "Noche de luna", artist: "Trío del Lago" },
];
const BARS = 84;
const HOURS = [22, 18, 30, 52, 74, 88, 70, 64, 80, 96, 84, 60];

export function RadioWave({ accent }: MotionProps) {
  const f = useCurrentFrame();
  const cx = 380, cy = 380;
  const slot = Math.floor(f / 80) % SONGS.length;
  const st = f % 80;
  const song = SONGS[slot]!;
  const fadeIn = ease(Math.min(1, st / 12));
  const listeners = 1240 + 46 * Math.sin(TAU * phase(f, 240)) + 12 * Math.sin(TAU * phase(f, 60));
  return (
    <AbsoluteFill style={{ fontFamily: FONT, color: "white" }}>
      <svg width={RADIO.width} height={RADIO.height} style={{ position: "absolute", inset: 0 }}>
        <defs>
          <radialGradient id="rw-glow">
            <stop offset="0%" stopColor={alpha(accent, 0.4)} />
            <stop offset="100%" stopColor={alpha(accent, 0)} />
          </radialGradient>
        </defs>
        <circle cx={cx} cy={cy} r={300} fill="url(#rw-glow)" opacity={0.6 + 0.4 * wave(f, 30)} />
        {Array.from({ length: BARS }, (_, i) => {
          const a = TAU * (i / BARS) - Math.PI / 2;
          const e = wave(f, 20, i * 0.071) * 0.55 + wave(f, 48, i * 0.023) * 0.45;
          const len = 18 + 120 * e * (0.55 + 0.45 * Math.abs(Math.sin(a * 2 + TAU * phase(f, 240))));
          const r0 = 168;
          return (
            <line
              key={i}
              x1={cx + Math.cos(a) * r0}
              y1={cy + Math.sin(a) * r0}
              x2={cx + Math.cos(a) * (r0 + len)}
              y2={cy + Math.sin(a) * (r0 + len)}
              stroke={i % 6 === 0 ? "white" : accent}
              strokeOpacity={i % 6 === 0 ? 0.8 : 0.9}
              strokeWidth={6}
              strokeLinecap="round"
            />
          );
        })}
        <g transform={`translate(${cx} ${cy}) rotate(${(f / 240) * 360})`}>
          <circle r={150} fill="#0b1220" stroke="rgba(255,255,255,0.15)" strokeWidth={2} />
          {[120, 96, 72].map((r) => (
            <circle key={r} r={r} fill="none" stroke="rgba(255,255,255,0.06)" strokeWidth={2} />
          ))}
          <path d="M0,-130 A130,130 0 0 1 112,-65" stroke={alpha(accent, 0.5)} strokeWidth={4} fill="none" strokeLinecap="round" />
        </g>
        <circle cx={cx} cy={cy} r={54} fill={accent} />
        <path d={`M${cx - 14},${cy - 22} L${cx + 24},${cy} L${cx - 14},${cy + 22} Z`} fill="#0b1220" />
      </svg>

      {/* on air badge */}
      <div style={{ position: "absolute", left: cx - 70, top: 40, width: 140, textAlign: "center", padding: "10px 0", borderRadius: 999, background: "#dc2626", fontWeight: 800, fontSize: 20, letterSpacing: 3, boxShadow: `0 0 ${20 + 30 * wave(f, 30)}px rgba(220,38,38,0.7)` }}>
        AL AIRE
      </div>

      {/* now playing */}
      <div style={{ position: "absolute", left: 720, top: 120, width: 420, padding: 28, borderRadius: 24, background: "rgba(11,18,32,0.9)", border: "1px solid rgba(255,255,255,0.1)" }}>
        <div style={{ color: accent, fontSize: 16, fontWeight: 800, letterSpacing: 3 }}>SONANDO AHORA</div>
        <div style={{ marginTop: 12, opacity: fadeIn, transform: `translateY(${(1 - fadeIn) * 14}px)` }}>
          <div style={{ fontSize: 30, fontWeight: 800, lineHeight: 1.15 }}>{song.title}</div>
          <div style={{ marginTop: 6, fontSize: 20, color: "rgba(255,255,255,0.65)" }}>{song.artist}</div>
        </div>
        <div style={{ marginTop: 20, height: 6, borderRadius: 3, background: "rgba(255,255,255,0.12)" }}>
          <div style={{ width: `${(st / 80) * 100}%`, height: "100%", borderRadius: 3, background: accent }} />
        </div>
      </div>

      {/* listeners */}
      <div style={{ position: "absolute", left: 720, top: 370, width: 420, padding: 28, borderRadius: 24, background: "rgba(11,18,32,0.9)", border: "1px solid rgba(255,255,255,0.1)" }}>
        <div style={{ display: "flex", justifyContent: "space-between", alignItems: "baseline" }}>
          <div style={{ fontSize: 16, fontWeight: 800, letterSpacing: 3, color: "rgba(255,255,255,0.6)" }}>OYENTES</div>
          <div style={{ fontSize: 44, fontWeight: 800, fontVariantNumeric: "tabular-nums" }}>{groupNum(listeners)}</div>
        </div>
        <div style={{ display: "flex", alignItems: "flex-end", gap: 8, height: 130, marginTop: 18 }}>
          {HOURS.map((h, i) => (
            <div key={i} style={{ flex: 1, borderRadius: "6px 6px 2px 2px", background: i === 9 ? accent : alpha(accent, 0.35), height: `${h * (0.9 + 0.1 * wave(f, 60, i / 12))}%` }} />
          ))}
        </div>
        <div style={{ display: "flex", justifyContent: "space-between", marginTop: 8, fontSize: 14, color: "rgba(255,255,255,0.45)" }}>
          <span>06:00</span>
          <span>12:00</span>
          <span>18:00</span>
        </div>
      </div>
    </AbsoluteFill>
  );
}
