// The Nodo panel at a glance: counters, a chart that breathes and the activity feed. 8 s at 30 fps, looping.
import { AbsoluteFill, useCurrentFrame } from "remotion";
import { FONT, alpha, ease, groupNum, wave, type MotionProps } from "./shared";

export const PANEL = { width: 1280, height: 800, fps: 30, durationInFrames: 240 } as const;

const NAV = ["Inicio", "Canales", "Abonados", "Equipos de TV", "Radios", "Revendedores", "Sitio web"];
const FEED = [
  { t: "Equipo activado", d: "Habitación 204 · Hotel Sol", c: "#22c55e" },
  { t: "Pago confirmado", d: "Pedido N-7K3QA · Radio Pro", c: "#a3e635" },
  { t: "Nueva solicitud", d: "Cable Norte · Televisión", c: "#38bdf8" },
  { t: "Revendedor", d: "Creó 3 líneas nuevas", c: "#f59e0b" },
];
const BARS = [42, 55, 48, 62, 70, 66, 78, 74, 86, 80, 92, 88, 96, 90];

export function PanelDash({ accent }: MotionProps) {
  const f = useCurrentFrame();
  const active = Math.floor(f / 60) % 4; // the highlighted menu entry walks down and back
  const navIdx = [0, 3, 4, 6][active]!;
  const feedShift = (f % 60) / 60;
  const kpis = [
    { label: "Pantallas en línea", v: 3480 + 40 * Math.sin((f / 240) * Math.PI * 2) },
    { label: "Canales al aire", v: 112 },
    { label: "Oyentes de radio", v: 1240 + 30 * Math.sin((f / 120) * Math.PI * 2) },
    { label: "Pedidos del mes", v: 38 },
  ];
  return (
    <AbsoluteFill style={{ fontFamily: FONT, color: "white", padding: 34 }}>
      <div style={{ display: "flex", width: "100%", height: "100%", borderRadius: 26, overflow: "hidden", background: "#0a0f1a", border: "1px solid rgba(255,255,255,0.1)", boxShadow: `0 40px 120px ${alpha(accent, 0.15)}` }}>
        {/* sidebar */}
        <div style={{ width: 250, padding: 24, background: "#070b14", borderRight: "1px solid rgba(255,255,255,0.07)" }}>
          <div style={{ display: "flex", alignItems: "center", gap: 12, marginBottom: 30 }}>
            <div style={{ width: 40, height: 40, borderRadius: 12, background: accent, color: "#0a0f1a", fontWeight: 900, fontSize: 24, display: "flex", alignItems: "center", justifyContent: "center" }}>N</div>
            <div style={{ fontSize: 22, fontWeight: 800 }}>Nodo</div>
          </div>
          {NAV.map((n, i) => (
            <div key={n} style={{ position: "relative", padding: "12px 16px", marginBottom: 6, borderRadius: 12, fontSize: 18, fontWeight: 600, color: i === navIdx ? "#0a0f1a" : "rgba(255,255,255,0.7)", background: i === navIdx ? accent : "transparent" }}>
              {n}
            </div>
          ))}
        </div>
        {/* main */}
        <div style={{ flex: 1, padding: 30, display: "flex", flexDirection: "column", gap: 22 }}>
          <div style={{ display: "flex", justifyContent: "space-between", alignItems: "center" }}>
            <div>
              <div style={{ fontSize: 30, fontWeight: 800 }}>Buenos días</div>
              <div style={{ fontSize: 17, color: "rgba(255,255,255,0.55)" }}>Todo funciona con normalidad</div>
            </div>
            <div style={{ padding: "10px 18px", borderRadius: 999, background: alpha("#22c55e", 0.15), color: "#4ade80", fontWeight: 700, fontSize: 16 }}>● En línea</div>
          </div>
          <div style={{ display: "grid", gridTemplateColumns: "repeat(4, 1fr)", gap: 16 }}>
            {kpis.map((k) => (
              <div key={k.label} style={{ padding: 20, borderRadius: 18, background: "#0f1626", border: "1px solid rgba(255,255,255,0.07)" }}>
                <div style={{ fontSize: 15, color: "rgba(255,255,255,0.55)" }}>{k.label}</div>
                <div style={{ marginTop: 8, fontSize: 36, fontWeight: 800, fontVariantNumeric: "tabular-nums" }}>{groupNum(k.v)}</div>
              </div>
            ))}
          </div>
          <div style={{ display: "flex", gap: 16, flex: 1 }}>
            <div style={{ flex: 1.5, padding: 22, borderRadius: 18, background: "#0f1626", border: "1px solid rgba(255,255,255,0.07)", display: "flex", flexDirection: "column" }}>
              <div style={{ fontSize: 18, fontWeight: 700 }}>Pantallas por día</div>
              <div style={{ flex: 1, display: "flex", alignItems: "flex-end", gap: 10, marginTop: 16 }}>
                {BARS.map((h, i) => (
                  <div key={i} style={{ flex: 1, borderRadius: "8px 8px 3px 3px", height: `${h * (0.85 + 0.15 * wave(f, 80, i / BARS.length))}%`, background: i === BARS.length - 1 ? accent : alpha(accent, 0.3) }} />
                ))}
              </div>
            </div>
            <div style={{ flex: 1, padding: 22, borderRadius: 18, background: "#0f1626", border: "1px solid rgba(255,255,255,0.07)", overflow: "hidden" }}>
              <div style={{ fontSize: 18, fontWeight: 700, marginBottom: 12 }}>Actividad</div>
              <div style={{ position: "relative", height: 300, overflow: "hidden" }}>
                {[0, 1, 2, 3, 4].map((k) => {
                  const item = FEED[(Math.floor(f / 60) + FEED.length - k) % FEED.length]!;
                  const y = (k - 1 + ease(feedShift * 4 > 1 ? 1 : feedShift * 4)) * 76;
                  const op = k === 0 ? ease(Math.min(1, feedShift * 4)) : 1 - Math.max(0, (y - 220) / 76);
                  return (
                    <div key={k} style={{ position: "absolute", left: 0, right: 0, top: y, opacity: op, display: "flex", gap: 14, alignItems: "center", padding: "12px 14px", borderRadius: 14, background: "rgba(255,255,255,0.03)" }}>
                      <div style={{ width: 12, height: 12, borderRadius: 6, background: item.c, flexShrink: 0 }} />
                      <div>
                        <div style={{ fontSize: 17, fontWeight: 700 }}>{item.t}</div>
                        <div style={{ fontSize: 14, color: "rgba(255,255,255,0.55)" }}>{item.d}</div>
                      </div>
                    </div>
                  );
                })}
              </div>
            </div>
          </div>
        </div>
      </div>
    </AbsoluteFill>
  );
}
