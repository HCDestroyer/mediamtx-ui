// The hero's motion graphic: the signals come in on the left, Nodo in the middle, and every screen on the right
// lights up with live channels. 8 s at 30 fps, looping.
import { AbsoluteFill, useCurrentFrame } from "remotion";
import { FONT, TAU, alpha, bezier, phase, sCurve, wave, type MotionProps, type Pt } from "./shared";

export const HERO = { width: 1200, height: 760, fps: 30, durationInFrames: 240 } as const;

const CORE: Pt = { x: 600, y: 380 };
const SOURCES: { p: Pt; label: string; kind: "dish" | "tower" | "cloud" }[] = [
  { p: { x: 150, y: 210 }, label: "Satélite", kind: "dish" },
  { p: { x: 150, y: 380 }, label: "Señal local", kind: "tower" },
  { p: { x: 150, y: 550 }, label: "Internet", kind: "cloud" },
];
const DEVICES: { p: Pt; kind: "tv" | "phone" | "laptop" | "radio" }[] = [
  { p: { x: 1010, y: 170 }, kind: "tv" },
  { p: { x: 1050, y: 330 }, kind: "phone" },
  { p: { x: 1010, y: 480 }, kind: "laptop" },
  { p: { x: 1050, y: 620 }, kind: "radio" },
];
const CHANNELS = [
  ["#2563eb", "#0ea5e9"],
  ["#16a34a", "#84cc16"],
  ["#db2777", "#f97316"],
  ["#7c3aed", "#06b6d4"],
] as const;
const CHIPS = ["Noticias", "Deportes", "Infantil", "Cine", "Música", "Radio"];

export function HeroReel({ accent }: MotionProps) {
  const f = useCurrentFrame();
  const inPaths = SOURCES.map((s) => sCurve({ x: s.p.x + 46, y: s.p.y }, { x: CORE.x - 70, y: CORE.y }));
  const outPaths = DEVICES.map((d) => sCurve({ x: CORE.x + 70, y: CORE.y }, { x: d.p.x - 70, y: d.p.y }));
  return (
    <AbsoluteFill style={{ fontFamily: FONT, color: "white" }}>
      <svg width={HERO.width} height={HERO.height} viewBox={`0 0 ${HERO.width} ${HERO.height}`}>
        <defs>
          <radialGradient id="hr-core" cx="50%" cy="50%" r="50%">
            <stop offset="0%" stopColor={alpha(accent, 0.55)} />
            <stop offset="60%" stopColor={alpha(accent, 0.08)} />
            <stop offset="100%" stopColor={alpha(accent, 0)} />
          </radialGradient>
          <linearGradient id="hr-line" x1="0" x2="1">
            <stop offset="0%" stopColor="rgba(255,255,255,0.05)" />
            <stop offset="100%" stopColor={alpha(accent, 0.45)} />
          </linearGradient>
          <linearGradient id="hr-line-out" x1="0" x2="1">
            <stop offset="0%" stopColor={alpha(accent, 0.45)} />
            <stop offset="100%" stopColor="rgba(255,255,255,0.08)" />
          </linearGradient>
          {CHANNELS.map(([a, b], i) => (
            <linearGradient key={i} id={`hr-ch${i}`} x1="0" y1="0" x2="1" y2="1">
              <stop offset="0%" stopColor={a} />
              <stop offset="100%" stopColor={b} />
            </linearGradient>
          ))}
        </defs>

        {/* faint grid */}
        {Array.from({ length: 13 }, (_, i) => (
          <line key={`v${i}`} x1={i * 100} y1={0} x2={i * 100} y2={HERO.height} stroke="rgba(255,255,255,0.035)" />
        ))}
        {Array.from({ length: 8 }, (_, i) => (
          <line key={`h${i}`} x1={0} y1={i * 100 + 30} x2={HERO.width} y2={i * 100 + 30} stroke="rgba(255,255,255,0.035)" />
        ))}

        {inPaths.map((p, i) => (
          <path key={`in${i}`} d={p.d} fill="none" stroke="url(#hr-line)" strokeWidth={2} />
        ))}
        {outPaths.map((p, i) => (
          <path key={`out${i}`} d={p.d} fill="none" stroke="url(#hr-line-out)" strokeWidth={2} />
        ))}

        {/* packets flowing in and out */}
        {inPaths.flatMap((p, i) =>
          [0, 1, 2].map((k) => {
            const t = phase(f, 80, k / 3 + i * 0.17);
            const pt = bezier(...p.c, t);
            return <circle key={`pi${i}${k}`} cx={pt.x} cy={pt.y} r={4} fill="white" opacity={Math.sin(Math.PI * t) * 0.9} />;
          }),
        )}
        {outPaths.flatMap((p, i) =>
          [0, 1, 2, 3].map((k) => {
            const t = phase(f, 60, k / 4 + i * 0.11);
            const pt = bezier(...p.c, t);
            return <circle key={`po${i}${k}`} cx={pt.x} cy={pt.y} r={4.5} fill={accent} opacity={Math.sin(Math.PI * t)} />;
          }),
        )}

        {/* the core */}
        <circle cx={CORE.x} cy={CORE.y} r={210} fill="url(#hr-core)" opacity={0.7 + 0.3 * wave(f, 60)} />
        {[0, 1, 2].map((k) => {
          const t = phase(f, 90, k / 3);
          return <circle key={`ring${k}`} cx={CORE.x} cy={CORE.y} r={80 + t * 150} fill="none" stroke={accent} strokeWidth={1.5} opacity={(1 - t) * 0.5} />;
        })}
        <g transform={`translate(${CORE.x} ${CORE.y}) rotate(${(f / 240) * 360})`}>
          <circle r={98} fill="none" stroke="rgba(255,255,255,0.12)" strokeDasharray="4 10" />
        </g>
        <Hexagon cx={CORE.x} cy={CORE.y} r={70} accent={accent} f={f} />

        {/* channels orbiting the core */}
        {CHIPS.map((label, i) => {
          const a = TAU * phase(f, 240, i / CHIPS.length);
          const x = CORE.x + Math.cos(a) * 185;
          const y = CORE.y + Math.sin(a) * 118;
          const front = Math.sin(a) > 0;
          return (
            <g key={label} transform={`translate(${x} ${y})`} opacity={front ? 1 : 0.35}>
              <rect x={-62} y={-20} width={124} height={40} rx={20} fill="rgba(10,14,24,0.9)" stroke={alpha(accent, front ? 0.7 : 0.2)} strokeWidth={1.5} />
              <text textAnchor="middle" y={7} fontSize={19} fill="white" fontWeight={700}>
                {label}
              </text>
            </g>
          );
        })}

        {SOURCES.map((s, i) => (
          <Source key={s.label} p={s.p} label={s.label} kind={s.kind} accent={accent} glow={wave(f, 80, -i * 0.17)} />
        ))}
        {DEVICES.map((d, i) => (
          <Device key={d.kind} p={d.p} kind={d.kind} f={f} i={i} accent={accent} />
        ))}
      </svg>
    </AbsoluteFill>
  );
}

