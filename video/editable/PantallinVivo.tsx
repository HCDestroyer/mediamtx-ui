import React from 'react';
import {Easing, interpolate, spring, useCurrentFrame} from 'remotion';

// Contexto de sincronía: cuadro absoluto del video + nivel de voz por cuadro
export const LipCtx = React.createContext<{abs: number; lip: number[]} | null>(null);

// Pantallín 3D con vida: capas con profundidad real (translateZ), parpadeo, mirada, boca que habla,
// antenas que ondean, ondas de señal, brazo que saluda y respiración. Misma geometría que el logo.
const L = '#b8ff3d', G_HI = '#4a4d57', G_LO = '#17181c', RIM = '#6a6f7d', W = '#ffffff';

type Props = {
  h: number;
  start?: number; // cuadro en que entra
  talking?: boolean; // boca que habla
  wave?: boolean; // saluda con el brazo
  look?: [number, number]; // mirada (-1..1, -1..1)
  tilt?: [number, number]; // inclinación extra (grados X, Y)
  mood?: 'feliz' | 'sorprendido';
  build?: boolean; // se arma pieza por pieza al entrar
  exitAt?: number; // cuadro local en que se desarma
  style?: React.CSSProperties;
};

const Defs: React.FC<{id: string}> = ({id}) => (
  <defs>
    <linearGradient id={`gb${id}`} x1="0" y1="0" x2="0" y2="1"><stop offset="0" stopColor={G_HI} /><stop offset="1" stopColor={G_LO} /></linearGradient>
    <linearGradient id={`gs${id}`} x1="0" y1="0" x2="1" y2="1"><stop offset="0" stopColor="#20232b" /><stop offset="1" stopColor="#030304" /></linearGradient>
    <radialGradient id={`gw${id}`} cx=".35" cy=".3" r=".8"><stop offset="0" stopColor="#fff" /><stop offset="1" stopColor="#9aa0ad" /></radialGradient>
    <radialGradient id={`gl${id}`} cx=".35" cy=".3" r=".8"><stop offset="0" stopColor="#e4ff94" /><stop offset="1" stopColor="#7fc200" /></radialGradient>
    <filter id={`glow${id}`} x="-50%" y="-50%" width="200%" height="200%"><feGaussianBlur stdDeviation="2.4" /></filter>
  </defs>
);

