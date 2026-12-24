// Nodo Play on a TV: zapping through five channels with the on-screen number, the now/next bar and the kids
// badge. 10 s at 30 fps, looping.
import type { CSSProperties } from "react";
import { AbsoluteFill, useCurrentFrame } from "remotion";
import { FONT, alpha, ease, phase, wave, window01, type MotionProps } from "./shared";

export const TVZAP = { width: 1280, height: 760, fps: 30, durationInFrames: 300 } as const;

const SLOT = 60;
const CH = [
  { n: 4, name: "Noticias 24", now: "Edición central", next: "Economía al día", kind: "news" },
  { n: 7, name: "Deportes", now: "Fútbol en vivo", next: "Resumen de la jornada", kind: "sport" },
  { n: 12, name: "Infantil", now: "Aventuras en el bosque", next: "Canciones para cantar", kind: "kids" },
  { n: 21, name: "Cine", now: "Estreno de la semana", next: "Clásicos de la noche", kind: "movie" },
  { n: 30, name: "Música", now: "Éxitos del momento", next: "Acústico", kind: "music" },
] as const;

export function TvZap({ accent }: MotionProps) {
  const f = useCurrentFrame();
  const idx = Math.floor(f / SLOT) % CH.length;
  const t = f % SLOT; // frames since the zap
  const ch = CH[idx]!;
  const flash = Math.max(0, 1 - t / 7);
  const osd = window01(t, 0, 46, 6);
  return (
    <AbsoluteFill style={{ fontFamily: FONT, alignItems: "center", justifyContent: "center" }}>
      <div style={{ position: "relative", width: 1120, height: 650 }}>
        {/* TV body */}
        <div style={{ position: "absolute", inset: 0, bottom: 40, borderRadius: 26, background: "#05070d", boxShadow: `0 0 0 3px rgba(255,255,255,0.14), 0 40px 120px ${alpha(accent, 0.18)}` }} />
        <div style={{ position: "absolute", left: 18, top: 18, right: 18, bottom: 58, borderRadius: 14, overflow: "hidden", background: "#000" }}>
          <Scene kind={ch.kind} f={f} accent={accent} />
          {/* zap flash */}
          <div style={{ position: "absolute", inset: 0, background: "white", opacity: flash * 0.55 }} />
          {/* channel number */}
          <div style={{ position: "absolute", right: 34, top: 28, opacity: osd, transform: `translateY(${(1 - ease(Math.min(1, t / 8))) * -16}px)`, textAlign: "right" }}>
            <div style={{ fontSize: 88, fontWeight: 800, color: "white", lineHeight: 1, textShadow: "0 4px 24px rgba(0,0,0,0.5)" }}>{ch.n}</div>
            <div style={{ fontSize: 22, fontWeight: 700, color: "white", opacity: 0.9 }}>{ch.name}</div>
          </div>
          {ch.kind === "kids" && (
            <div style={{ position: "absolute", left: 30, top: 28, padding: "10px 18px", borderRadius: 999, background: "#facc15", color: "#1f1300", fontSize: 22, fontWeight: 800, opacity: window01(t, 10, 48, 6) }}>
              Modo niños
            </div>
          )}
          {/* now / next bar */}
          <div style={{ position: "absolute", left: 30, right: 30, bottom: 26, opacity: window01(t, 6, 50, 7), transform: `translateY(${(1 - ease(Math.min(1, (t - 6) / 10))) * 30}px)` }}>
            <div style={{ display: "flex", alignItems: "center", gap: 20, padding: "18px 24px", borderRadius: 18, background: "rgba(5,7,13,0.78)", border: "1px solid rgba(255,255,255,0.12)" }}>
              <div style={{ width: 64, height: 64, borderRadius: 14, background: alpha(accent, 0.18), color: accent, display: "flex", alignItems: "center", justifyContent: "center", fontSize: 28, fontWeight: 800 }}>{ch.n}</div>
              <div style={{ flex: 1, minWidth: 0 }}>
                <div style={{ color: accent, fontSize: 16, fontWeight: 800, letterSpacing: 2 }}>AHORA</div>
                <div style={{ color: "white", fontSize: 28, fontWeight: 700 }}>{ch.now}</div>
                <div style={{ marginTop: 10, height: 6, borderRadius: 3, background: "rgba(255,255,255,0.15)" }}>
                  <div style={{ width: `${30 + 50 * phase(f, 300, idx * 0.13)}%`, height: "100%", borderRadius: 3, background: accent }} />
                </div>
              </div>
              <div style={{ width: 280 }}>
                <div style={{ color: "rgba(255,255,255,0.55)", fontSize: 16, fontWeight: 800, letterSpacing: 2 }}>SIGUE</div>
                <div style={{ color: "rgba(255,255,255,0.85)", fontSize: 22, fontWeight: 600 }}>{ch.next}</div>
              </div>
            </div>
          </div>
        </div>
        {/* stand */}
        <div style={{ position: "absolute", left: "50%", bottom: 0, width: 260, height: 14, marginLeft: -130, borderRadius: 7, background: "rgba(255,255,255,0.18)" }} />
        <div style={{ position: "absolute", left: "50%", bottom: 14, width: 40, height: 28, marginLeft: -20, background: "rgba(255,255,255,0.12)" }} />
      </div>
    </AbsoluteFill>
  );
}