function Hexagon({ cx, cy, r, accent, f }: { cx: number; cy: number; r: number; accent: string; f: number }) {
  const pts = Array.from({ length: 6 }, (_, i) => {
    const a = TAU * (i / 6) - Math.PI / 2;
    return `${cx + Math.cos(a) * r},${cy + Math.sin(a) * r}`;
  }).join(" ");
  const s = 1 + 0.04 * wave(f, 60);
  return (
    <g transform={`translate(${cx} ${cy}) scale(${s}) translate(${-cx} ${-cy})`}>
      <polygon points={pts} fill="#0b1220" stroke={accent} strokeWidth={3} />
      <text x={cx} y={cy + 17} textAnchor="middle" fontSize={50} fontWeight={800} fill={accent} letterSpacing={-2}>
        N
      </text>
    </g>
  );
}

function Source({ p, label, kind, accent, glow }: { p: Pt; label: string; kind: "dish" | "tower" | "cloud"; accent: string; glow: number }) {
  return (
    <g transform={`translate(${p.x} ${p.y})`}>
      <rect x={-46} y={-46} width={92} height={92} rx={22} fill="#0d1424" stroke={alpha(accent, 0.25 + 0.5 * glow)} strokeWidth={2} />
      <g stroke="white" strokeWidth={3} fill="none" strokeLinecap="round" strokeLinejoin="round">
        {kind === "dish" && (
          <>
            <path d="M-20,8 A26,26 0 0 1 14,-22" />
            <path d="M-20,8 L14,-22" />
            <path d="M-3,-7 L10,6" />
            <circle cx={12} cy={8} r={3} fill="white" />
            <path d="M-14,22 L0,4 L14,22" />
          </>
        )}
        {kind === "tower" && (
          <>
            <path d="M0,-8 L-14,24 M0,-8 L14,24 M-8,10 L8,10" />
            <circle cx={0} cy={-12} r={4} fill="white" />
            <path d="M-14,-22 A20,20 0 0 0 -14,-2 M14,-22 A20,20 0 0 1 14,-2" />
          </>
        )}
        {kind === "cloud" && <path d="M-18,14 H16 A12,12 0 0 0 14,-10 A16,16 0 0 0 -16,-6 A10,10 0 0 0 -18,14 Z" />}
      </g>
      <text y={76} textAnchor="middle" fontSize={20} fill="rgba(255,255,255,0.75)" fontWeight={600}>
        {label}
      </text>
    </g>
  );
}