export const PantallinVivo: React.FC<Props> = ({h, start = 0, talking = false, wave = false, look, tilt = [0, 0], mood = 'feliz', build = false, exitAt, style}) => {
  const lc = React.useContext(LipCtx);
  const f = useCurrentFrame() - start;
  const id = React.useId().replace(/:/g, '');
  const k = h / 132;
  const pop = spring({frame: Math.max(0, f), fps: 30, config: {damping: 10, mass: 0.7}});
  const bob = Math.sin(f / 15) * 5;
  const breathe = 1 + Math.sin(f / 15) * 0.012;
  // parpadeo cada ~96 cuadros, 6 cuadros de duración
  const bp = ((f % 96) + 96) % 96;
  const blink = bp < 6 ? 1 - Math.sin((bp / 6) * Math.PI) * 0.92 : 1;
  // mirada: automática (recorre la pantalla) o dirigida
  const lx = look ? look[0] : Math.sin(f / 38) * 0.8 * (Math.sin(f / 91) > 0.2 ? 1 : 0.2);
  const ly = look ? look[1] : Math.sin(f / 53) * 0.35;
  // boca
  const lipv = lc ? (lc.lip[Math.min(lc.abs, lc.lip.length - 1)] ?? 0) : null;
  const talk = lipv !== null ? lipv : talking ? (Math.sin(f * 0.9) * 0.5 + 0.5) * (Math.sin(f * 0.37) * 0.3 + 0.7) : 0;
  const mouthOpen = mood === 'sorprendido' ? 0.85 : talk;
  const mouthW = lipv !== null ? 1 + Math.sin(f * 1.3) * 0.08 : 1;
  // antenas
  const antL = Math.sin(f / 11) * 5 + (look ? 0 : Math.sin(f / 29) * 2);
  const antR = Math.sin(f / 11 + 1.6) * 5;
  const pulse = 0.5 + 0.5 * Math.sin(f / 7);
  // ondas de señal
  const waves = [0, 1, 2].map((i) => {
    const p = (((f + i * 20) % 60) + 60) % 60 / 60;
    return {r: 10 + p * 34, o: (1 - p) * 0.55};
  });
  // brazo que saluda
  const armR = wave ? Math.sin(f / 4) * 22 - 18 : Math.sin(f / 15 + 1) * 4;
  const armL = Math.sin(f / 15) * 3;
  // 3D
  const rotY = Math.sin(f / 50) * 10 + tilt[1] + (look ? look[0] * 8 : 0);
  const rotX = Math.cos(f / 60) * 4 + tilt[0] - (look ? look[1] * 6 : 0);
  const scan = (((f * 1.6) % 110) + 110) % 110 - 30;
  // armado / desarmado: cada pieza llega desde afuera con rebote y se acopla al cuerpo
  const part = (i: number) => {
    let p = 1;
    if (build) p = interpolate(f - i * 6, [0, 26], [0, 1], {extrapolateLeft: 'clamp', extrapolateRight: 'clamp', easing: Easing.out(Easing.back(1.8))});
    if (exitAt !== undefined) {
      const q = interpolate(f - exitAt - (5 - i) * 4, [0, 20], [0, 1], {extrapolateLeft: 'clamp', extrapolateRight: 'clamp', easing: Easing.in(Easing.back(1.5))});
      p = Math.min(p, 1 - q);
    }
    return p;
  };
  const OFF = [
    {x: 0, y: 0, z: 0, r: 0, s: 0.2}, // 0 sombra
    {x: 0, y: 90, z: -140, r: -25, s: 0.5}, // 1 cuerpo
    {x: 0, y: 20, z: 60, r: 70, s: 1.9}, // 2 brazos
    {x: -30, y: -120, z: 40, r: 18, s: 0.7}, // 3 cabeza
    {x: 0, y: 0, z: 190, r: 0, s: 0.2}, // 4 cara
    {x: 20, y: -160, z: 90, r: -35, s: 0.4}, // 5 antenas
  ];
  const layer = (z: number, i = 0): React.CSSProperties => {
    const p = part(i), o = OFF[i], d = 1 - p;
    const tr = d === 0 ? '' : ` translate3d(${o.x * d * k}px, ${o.y * d * k}px, ${o.z * d * k}px) rotateZ(${o.r * d}deg) scale(${1 - (1 - o.s) * Math.min(1, d)})`;
    return {position: 'absolute', left: 0, top: 0, width: 120 * k, height: 132 * k, transform: `translateZ(${z * k}px)${tr}`, overflow: 'visible', opacity: Math.min(1, Math.max(0, p * 3))};
  };
  const vb = '0 0 120 132';
  const body = `url(#gb${id})`;
  const eyeS = mood === 'sorprendido' ? 1.15 : 1;
  return (
    <div style={{width: 120 * k, height: 132 * k, perspective: 900 * k, transform: `translateY(${bob * k}px) scale(${(build ? 1 : pop) * breathe})`, opacity: build ? 1 : Math.min(1, pop * 2), ...style}}>
      <div style={{width: '100%', height: '100%', position: 'relative', transformStyle: 'preserve-3d', transform: `rotateX(${rotX}deg) rotateY(${rotY}deg)`}}>
        {/* sombra en el piso */}
        <svg viewBox={vb} style={layer(-34, 0)}>
          <ellipse cx="60" cy="128" rx={30 - bob * 0.5} ry="3.6" fill="#000" opacity={0.35} />
        </svg>
        {/* patas y cuerpo */}
        <svg viewBox={vb} style={layer(-12, 1)}>
          <Defs id={id} />
          <rect x="46" y="118" width="9" height="11" rx="4.5" fill={body} stroke={G_LO} strokeWidth="2" />
          <rect x="65" y="118" width="9" height="11" rx="4.5" fill={body} stroke={G_LO} strokeWidth="2" />
          <rect x="40" y="98" width="40" height="23" rx="11" fill={body} stroke={G_LO} strokeWidth="2" />
          <path d="M57 104L57 114L66 109Z" fill={L} stroke={L} strokeWidth="2.2" strokeLinejoin="round" transform={`translate(60 109) scale(${1 + pulse * 0.14}) translate(-60 -109)`} />
        </svg>
        {/* brazos */}
        <svg viewBox={vb} style={layer(14, 2)}>
          <g transform={`rotate(${armL} 42 108)`}>
            <path d="M42 108Q26 110 21 122" fill="none" stroke={RIM} strokeWidth="10" strokeLinecap="round" />
            <path d="M42 108Q26 110 21 122" fill="none" stroke={body} strokeWidth="6.5" strokeLinecap="round" />
            <circle cx="21" cy="123" r="5" fill={`url(#gw${id})`} />
          </g>
          <g transform={`rotate(${armR} 78 108)`}>
            <path d="M78 108Q108 110 113 90" fill="none" stroke={RIM} strokeWidth="10" strokeLinecap="round" />
            <path d="M78 108Q108 110 113 90" fill="none" stroke={body} strokeWidth="6.5" strokeLinecap="round" />
            <circle cx="113" cy="88" r="5.5" fill={`url(#gw${id})`} />
          </g>
        </svg>
        {/* cabeza */}
        <svg viewBox={vb} style={layer(0, 3)}>
          <rect x="14" y="34" width="92" height="66" rx="21" fill={body} stroke={G_LO} strokeWidth="2" />
          <path d="M22 46Q22 38 33 38L78 38Q54 44 28 60Z" fill="#fff" opacity=".2" />
          <rect x="23" y="43" width="74" height="48" rx="13" fill={`url(#gs${id})`} />
        </svg>
        {/* cara (sobresale de la pantalla) */}
        <svg viewBox={vb} style={layer(7, 4)}>
          <g transform={`translate(${lx * 3.2} ${ly * 2.4})`}>
            <g opacity=".6" filter={`url(#glow${id})`}>
              <rect x="41" y={61.5 - 7.5 * blink * eyeS} width="9" height={15 * blink * eyeS} rx="4.5" fill={L} />
              <rect x="70" y={61.5 - 7.5 * blink * eyeS} width="9" height={15 * blink * eyeS} rx="4.5" fill={L} />
            </g>
            <rect x="41" y={61.5 - 7.5 * blink * eyeS} width="9" height={15 * blink * eyeS} rx="4.5" fill={L} />
            <rect x="70" y={61.5 - 7.5 * blink * eyeS} width="9" height={15 * blink * eyeS} rx="4.5" fill={L} />
            {mouthOpen > 0.08 ? (
              <ellipse cx="60" cy="80" rx={(7 + mouthOpen * 2) * mouthW} ry={1.5 + mouthOpen * 6} fill={L} />
            ) : (
              <path d="M51 78Q60 86 69 78" fill="none" stroke={L} strokeWidth="4" strokeLinecap="round" />
            )}
          </g>
          <circle cx="87" cy="52" r="3.4" fill={W} opacity={0.75 + pulse * 0.25} />
          <clipPath id={`cp${id}`}><rect x="23" y="43" width="74" height="48" rx="13" /></clipPath>
          <g clipPath={`url(#cp${id})`}><rect x={scan} y="43" width="14" height="48" fill="#fff" opacity=".07" transform="skewX(-18)" /></g>
        </svg>
        {/* antenas, nodos y ondas de señal */}
        <svg viewBox={vb} style={layer(18, 5)}>
          {waves.map((w, i) => (
            <g key={i}>
              <circle cx="34" cy="15" r={w.r} fill="none" stroke={L} strokeWidth="1.6" opacity={w.o} />
              <circle cx="86" cy="15" r={w.r} fill="none" stroke={L} strokeWidth="1.6" opacity={w.o} />
            </g>
          ))}
          <path d="M34 16Q60 -4 86 16" fill="none" stroke={L} strokeWidth="2.5" strokeDasharray="2 4.5" strokeDashoffset={-f * 0.6} strokeLinecap="round" />
          <g transform={`rotate(${antL} 48 36)`}>
            <path d="M48 36L34 17" stroke={RIM} strokeWidth="4.5" strokeLinecap="round" />
            <circle cx="34" cy="15" r={6.5 + pulse * 0.8} fill={`url(#gw${id})`} />
            <circle cx="32" cy="13" r="2" fill="#fff" opacity=".8" />
          </g>
          <g transform={`rotate(${antR} 72 36)`}>
            <path d="M72 36L86 17" stroke={RIM} strokeWidth="4.5" strokeLinecap="round" />
            <circle cx="86" cy="15" r={6.5 + (1 - pulse) * 0.8} fill={`url(#gl${id})`} />
            <circle cx="84" cy="13" r="2" fill="#fff" opacity=".7" />
          </g>
        </svg>
      </div>
    </div>
  );
};