function Scene({ kind, f, accent }: { kind: (typeof CH)[number]["kind"]; f: number; accent: string }) {
  const fill: CSSProperties = { position: "absolute", inset: 0 };
  switch (kind) {
    case "news":
      return (
        <div style={{ ...fill, background: "linear-gradient(135deg,#0b2a6b,#1d4ed8 55%,#0ea5e9)" }}>
          <div style={{ position: "absolute", left: 80, top: 110, width: 330, height: 330, borderRadius: "50%", background: "rgba(255,255,255,0.12)" }} />
          <div style={{ position: "absolute", left: 160, top: 170, width: 170, height: 210, borderRadius: "90px 90px 20px 20px", background: "rgba(255,255,255,0.22)" }} />
          <div style={{ position: "absolute", right: 120, top: 120, width: 380, height: 220, borderRadius: 18, background: "rgba(255,255,255,0.1)", border: "1px solid rgba(255,255,255,0.25)" }} />
          <div style={{ position: "absolute", left: 0, right: 0, bottom: 150, height: 44, background: "#dc2626", overflow: "hidden" }}>
            <div style={{ whiteSpace: "nowrap", color: "white", fontSize: 22, fontWeight: 700, lineHeight: "44px", transform: `translateX(${-((f * 4) % 900)}px)` }}>
              {"ÚLTIMA HORA · El clima de mañana · Mercados en alza · Agenda de la semana · ".repeat(4)}
            </div>
          </div>
        </div>
      );
    case "sport":
      return (
        <div style={{ ...fill, background: "linear-gradient(180deg,#14532d,#16a34a)" }}>
          {Array.from({ length: 8 }, (_, i) => (
            <div key={i} style={{ position: "absolute", top: 0, bottom: 0, left: `${i * 12.5}%`, width: "6.25%", background: "rgba(255,255,255,0.05)" }} />
          ))}
          <div style={{ position: "absolute", left: "50%", top: "50%", width: 220, height: 220, margin: "-110px 0 0 -110px", borderRadius: "50%", border: "4px solid rgba(255,255,255,0.5)" }} />
          <div style={{ position: "absolute", left: "50%", top: 0, bottom: 0, width: 4, marginLeft: -2, background: "rgba(255,255,255,0.5)" }} />
          <div style={{ position: "absolute", width: 26, height: 26, borderRadius: "50%", background: "white", left: `${30 + 40 * wave(f, 60)}%`, top: `${40 + 18 * Math.sin((f / 30) * Math.PI)}%` }} />
          <div style={{ position: "absolute", left: 30, top: 30, display: "flex", borderRadius: 10, overflow: "hidden", fontSize: 22, fontWeight: 800 }}>
            <span style={{ background: "white", color: "#111", padding: "8px 14px" }}>LOC 2</span>
            <span style={{ background: accent, color: "#111", padding: "8px 14px" }}>VIS 1</span>
            <span style={{ background: "rgba(0,0,0,0.6)", color: "white", padding: "8px 14px" }}>67′</span>
          </div>
        </div>
      );
    case "kids":
      return (
        <div style={{ ...fill, background: "linear-gradient(135deg,#f472b6,#fb923c 50%,#facc15)" }}>
          {Array.from({ length: 7 }, (_, i) => (
            <div key={i} style={{ position: "absolute", width: 90 + i * 14, height: 90 + i * 14, borderRadius: "50%", background: ["#ffffff55", "#a855f755", "#22d3ee55"][i % 3], left: `${(i * 14 + 6) % 90}%`, top: `${20 + 50 * wave(f, 60, i / 7)}%`, transform: "translate(-50%,-50%)" }} />
          ))}
        </div>
      );
    case "movie":
      return (
        <div style={{ ...fill, background: "radial-gradient(circle at 60% 40%,#f59e0b,#7c2d12 55%,#1c0a03)" }}>
          <div style={{ position: "absolute", left: 0, right: 0, top: 0, height: 70, background: "black" }} />
          <div style={{ position: "absolute", left: 0, right: 0, bottom: 0, height: 70, background: "black" }} />
          <div style={{ position: "absolute", left: `${20 + 10 * wave(f, 120)}%`, bottom: 70, width: 260, height: 300, borderRadius: "130px 130px 0 0", background: "rgba(0,0,0,0.45)" }} />
        </div>
      );
    case "music":
      return (
        <div style={{ ...fill, background: "linear-gradient(135deg,#312e81,#7c3aed 50%,#06b6d4)", display: "flex", alignItems: "flex-end", justifyContent: "center", gap: 14, paddingBottom: 150 }}>
          {Array.from({ length: 24 }, (_, i) => (
            <div key={i} style={{ width: 22, borderRadius: 11, background: i % 4 === 0 ? accent : "rgba(255,255,255,0.75)", height: 40 + 260 * wave(f, 20, i * 0.09) * (1 - Math.abs(i - 11.5) / 16) }} />
          ))}
        </div>
      );
  }
}