function Screen({ x, y, w, h, f, i, rx = 6 }: { x: number; y: number; w: number; h: number; f: number; i: number; rx?: number }) {
  // Each screen zaps every 60 frames: the new channel fades in over the old one.
  const slot = Math.floor((f + i * 15) / 60);
  const t = ((f + i * 15) % 60) / 10;
  const cur = (slot + i) % CHANNELS.length;
  const prev = (cur + CHANNELS.length - 1) % CHANNELS.length;
  const clip = `hr-clip-${i}`;
  return (
    <g>
      <clipPath id={clip}>
        <rect x={x} y={y} width={w} height={h} rx={rx} />
      </clipPath>
      <g clipPath={`url(#${clip})`}>
        <rect x={x} y={y} width={w} height={h} fill={`url(#hr-ch${prev})`} />
        <rect x={x} y={y} width={w} height={h} fill={`url(#hr-ch${cur})`} opacity={Math.min(1, t)} />
        <circle cx={x + w * (0.3 + 0.4 * wave(f, 120, i * 0.2))} cy={y + h * 0.45} r={h * 0.32} fill="rgba(255,255,255,0.18)" />
        <rect x={x} y={y + h - h * 0.22} width={w} height={h * 0.22} fill="rgba(0,0,0,0.35)" />
        <rect x={x + 6} y={y + h - h * 0.13} width={(w - 12) * phase(f, 240, i * 0.25)} height={3} fill="white" opacity={0.85} />
      </g>
    </g>
  );
}

function Device({ p, kind, f, i, accent }: { p: Pt; kind: "tv" | "phone" | "laptop" | "radio"; f: number; i: number; accent: string }) {
  const lit = 0.5 + 0.5 * wave(f, 60, i * 0.25);
  return (
    <g transform={`translate(${p.x} ${p.y})`}>
      <circle r={78} fill={alpha(accent, 0.06 + 0.06 * lit)} />
      {kind === "tv" && (
        <>
          <rect x={-70} y={-44} width={140} height={86} rx={10} fill="#05070d" stroke="rgba(255,255,255,0.75)" strokeWidth={3} />
          <Screen x={-64} y={-38} w={128} h={74} f={f} i={i} />
          <path d="M-22,54 H22" stroke="rgba(255,255,255,0.75)" strokeWidth={4} strokeLinecap="round" />
        </>
      )}
      {kind === "phone" && (
        <>
          <rect x={-30} y={-56} width={60} height={112} rx={12} fill="#05070d" stroke="rgba(255,255,255,0.75)" strokeWidth={3} />
          <Screen x={-25} y={-48} w={50} h={46} f={f} i={i} />
          {[0, 1, 2].map((k) => (
            <rect key={k} x={-24} y={6 + k * 14} width={48 - k * 10} height={7} rx={3.5} fill={k === 0 ? accent : "rgba(255,255,255,0.25)"} />
          ))}
        </>
      )}
      {kind === "laptop" && (
        <>
          <rect x={-62} y={-44} width={124} height={78} rx={8} fill="#05070d" stroke="rgba(255,255,255,0.75)" strokeWidth={3} />
          <Screen x={-56} y={-38} w={112} h={66} f={f} i={i} rx={4} />
          <path d="M-80,40 H80 L70,50 H-70 Z" fill="rgba(255,255,255,0.75)" />
        </>
      )}
      {kind === "radio" && (
        <>
          <circle r={36} fill="#05070d" stroke="rgba(255,255,255,0.75)" strokeWidth={3} />
          {Array.from({ length: 9 }, (_, k) => {
            const h = 8 + 26 * wave(f, 30, k * 0.13 + i * 0.1) * (1 - Math.abs(k - 4) / 6);
            return <rect key={k} x={-24 + k * 6} y={-h / 2} width={3.5} height={h} rx={1.75} fill={accent} />;
          })}
          <text y={64} textAnchor="middle" fontSize={17} fontWeight={800} fill="rgba(255,255,255,0.85)" letterSpacing={2}>
            AL AIRE
          </text>
        </>
      )}
    </g>
  );
}
