import React from 'react';
import {AbsoluteFill, Audio, Img, Sequence, interpolate, spring, staticFile, useCurrentFrame, Easing} from 'remotion';
import {montserrat, oswald} from '../fonts';
import {PantallinVivo, LipCtx} from './PantallinVivo';
// @ts-ignore
import lipApp from '../../public/nodo/nodo_lip.json';
// @ts-ignore
import lipPanel from '../../public/nodo/panel_lip.json';
const LipRoot: React.FC<{lip: number[]; children: React.ReactNode}> = ({lip, children}) => <LipCtx.Provider value={{abs: useCurrentFrame(), lip}}>{children}</LipCtx.Provider>;

// Paleta NODO PLAY (kit de marca en public/nodo/brand)
const C = {bg: '#0b0c0f', lime: '#b8ff3d', white: '#ffffff', graphite: '#2b2d33', card: '#171920', dim: '#9aa0ad'};
const brand = (n: string) => staticFile(`nodo/brand/svg/${n}.svg`);
const ease = Easing.bezier(0.16, 1, 0.3, 1);
const clamp = {extrapolateLeft: 'clamp', extrapolateRight: 'clamp'} as const;
const lerp = (f: number, a: number, b: number, from: number, to: number, e = ease) =>
  interpolate(f, [a, b], [from, to], {...clamp, easing: e});

const Bg: React.FC = () => {
  const f = useCurrentFrame();
  return (
    <AbsoluteFill style={{background: C.bg}}>
      <AbsoluteFill style={{background: `radial-gradient(circle at ${50 + Math.sin(f / 90) * 18}% ${46 + Math.cos(f / 110) * 12}%, rgba(184,255,61,0.16), transparent 52%), radial-gradient(circle at ${75 - Math.sin(f / 70) * 15}% 85%, rgba(255,255,255,0.06), transparent 45%)`}} />
      <AbsoluteFill style={{backgroundImage: 'linear-gradient(rgba(255,255,255,0.06) 1px, transparent 1px), linear-gradient(90deg, rgba(255,255,255,0.06) 1px, transparent 1px)', backgroundSize: '80px 80px', transform: `perspective(900px) rotateX(60deg) translateY(${(f * 2) % 80}px) scale(2.2)`, transformOrigin: '50% 100%', opacity: 0.6}} />
    </AbsoluteFill>
  );
};

// Pantallín con vaivén (flota y saluda con un leve giro)
const Pantallin: React.FC<{h: number; mode?: '3d' | 'plano'; phase?: number; style?: React.CSSProperties}> = ({h, mode = '3d', phase = 0, style}) => {
  const f = useCurrentFrame();
  const bob = Math.sin((f + phase) / 14) * 10;
  const tilt = Math.sin((f + phase) / 22) * 3;
  return <Img src={brand(mode === '3d' ? 'pantallin-3d' : 'pantallin-plano')} style={{height: h, transform: `translateY(${bob}px) rotate(${tilt}deg)`, ...style}} />;
};

// ---- App screen (maqueta de la interfaz del reproductor) ----
const CH: [string, string][] = [
  ['DEPORTES 1', '#ff7a3d'], ['CINE HD', '#a78bfa'], ['NOTICIAS 24', '#4cc9f0'],
  ['SERIES', '#34d399'], ['MÚSICA', '#f472b6'], ['INFANTIL', '#fcd34d'],
  ['FÚTBOL', C.lime], ['DOCUMENTALES', '#60a5fa'], ['ESTRENOS', '#f87171'],
];
type Shot = {src: string; at: number};
const appImg = (n: string) => staticFile(`nodo/app/${n}.png`);
// Pantalla con capturas reales: cada captura entra con fundido en su cuadro `at`
const RealScreen: React.FC<{w: number; h: number; t: number; shots: Shot[]}> = ({w, h, t, shots}) => (
  <div style={{width: w, height: h, background: '#101216', position: 'relative', overflow: 'hidden'}}>
    {shots.map((sh, i) => (
      <Img key={i} src={sh.src} style={{position: 'absolute', inset: 0, width: '100%', height: '100%', objectFit: 'cover', opacity: i === 0 ? 1 : lerp(t, sh.at, sh.at + 10, 0, 1)}} />
    ))}
  </div>
);
const AppScreen: React.FC<{w: number; h: number; t: number; cols?: number; shots?: Shot[]}> = ({w, h, t, cols = 2, shots}) => {
  if (shots) return <RealScreen w={w} h={h} t={t} shots={shots} />;
  const rows = Math.ceil(9 / cols);
  const pad = w * 0.04;
  const gw = (w - pad * (cols + 1)) / cols;
  const hero = h * 0.3;
  const gh = (h - hero - pad * (rows + 3) - h * 0.09) / rows;
  const fs = Math.max(8, gw * 0.1);
  return (
    <div style={{width: w, height: h, background: C.bg, position: 'relative', overflow: 'hidden', fontFamily: oswald, color: C.white}}>
      <div style={{height: h * 0.09, display: 'flex', alignItems: 'center', padding: `0 ${pad}px`, justifyContent: 'space-between'}}>
        <div style={{display: 'flex', alignItems: 'center', gap: h * 0.012}}>
          <Img src={brand('icono-micro-lima')} style={{height: h * 0.06}} />
          <Img src={brand('wordmark-blanco')} style={{height: h * 0.04}} />
        </div>
        <div style={{fontSize: fs, background: C.lime, color: C.bg, padding: '2px 9px', borderRadius: 99, fontWeight: 600}}>● EN VIVO</div>
      </div>
      <div style={{margin: `0 ${pad}px`, height: hero, borderRadius: pad, background: `linear-gradient(120deg, ${C.lime}, #6fd400)`, position: 'relative', overflow: 'hidden', color: C.bg}}>
        <div style={{position: 'absolute', left: 0, top: 0, bottom: 0, width: '35%', background: '#ffffff55', transform: `skewX(-20deg) translateX(${((t * 6) % 300) - 100}%)`}} />
        <div style={{position: 'absolute', left: pad, bottom: pad, fontSize: fs * 2.2, fontWeight: 700}}>FINAL EN DIRECTO</div>
        <div style={{position: 'absolute', left: pad, bottom: pad + fs * 2.4, fontSize: fs, fontWeight: 600}}>● 4K · AHORA</div>
      </div>
      <div style={{display: 'grid', gridTemplateColumns: `repeat(${cols}, ${gw}px)`, gap: pad, padding: pad}}>
        {CH.map(([n, a], i) => {
          const o = lerp(t, i * 3, i * 3 + 14, 0, 1);
          return (
            <div key={n} style={{height: gh, borderRadius: pad * 0.7, background: C.card, borderLeft: `${Math.max(3, pad * 0.35)}px solid ${a}`, opacity: o, transform: `translateY(${(1 - o) * 20}px)`, display: 'flex', alignItems: 'flex-end', padding: pad * 0.6, fontSize: fs, fontWeight: 600, boxShadow: '0 6px 18px #0008'}}>{n}</div>
          );
        })}
      </div>
    </div>
  );
};

// ---- Dispositivos 3D ----
const Shell: React.FC<{w: number; h: number; r: number; bezel: number; children: React.ReactNode; style?: React.CSSProperties}> = ({w, h, r, bezel, children, style}) => (
  <div style={{width: w + bezel * 2, height: h + bezel * 2, borderRadius: r, background: `linear-gradient(145deg,#4a4d57,${C.graphite} 40%,#17181c)`, padding: bezel, boxShadow: `0 0 0 2px #ffffff26, 0 40px 80px #000c, 0 0 90px rgba(184,255,61,0.22)`, transformStyle: 'preserve-3d', ...style}}>
    <div style={{borderRadius: r * 0.7, overflow: 'hidden', width: w, height: h}}>{children}</div>
  </div>
);
const Phone: React.FC<{t: number; style?: React.CSSProperties; shots?: Shot[]}> = ({t, style, shots}) => (
  <Shell w={320} h={680} r={52} bezel={12} style={style}><AppScreen w={320} h={680} t={t} cols={2} shots={shots} /></Shell>
);
const Tablet: React.FC<{t: number; style?: React.CSSProperties; shots?: Shot[]}> = ({t, style, shots}) => (
  <Shell w={620} h={430} r={34} bezel={14} style={style}><AppScreen w={620} h={430} t={t} cols={3} shots={shots} /></Shell>
);
const Laptop: React.FC<{t: number; style?: React.CSSProperties; shots?: Shot[]}> = ({t, style, shots}) => (
  <div style={{transformStyle: 'preserve-3d', ...style}}>
    <Shell w={720} h={430} r={22} bezel={12}><AppScreen w={720} h={430} t={t} cols={3} shots={shots} /></Shell>
    <div style={{width: 820, height: 22, margin: '0 -50px', borderRadius: '0 0 30px 30px', background: 'linear-gradient(#4a4d57,#17181c)', boxShadow: '0 20px 40px #000a'}} />
  </div>
);
const Tv: React.FC<{t: number; style?: React.CSSProperties; shots?: Shot[]}> = ({t, style, shots}) => (
  <div style={{transformStyle: 'preserve-3d', ...style}}>
    <Shell w={960} h={540} r={20} bezel={10}><AppScreen w={960} h={540} t={t} cols={3} shots={shots} /></Shell>
    <div style={{width: 160, height: 60, margin: '0 auto', background: 'linear-gradient(#4a4d57,#17181c)', clipPath: 'polygon(25% 0,75% 0,100% 100%,0 100%)'}} />
    <div style={{width: 420, height: 14, margin: '0 auto', borderRadius: 8, background: '#23252d'}} />
  </div>
);

const Label: React.FC<{text: string; f: number; at: number; style?: React.CSSProperties}> = ({text, f, at, style}) => {
  const p = lerp(f, at, at + 18, 0, 1);
  return <div style={{position: 'absolute', fontFamily: oswald, fontWeight: 600, fontSize: 44, letterSpacing: 4, color: C.bg, background: C.lime, padding: '8px 28px', borderRadius: 99, opacity: p, transform: `translateY(${(1 - p) * 30}px)`, boxShadow: '0 10px 30px #0008', ...style}}>{text}</div>;
};
const Title: React.FC<{text: string; f: number; at?: number; size?: number; style?: React.CSSProperties}> = ({text, f, at = 0, size = 110, style}) => (
  <div style={{position: 'absolute', left: 0, right: 0, textAlign: 'center', fontFamily: montserrat, fontWeight: 900, fontSize: size, color: C.white, textShadow: '0 0 40px rgba(184,255,61,0.45)', ...style}}>
    {text.split(' ').map((wd, i) => {
      const p = lerp(f, at + i * 5, at + i * 5 + 16, 0, 1);
      return <span key={i} style={{display: 'inline-block', marginRight: size * 0.25, opacity: p, transform: `translateY(${(1 - p) * 60}px) scale(${0.9 + p * 0.1})`}}>{wd}</span>;
    })}
  </div>
);

// ---- Escenas ----
const Intro: React.FC<{pill?: string; pillW?: number}> = ({pill = 'pastilla-play-lima', pillW = 190}) => {
  const f = useCurrentFrame();
  const nodes = Array.from({length: 16}, (_, i) => ({x: 160 + ((i * 397) % 1600), y: 120 + ((i * 251) % 840)}));
  const conv = lerp(f, 20, 80, 0, 1);
  const pop = spring({frame: f - 78, fps: 30, config: {damping: 11, mass: 0.8}});
  const word = lerp(f, 100, 125, 0, 1);
  const pillP = lerp(f, 122, 142, 0, 1);
  const scale = lerp(f, 110, 200, 1, 1.12, Easing.inOut(Easing.quad));
  return (
    <AbsoluteFill>
      <svg width={1920} height={1080} style={{position: 'absolute'}}>
        {nodes.map((n, i) => {
          const m = nodes[(i + 3) % 16];
          const x = n.x + (960 - n.x) * conv, y = n.y + (500 - n.y) * conv, mx = m.x + (960 - m.x) * conv, my = m.y + (500 - m.y) * conv;
          return <g key={i} opacity={1 - lerp(f, 78, 100, 0, 1)}><line x1={x} y1={y} x2={mx} y2={my} stroke={C.lime} strokeOpacity={0.45} strokeWidth={2} /><circle cx={x} cy={y} r={8 + Math.sin(f / 6 + i) * 3} fill={i % 2 ? C.lime : C.white} /></g>;
        })}
      </svg>
      <AbsoluteFill style={{alignItems: 'center', justifyContent: 'center', transform: `scale(${scale})`}}>
        <div style={{transform: `scale(${pop}) translateY(${(1 - pop) * 80}px)`, opacity: Math.min(1, pop * 2)}}>
          <PantallinVivo h={470} start={78} build exitAt={97} wave={f > 84 && f < 140} talking={f > 82 && f < 138} />
        </div>
        <Img src={brand('wordmark-blanco')} style={{width: 520, marginTop: -10, opacity: word, transform: `translateY(${(1 - word) * 30}px)`}} />
        <Img src={brand(pill)} style={{width: pillW, marginTop: 6, opacity: pillP, transform: `scale(${0.8 + pillP * 0.2})`}} />
      </AbsoluteFill>
    </AbsoluteFill>
  );
};

const PhoneScene: React.FC = () => {
  const f = useCurrentFrame(); // 0..225
  const rotY = lerp(f, 0, 225, -35, 25, Easing.inOut(Easing.cubic));
  const rotX = lerp(f, 0, 225, 12, -6);
  const zoom = lerp(f, 0, 70, -900, 0) + lerp(f, 130, 225, 0, 420, Easing.in(Easing.cubic));
  const enter = lerp(f, 0, 30, 0, 1);
  const pres = lerp(f, 60, 90, 0, 1) * lerp(f, 185, 215, 1, 0);
  return (
    <AbsoluteFill style={{perspective: 1400, alignItems: 'center', justifyContent: 'center'}}>
      <div style={{transformStyle: 'preserve-3d', transform: `translateZ(${zoom}px) rotateX(${rotX}deg) rotateY(${rotY}deg)`, opacity: enter}}>
        <Phone t={f} />
        {[0, 1, 2].map((i) => {
          const p = lerp(f, 40 + i * 14, 70 + i * 14, 0, 1);
          return <div key={i} style={{position: 'absolute', top: 120 + i * 170, left: i % 2 ? 330 : -230, transform: `translateZ(${120 + i * 50}px) translateX(${(1 - p) * (i % 2 ? 200 : -200)}px)`, opacity: p, fontFamily: oswald, fontWeight: 600, fontSize: 34, color: C.bg, padding: '10px 22px', borderRadius: 18, background: C.lime, boxShadow: '0 20px 40px #0009', whiteSpace: 'nowrap'}}>{['● DEPORTES EN VIVO', '▶ PELÍCULAS Y SERIES', '★ TUS CANALES'][i]}</div>;
        })}
      </div>
      <div style={{position: 'absolute', right: 150, bottom: 110, opacity: pres, transform: `translateX(${(1 - pres) * 120}px)`}}><Pantallin h={300} mode="plano" phase={20} /></div>
      <Title text="TODO EN VIVO" f={f} at={90} size={120} style={{bottom: 30, opacity: lerp(f, 190, 215, 1, 0)}} />
    </AbsoluteFill>
  );
};

const DevicesScene: React.FC = () => {
  const f = useCurrentFrame(); // 0..155
  const orbit = lerp(f, 0, 155, -28, 28, Easing.inOut(Easing.sin));
  const zoom = lerp(f, 0, 155, -700, 150);
  const pop = (a: number) => spring({frame: f - a, fps: 30, config: {damping: 13}});
  const py = (a: number) => (1 - pop(a)) * 400;
  return (
    <AbsoluteFill style={{perspective: 1600}}>
      <div style={{position: 'absolute', inset: 0, transformStyle: 'preserve-3d', transform: `translateZ(${zoom}px) rotateY(${orbit}deg)`}}>
        <Tv t={f} style={{position: 'absolute', left: 480, top: 130, transform: `translateZ(-300px) translateY(${py(0)}px) scale(${0.8 + pop(0) * 0.2})`}} />
        <Laptop t={f} style={{position: 'absolute', left: -60, top: 500, transform: `translateZ(80px) rotateY(18deg) translateY(${py(20)}px)`}} />
        <Tablet t={f} style={{position: 'absolute', left: 1180, top: 540, transform: `translateZ(120px) rotateY(-18deg) translateY(${py(35)}px)`}} />
        <Phone t={f} style={{position: 'absolute', left: 850, top: 560, transform: `translateZ(300px) translateY(${py(50)}px) scale(.8)`}} />
      </div>
      <Label text="TEVÉ" f={f} at={10} style={{left: 880, top: 60}} />
      <Label text="COMPUTADORA" f={f} at={40} style={{left: 100, top: 440}} />
      <Label text="TABLET" f={f} at={65} style={{right: 140, top: 440}} />
      <Label text="CELULAR" f={f} at={90} style={{left: 835, bottom: 40}} />
    </AbsoluteFill>
  );
};


// ---- Panel de operación (capturas reales de la app en modo demo) ----
const cap = (n: string) => staticFile(`nodo/capturas/${n}.png`);
const Win: React.FC<{src: string; w: number; style?: React.CSSProperties; children?: React.ReactNode}> = ({src, w, style, children}) => (
  <div style={{width: w, borderRadius: 22, overflow: 'hidden', background: '#0b0c0f', boxShadow: `0 0 0 2px #ffffff22, 0 50px 100px #000d, 0 0 120px rgba(184,255,61,0.22)`, position: 'relative', ...style}}>
    <div style={{height: 38, background: '#1b1d24', display: 'flex', alignItems: 'center', gap: 9, padding: '0 16px'}}>
      {['#ff5f57', '#febc2e', C.lime].map((c) => <div key={c} style={{width: 12, height: 12, borderRadius: 99, background: c}} />)}
      <div style={{marginLeft: 16, fontFamily: oswald, fontSize: 16, color: C.dim, letterSpacing: 2}}>NODO · PANEL</div>
    </div>
    <div style={{position: 'relative'}}>
      <Img src={src} style={{width: '100%', display: 'block'}} />
      {children}
    </div>
  </div>
);
// Marco que pulsa sobre una zona de la captura (coordenadas en %)
const Hi: React.FC<{x: number; y: number; w: number; h: number; f: number; at: number}> = ({x, y, w, h, f, at}) => {
  const p = lerp(f, at, at + 14, 0, 1);
  const pulse = 1 + Math.sin(f / 5) * 0.012;
  return <div style={{position: 'absolute', left: `${x}%`, top: `${y}%`, width: `${w}%`, height: `${h}%`, border: `4px solid ${C.lime}`, borderRadius: 18, boxShadow: `0 0 30px rgba(184,255,61,0.6), inset 0 0 30px rgba(184,255,61,0.12)`, opacity: p, transform: `scale(${pulse})`}} />;
};
const PanelShot: React.FC<{seg: number; len: number; talk?: [number, number]}> = ({seg, len, talk = [18, 190]}) => {
  const f = useCurrentFrame();
  const W = 1440;
  const shots = ['panel-rutas', 'panel-canal', 'panel-servicios'];
  const rotY = lerp(f, 0, len, seg === 1 ? 12 : -14, seg === 1 ? -10 : 12, Easing.inOut(Easing.sin));
  const rotX = lerp(f, 0, len, 8, -3);
  const focus: [number, number, number][] = [[62, 24, 1.4], [82, 60, 1.5], [60, 36, 1.35]];
  const [fx, fy, fs] = focus[seg];
  const k = lerp(f, 40, 80, 1, fs, Easing.inOut(Easing.cubic)) * lerp(f, len - 40, len - 5, 1, 0.94);
  const enter = lerp(f, 0, 16, 0, 1);
  const labels = ['CANALES EN VIVO', 'MULTISTREAM Y VISTA PREVIA', 'SERVICIOS ESTABLES'];
  const phone = lerp(f, 118, 150, 0, 1);
  return (
    <AbsoluteFill style={{perspective: 1800, alignItems: 'center', justifyContent: 'center'}}>
      <div style={{transformStyle: 'preserve-3d', transform: `translateY(105px) rotateX(${rotX}deg) rotateY(${rotY}deg)`, opacity: enter}}>
        <div style={{transform: `translateX(${(0.5 - fx / 100) * W * (k - 1)}px) translateY(${(0.5 - fy / 100) * 940 * (k - 1) * 0.55}px) scale(${k})`, transformOrigin: '50% 50%'}}>
          <Win src={cap(shots[seg])} w={W}>
            {seg === 0 && <><Hi x={19.5} y={17} w={77} h={16} f={f} at={44} /><Hi x={19.5} y={41} w={77} h={38} f={f} at={100} /></>}
            {seg === 1 && <><Hi x={67.5} y={53} w={29.5} h={14} f={f} at={40} /><Hi x={67.5} y={68.5} w={29.5} h={20} f={f} at={100} /></>}
            {seg === 2 && <Hi x={19.5} y={31} w={77} h={9.5} f={f} at={40} />}
          </Win>
        </div>
      </div>
      <div style={{position: 'absolute', left: 0, right: 0, top: 44, textAlign: 'center', opacity: lerp(f, 10, 28, 0, 1), transform: `translateY(${lerp(f, 10, 28, -24, 0)}px)`}}>
        <span style={{fontFamily: oswald, fontWeight: 600, fontSize: 52, letterSpacing: 5, color: C.bg, background: C.lime, padding: '10px 38px', borderRadius: 99, boxShadow: '0 14px 40px #000a'}}>{labels[seg]}</span>
      </div>
      <div style={{position: 'absolute', left: 6, bottom: 12, zIndex: 8, opacity: lerp(f, 6, 22, 0, 1)}}>
        <PantallinVivo h={205} start={6} talking={f > talk[0] && f < talk[1]} look={[0.8, -0.2]} />
      </div>
      {seg === 2 && (
        <div style={{position: 'absolute', right: 110, bottom: 50, opacity: phone, transform: `translateY(${(1 - phone) * 200}px) rotate(${6 - phone * 6}deg)`}}>
          <div style={{width: 250, borderRadius: 40, overflow: 'hidden', border: '9px solid #2b2d33', boxShadow: `0 30px 70px #000c, 0 0 80px rgba(184,255,61,0.25)`}}><Img src={cap('movil-rutas')} style={{width: '100%', display: 'block'}} /></div>
          <div style={{textAlign: 'center', marginTop: 14, fontFamily: oswald, fontSize: 30, letterSpacing: 4, color: C.lime}}>TAMBIÉN EN EL CELULAR</div>
        </div>
      )}
    </AbsoluteFill>
  );
};

// Escena con la captura real del panel IPTV (servidor real, tema claro)
const PanelInicio: React.FC<{len: number}> = ({len}) => {
  const f = useCurrentFrame();
  const W = 1440;
  const rotY = lerp(f, 0, len, -16, 12, Easing.inOut(Easing.sin));
  const rotX = lerp(f, 0, len, 8, -3);
  const to2 = lerp(f, 225, 262, 0, 1, Easing.inOut(Easing.cubic));
  const fx = 55 + (40 - 55) * to2, fy = 30 + (80 - 30) * to2;
  const k = lerp(f, 50, 92, 1, 1.38, Easing.inOut(Easing.cubic)) * (1 + 0.1 * to2) * lerp(f, len - 40, len - 5, 1, 0.94);
  const enter = lerp(f, 0, 16, 0, 1);
  const label1 = lerp(f, 10, 28, 0, 1) * lerp(f, 215, 230, 1, 0);
  const label2 = lerp(f, 240, 258, 0, 1);
  const pill = (t: string, v: number) => <div style={{position: 'absolute', left: 0, right: 0, top: 44, textAlign: 'center', opacity: v, transform: `translateY(${(1 - v) * -24}px)`}}>
    <span style={{fontFamily: oswald, fontWeight: 600, fontSize: 52, letterSpacing: 5, color: C.bg, background: C.lime, padding: '10px 38px', borderRadius: 99, boxShadow: '0 14px 40px #000a'}}>{t}</span></div>;
  return (
    <AbsoluteFill style={{perspective: 1800, alignItems: 'center', justifyContent: 'center'}}>
      <div style={{transformStyle: 'preserve-3d', transform: `translateY(105px) rotateX(${rotX}deg) rotateY(${rotY}deg)`, opacity: enter}}>
        <div style={{transform: `translateX(${(0.5 - fx / 100) * W * (k - 1)}px) translateY(${(0.5 - fy / 100) * 900 * (k - 1) * 0.6}px) scale(${k})`, transformOrigin: '50% 50%'}}>
          <Win src={appImg('panel-desk-01-inicio')} w={W}>
            <Hi x={23} y={21} w={71.5} h={23} f={f} at={70} />
            <Hi x={23} y={51} w={71.5} h={9.5} f={f} at={250} />
            <Hi x={23} y={67.5} w={53.5} h={10.5} f={f} at={290} />
          </Win>
        </div>
      </div>
      <div style={{position: 'absolute', left: 6, bottom: 12, zIndex: 8, opacity: lerp(f, 6, 22, 0, 1)}}>
        <PantallinVivo h={205} start={6} talking={(f > 24 && f < 231) || (f > 240 && f < 393)} look={f < 230 ? [0.8, -0.3] : [0.8, 0.1]} />
      </div>
      {pill('TODO TU SERVICIO DE TV', label1)}
      {pill('QUIÉN PAGA Y QUIÉN VE AHORA', label2)}
    </AbsoluteFill>
  );
};

const PanelOutro: React.FC = () => {
  const f = useCurrentFrame(); // 0..255
  const mascot = spring({frame: f - 40, fps: 30, config: {damping: 12}});
  const code = lerp(f, 40, 70, 0, 1);
  return (
    <AbsoluteFill>
      <div style={{position: 'absolute', left: 130, top: 200, opacity: lerp(f, 0, 30, 0, 1), transform: `translateX(${lerp(f, 0, 40, -80, 0)}px)`}}>
        <Img src={brand('horizontal-transparente-blanco-panel')} style={{width: 860}} />
        <div style={{fontFamily: montserrat, fontWeight: 900, fontSize: 70, color: C.white, marginTop: 34, lineHeight: 1.05}}>INSTÁLALO CON<br /><span style={{color: C.lime}}>UNA SOLA LÍNEA</span></div>
        <div style={{marginTop: 36, padding: '22px 30px', borderRadius: 18, background: '#10121a', border: '2px solid #ffffff22', fontFamily: 'Consolas, monospace', fontSize: 30, color: C.lime, opacity: code, transform: `translateY(${(1 - code) * 30}px)`, boxShadow: '0 0 60px rgba(184,255,61,0.18)'}}>
          <span style={{color: C.dim}}>$ </span>curl -fsSL …/get.sh | sudo bash
        </div>
        <div style={{fontFamily: oswald, fontSize: 46, letterSpacing: 9, color: C.dim, marginTop: 34, opacity: lerp(f, 110, 140, 0, 1)}}>TU SEÑAL, BAJO CONTROL</div>
      </div>
      <div style={{position: 'absolute', right: 120, top: 150, transform: `scale(${mascot}) translateY(${(1 - mascot) * 120}px)`, opacity: Math.min(1, mascot * 2), transformOrigin: '50% 100%'}}>
        <PantallinVivo h={700} start={30} build exitAt={165} wave={f > 60 && f < 140} talking={f > 18 && f < 129} look={[-0.5, 0]} />
      </div>
    </AbsoluteFill>
  );
};

const SpeedScene: React.FC = () => {
  const f = useCurrentFrame(); // 0..125
  const z = lerp(f, 0, 125, 0.6, 3, Easing.in(Easing.cubic));
  return (
    <AbsoluteFill style={{alignItems: 'center', justifyContent: 'center'}}>
      <AbsoluteFill style={{transform: `scale(${z})`}}>
        {Array.from({length: 40}, (_, i) => {
          const a = (i / 40) * Math.PI * 2, r = 300 + ((f * 18 + i * 77) % 900);
          return <div key={i} style={{position: 'absolute', left: 960 + Math.cos(a) * r, top: 540 + Math.sin(a) * r * 0.6, width: 140, height: 5, borderRadius: 4, background: i % 2 ? C.lime : C.white, transform: `rotate(${a}rad)`, opacity: 0.8}} />;
        })}
      </AbsoluteFill>
      {['RÁPIDO', 'FLUIDO', 'SIN CORTES'].map((w, i) => {
        const s = i * 38, p = lerp(f, s, s + 12, 0, 1), o = lerp(f, s + 30, s + 38, 1, 0);
        return <div key={w} style={{position: 'absolute', fontFamily: montserrat, fontWeight: 900, fontSize: 200, color: i === 2 ? C.lime : C.white, opacity: p * (i < 2 ? o : 1), transform: `scale(${1.5 - p * 0.5})`, textShadow: '0 0 60px rgba(184,255,61,0.5)'}}>{w}</div>;
      })}
    </AbsoluteFill>
  );
};

const CtaScene: React.FC = () => {
  const f = useCurrentFrame(); // 0..210
  const zoomOut = lerp(f, 0, 90, 900, -150, Easing.out(Easing.cubic));
  const ry = lerp(f, 0, 210, 14, -10);
  const mascot = spring({frame: f - 85, fps: 30, config: {damping: 12}});
  return (
    <AbsoluteFill style={{perspective: 1800}}>
      <AbsoluteFill style={{alignItems: 'center', justifyContent: 'center', transformStyle: 'preserve-3d', transform: `translateZ(${zoomOut}px) rotateY(${ry}deg) translateY(-90px)`, opacity: lerp(f, 60, 100, 1, 0.12)}}>
        <Tv t={f} />
      </AbsoluteFill>
      <div style={{position: 'absolute', left: 130, top: 250, opacity: lerp(f, 70, 100, 0, 1), transform: `translateX(${lerp(f, 70, 110, -80, 0)}px)`}}>
        <Img src={brand('horizontal-transparente-blanco')} style={{width: 860}} />
        <div style={{fontFamily: montserrat, fontWeight: 900, fontSize: 74, color: C.white, marginTop: 30, lineHeight: 1.05}}>DESCARGA<br /><span style={{color: C.lime}}>NODO PLAY</span></div>
        <div style={{display: 'flex', gap: 22, marginTop: 36, opacity: lerp(f, 110, 135, 0, 1)}}>
          {['Google Play', 'App Store', 'Smart TV'].map((s) => <div key={s} style={{fontFamily: oswald, fontWeight: 600, fontSize: 40, color: C.bg, padding: '12px 34px', borderRadius: 16, background: C.lime}}>{s}</div>)}
        </div>
        <div style={{fontFamily: oswald, fontSize: 46, letterSpacing: 9, color: C.dim, marginTop: 34, opacity: lerp(f, 135, 160, 0, 1)}}>TU TELE, DONDE TÚ ESTÉS</div>
      </div>
      <div style={{position: 'absolute', right: 120, top: 150, transform: `scale(${mascot}) translateY(${(1 - mascot) * 120}px)`, opacity: Math.min(1, mascot * 2), transformOrigin: '50% 100%'}}>
        <Pantallin h={700} />
      </div>
    </AbsoluteFill>
  );
};

const Flash: React.FC<{cuts: number[]}> = ({cuts}) => {
  const f = useCurrentFrame();
  const v = cuts.reduce((m, at) => Math.max(m, lerp(f, at, at + 10, 0.8, 0, Easing.out(Easing.quad)) * (f >= at ? 1 : 0)), 0);
  return <AbsoluteFill style={{background: C.lime, opacity: v * 0.45, pointerEvents: 'none'}} />;
};

// ---- Motion graphics de Nodo TV, construidos a partir de las capturas reales ----
const GOLD = '#FFC83D', INK = '#101216', CARD = '#1A1D23', CHIP = '#262b34', MUTED = '#c3c8d2', OK = '#3DDC97';
const pop = (f: number, at: number, damping = 12) => spring({frame: f - at, fps: 30, config: {damping, mass: 0.8}});
const shot = (n: string) => appImg(n);
// Recorte de una captura de 1920x1080 (para sacar tarjetas de la interfaz real)
const Crop: React.FC<{src: string; x: number; y: number; w: number; h: number; scale?: number; r?: number; style?: React.CSSProperties}> = ({src, x, y, w, h, scale = 1, r = 18, style}) => (
  <div style={{width: w * scale, height: h * scale, overflow: 'hidden', borderRadius: r, position: 'relative', boxShadow: `0 0 0 2px #ffffff26, 0 30px 70px #000c, 0 0 70px rgba(184,255,61,0.2)`, ...style}}>
    <Img src={src} style={{position: 'absolute', left: -x * scale, top: -y * scale, width: 1920 * scale, height: 1080 * scale, maxWidth: 'none'}} />
  </div>
);
const Chip: React.FC<{text: string; on?: boolean; f: number; at: number}> = ({text, on, f, at}) => {
  const p = pop(f, at);
  return <div style={{fontFamily: montserrat, fontWeight: 800, fontSize: 30, color: on ? INK : '#fff', background: on ? GOLD : CHIP, padding: '12px 26px', borderRadius: 99, transform: `scale(${p}) translateY(${(1 - p) * 40}px)`, opacity: Math.min(1, p * 2), boxShadow: on ? `0 0 40px ${GOLD}66` : 'none'}}>{text}</div>;
};
const BigPill: React.FC<{text: string; v: number; top?: number; bottom?: number}> = ({text, v, top, bottom}) => (
  <div style={{position: 'absolute', left: 0, right: 0, top, bottom, textAlign: 'center', opacity: v, transform: `translateY(${(1 - v) * 26}px)`}}>
    <span style={{fontFamily: oswald, fontWeight: 600, fontSize: 52, letterSpacing: 5, color: C.bg, background: C.lime, padding: '10px 38px', borderRadius: 99, boxShadow: '0 14px 40px #000a'}}>{text}</span>
  </div>
);
const showWin = (f: number, a: number, b: number) => lerp(f, a, a + 12, 0, 1) * lerp(f, b - 12, b, 1, 0);
const flipY = (f: number, a: number, b: number) => lerp(f, a, a + 14, 80, 0, Easing.out(Easing.cubic)) + lerp(f, b - 14, b, 0, -80, Easing.in(Easing.cubic));

// 1) ENCENDER: el código que se dicta, el usuario y la contraseña, y la TV arranca sola
const SceneEncender: React.FC = () => {
  const f = useCurrentFrame(); // 0..216
  const code = 'FV6E-ATRR'.split('');
  const steps = ['Llama al operador o abre la app Nodo en tu móvil', 'Di o escribe el código de la pantalla', 'Listo: la TV arranca en el primer canal'];
  const talking = f > 18 && f < 190;
  const card = (a: number, b: number, z = 0): React.CSSProperties => ({position: 'absolute', left: 620, top: 160, width: 1150, opacity: showWin(f, a, b), transform: `perspective(1800px) rotateY(${flipY(f, a, b)}deg) translateZ(${z}px)`, transformOrigin: '50% 50%'});
  const ok = pop(f, 172, 8);
  return (
    <AbsoluteFill>
      <div style={{position: 'absolute', left: 120, top: 330, opacity: lerp(f, 0, 20, 0, 1)}}>
        <PantallinVivo h={430} start={4} talking={talking} look={[0.9, -0.1]} />
      </div>
      {/* tarjeta 1: código */}
      <div style={card(-14, 128)}>
        <div style={{background: CARD, borderRadius: 34, padding: '44px 54px', boxShadow: '0 40px 90px #000c, 0 0 90px rgba(255,200,61,0.12)', border: '2px solid #ffffff14'}}>
          <div style={{fontFamily: montserrat, fontWeight: 600, fontSize: 28, color: MUTED}}>Hola. Vamos a encender tu TV.</div>
          <div style={{fontFamily: montserrat, fontWeight: 900, fontSize: 50, color: '#F4F1EA', lineHeight: 1.1, marginTop: 8}}>Dinos este código por teléfono<br />o en la app del móvil</div>
          <div style={{display: 'flex', gap: 12, marginTop: 30}}>
            {code.map((ch, i) => {
              const p = pop(f, 10 + i * 5, 9);
              return ch === '-' ? <div key={i} style={{fontFamily: montserrat, fontWeight: 900, fontSize: 70, color: GOLD, width: 40, textAlign: 'center', opacity: p}}>–</div> :
                <div key={i} style={{fontFamily: montserrat, fontWeight: 900, fontSize: 74, color: GOLD, background: INK, width: 82, height: 104, borderRadius: 16, display: 'flex', alignItems: 'center', justifyContent: 'center', transform: `translateY(${(1 - p) * -60}px) scale(${0.6 + p * 0.4})`, opacity: Math.min(1, p * 2), boxShadow: `0 0 ${20 + Math.sin(f / 6 + i) * 8}px ${GOLD}55, inset 0 0 0 2px ${GOLD}44`}}>{ch}</div>;
            })}
          </div>
          <div style={{display: 'flex', gap: 16, marginTop: 34}}>
            {steps.map((t, i) => {
              const p = pop(f, 62 + i * 12);
              return <div key={i} style={{flex: 1, background: CHIP, borderRadius: 22, padding: '20px 22px', display: 'flex', gap: 16, alignItems: 'center', transform: `translateY(${(1 - p) * 50}px)`, opacity: Math.min(1, p * 2)}}>
                <div style={{width: 46, height: 46, borderRadius: 99, background: GOLD, color: INK, fontFamily: montserrat, fontWeight: 900, fontSize: 26, display: 'flex', alignItems: 'center', justifyContent: 'center', flexShrink: 0}}>{i + 1}</div>
                <div style={{fontFamily: montserrat, fontWeight: 700, fontSize: 24, color: '#fff', lineHeight: 1.2}}>{t}</div>
              </div>;
            })}
          </div>
        </div>
      </div>
      {/* tarjeta 2: usuario y contraseña (captura real) */}
      <div style={card(122, 176)}><Crop src={shot('tv-02-entrar')} x={0} y={0} w={1920} h={1080} scale={1150 / 1920} r={30} /></div>
      {/* tarjeta 3: la TV arranca */}
      <div style={card(170, 230)}>
        <Crop src={shot('tv-03-en-vivo')} x={0} y={0} w={1920} h={1080} scale={1150 / 1920} r={30} />
        <div style={{position: 'absolute', right: -40, top: -50, width: 150, height: 150, borderRadius: 99, background: OK, color: INK, fontSize: 96, fontWeight: 900, fontFamily: montserrat, display: 'flex', alignItems: 'center', justifyContent: 'center', transform: `scale(${ok})`, boxShadow: `0 0 80px ${OK}`}}>✓</div>
      </div>
      <BigPill text="CON UN CÓDIGO" v={lerp(f, 8, 24, 0, 1) * lerp(f, 108, 120, 1, 0)} bottom={50} />
      <BigPill text="O CON USUARIO Y CONTRASEÑA" v={lerp(f, 130, 144, 0, 1) * lerp(f, 164, 174, 1, 0)} bottom={50} />
      <BigPill text="LISTO EN SEGUNDOS" v={lerp(f, 182, 196, 0, 1)} bottom={50} />
    </AbsoluteFill>
  );
};

// 2) EN VIVO: mosaico en HD que se separa en tarjetas, cambio de canal con el control y la barra ahora/después
const SceneVivo: React.FC = () => {
  const f = useCurrentFrame(); // 0..240
  const talking = f > 12 && f < 229;
  const explode = lerp(f, 18, 60, 0, 1, Easing.out(Easing.cubic)) * lerp(f, 92, 124, 1, 0, Easing.inOut(Easing.cubic));
  const chNums = [1, 2, 4];
  const chIdx = f < 124 ? 0 : f < 152 ? 1 : f < 180 ? 2 : 0;
  const chShots = ['tv-03-en-vivo', 'tv-04-pantalla-completa', 'tv-05-cambio-canal', 'tv-03-en-vivo'];
  const rotY = lerp(f, 0, 240, -14, 14, Easing.inOut(Easing.sin));
  const tvScale = 1 - 0.0;
  const press = (at: number) => lerp(f, at, at + 4, 0, 1) * lerp(f, at + 4, at + 12, 1, 0);
  const ahora = lerp(f, 170, 220, 0.18, 0.62);
  const showBar = lerp(f, 170, 190, 0, 1);
  return (
    <AbsoluteFill style={{perspective: 1700, alignItems: 'center', justifyContent: 'center'}}>
      <div style={{position: 'absolute', right: 70, bottom: 60, zIndex: 5, opacity: lerp(f, 0, 20, 0, 1)}}>
        <PantallinVivo h={340} start={6} talking={talking} look={[-0.8, 0]} />
      </div>
      <div style={{transformStyle: 'preserve-3d', transform: `translateY(-30px) rotateY(${rotY}deg) rotateX(${lerp(f, 0, 240, 6, -3)}deg)`, opacity: lerp(f, 0, 16, 0, 1)}}>
        <div style={{opacity: 1 - explode * 0.85, transform: `scale(${1.3 - explode * 0.1})`}}>
          <Tv t={f} shots={[{src: shot(chShots[0]), at: 0}, {src: shot('tv-04-pantalla-completa'), at: 124}, {src: shot('tv-05-cambio-canal'), at: 152}, {src: shot('tv-03-en-vivo'), at: 180}]} />
        </div>
        {/* tarjetas que se separan del mosaico */}
        <div style={{position: 'absolute', left: -230, top: -40, transform: `translateZ(${explode * 110}px) translateX(${-explode * 50}px) scale(1.1)`, opacity: explode}}>
          <Crop src={shot('tv-03-en-vivo')} x={170} y={140} w={1050} h={610} scale={0.55} />
        </div>
        <div style={{position: 'absolute', left: 640, top: -150, transform: `translateZ(${explode * 150}px) translateY(${-explode * 30}px) scale(1.05)`, opacity: explode}}>
          <Crop src={shot('tv-03-en-vivo')} x={1230} y={150} w={680} h={270} scale={0.55} />
        </div>
        <div style={{position: 'absolute', left: 700, top: 150, transform: `translateZ(${explode * 130}px) translateX(${explode * 60}px) scale(1.05)`, opacity: explode}}>
          <Crop src={shot('tv-03-en-vivo')} x={1230} y={440} w={680} h={300} scale={0.55} />
        </div>
        <div style={{position: 'absolute', left: -60, top: 520, transform: `translateZ(${explode * 170}px) translateY(${explode * 40}px) scale(1.05)`, opacity: explode}}>
          <Crop src={shot('tv-03-en-vivo')} x={170} y={770} w={1700} h={250} scale={0.55} />
        </div>
      </div>
      <div style={{position: 'absolute', left: 0, right: 0, top: 110, textAlign: 'center', fontFamily: montserrat, fontWeight: 900, fontSize: 120, color: '#fff', opacity: explode * 0.0}} />
      {/* HD */}
      <div style={{position: 'absolute', left: 90, top: 170, opacity: explode, transform: `scale(${0.7 + explode * 0.3})`, fontFamily: montserrat, fontWeight: 900, fontSize: 110, zIndex: 6, color: C.lime, textShadow: `0 0 60px ${C.lime}88`}}>HD</div>
      {/* control remoto: arriba/abajo */}
      <div style={{position: 'absolute', left: 130, bottom: 120, opacity: showWin(f, 116, 184), transform: `translateY(${(1 - showWin(f, 116, 184)) * 50}px)`}}>
        <div style={{width: 150, height: 260, borderRadius: 40, background: 'linear-gradient(160deg,#2c2f38,#14161b)', border: '2px solid #ffffff22', boxShadow: '0 30px 60px #000c', display: 'flex', flexDirection: 'column', alignItems: 'center', justifyContent: 'center', gap: 26}}>
          <div style={{width: 76, height: 76, borderRadius: 99, background: lerp(f, 118, 124, 0, 1) * 0 + (press(118) + press(146) > 0.1 ? GOLD : CHIP), color: press(118) + press(146) > 0.1 ? INK : '#fff', fontSize: 38, display: 'flex', alignItems: 'center', justifyContent: 'center', fontFamily: montserrat, fontWeight: 900, transform: `scale(${1 - (press(118) + press(146)) * 0.12})`}}>▲</div>
          <div style={{width: 76, height: 76, borderRadius: 99, background: CHIP, color: '#fff', fontSize: 38, display: 'flex', alignItems: 'center', justifyContent: 'center', fontFamily: montserrat, fontWeight: 900}}>▼</div>
        </div>
      </div>
      {/* número de canal que cambia */}
      <div style={{position: 'absolute', right: 130, top: 120, opacity: showWin(f, 118, 186), display: 'flex', alignItems: 'center', gap: 18}}>
        <div style={{fontFamily: montserrat, fontWeight: 900, fontSize: 170, color: GOLD, lineHeight: 1, textShadow: `0 0 50px ${GOLD}88`}}>{chNums[chIdx]}</div>
      </div>
      {/* barra ahora / después (recorte real, ampliado) */}
      <div style={{position: 'absolute', left: 260, bottom: 90, opacity: showBar, transform: `translateY(${(1 - showBar) * 80}px) scale(${0.9 + showBar * 0.1})`}}>
        <Crop src={shot('tv-03-en-vivo')} x={0} y={780} w={1200} h={240} scale={0.95} />
        <div style={{position: 'absolute', left: 200, bottom: 62, width: 700, height: 10, borderRadius: 9, background: '#ffffff22'}}><div style={{width: `${ahora * 100}%`, height: '100%', borderRadius: 9, background: GOLD, boxShadow: `0 0 20px ${GOLD}`}} /></div>
      </div>
      <BigPill text="CANALES EN VIVO EN HD" v={lerp(f, 14, 28, 0, 1) * lerp(f, 100, 112, 1, 0)} top={46} />
      <BigPill text="CAMBIA CON UN BOTÓN" v={lerp(f, 122, 136, 0, 1) * lerp(f, 170, 180, 1, 0)} top={46} />
      <BigPill text="AHORA Y DESPUÉS, EN PANTALLA" v={lerp(f, 186, 200, 0, 1)} top={46} />
    </AbsoluteFill>
  );
};

// 3) LISTA y GUÍA: categorías, canales, favoritos, guía de varios días y recordatorio
const SceneLista: React.FC = () => {
  const f = useCurrentFrame(); // 0..192
  const talking = f > 12 && f < 182;
  const cats = ['Todos', 'NACIONALES', 'PELÍCULAS', 'ENTRETENIMIENTO', 'HOGAR'];
  const chans: [string, string, string, string][] = [['1', 'Mosaico Utz Go', 'Lo mejor de la semana', '#ffffff'], ['2', 'Utz Go', 'Música Utz', '#ffffff'], ['4', 'Noticias', 'Edición mediodía', '#2f8cff'], ['5', 'Deportes', 'Fútbol en vivo', '#ff9a2e'], ['6', 'Cine', 'Cine clásico', '#2fc8ff'], ['9', 'Series', 'Drama', '#9b6bff']];
  const star = pop(f, 66, 8);
  const guide = lerp(f, 98, 126, 0, 1, Easing.out(Easing.cubic));
  const bell = pop(f, 150, 7);
  const ring = Math.sin(f / 2.2) * 14 * lerp(f, 152, 176, 1, 0);
  return (
    <AbsoluteFill>
      <div style={{position: 'absolute', left: 90, top: 150, opacity: lerp(f, 0, 18, 0, 1)}}>
        <PantallinVivo h={300} start={4} talking={talking} look={[0.7, 0.2]} />
      </div>
      {/* categorías */}
      <div style={{position: 'absolute', left: 520, top: 140, display: 'flex', gap: 14}}>
        {cats.map((c, i) => <Chip key={c} text={c} on={i === 0 ? f < 40 : i === 1 ? f >= 40 : false} f={f} at={4 + i * 5} />)}
      </div>
      {/* tarjetas de canales */}
      <div style={{position: 'absolute', left: 520, top: 240, display: 'flex', gap: 22, opacity: lerp(f, 84, 100, 1, 0), transform: `translateX(${-lerp(f, 84, 100, 0, 80)}px)`}}>
        {chans.map(([n, name, sub, col], i) => {
          const p = pop(f, 14 + i * 6, 11);
          const fav = i === 0 ? star : 0;
          return <div key={n} style={{width: 232, background: CARD, borderRadius: 24, padding: '26px 16px 20px', textAlign: 'center', transform: `translateY(${(1 - p) * 140}px) scale(${0.8 + p * 0.2}) ${i === 0 ? `scale(${1 + fav * 0.06})` : ''}`, opacity: Math.min(1, p * 2), border: i === 0 && f > 64 ? `3px solid ${GOLD}` : '2px solid #ffffff10', boxShadow: i === 0 && f > 64 ? `0 0 40px ${GOLD}66` : 'none', position: 'relative'}}>
            <div style={{width: 92, height: 92, borderRadius: 22, background: col === '#ffffff' ? '#0b0c0f' : col, margin: '0 auto', display: 'flex', alignItems: 'center', justifyContent: 'center', fontFamily: montserrat, fontWeight: 900, fontSize: 52, color: col === '#ffffff' ? C.lime : '#fff', border: col === '#ffffff' ? '2px solid #ffffff22' : 'none'}}>{col === '#ffffff' ? '▶' : name[0]}</div>
            <div style={{fontFamily: montserrat, fontWeight: 800, fontSize: 24, color: '#fff', marginTop: 14}}>{n} {name}</div>
            <div style={{fontFamily: montserrat, fontWeight: 600, fontSize: 19, color: MUTED, marginTop: 4}}>{sub}</div>
            {i === 0 && <div style={{position: 'absolute', top: -26, right: -18, fontSize: 64, color: GOLD, transform: `scale(${fav}) rotate(${(1 - fav) * -90}deg)`, textShadow: `0 0 30px ${GOLD}`}}>★</div>}
          </div>;
        })}
      </div>
      {/* guía real, en 3D */}
      <div style={{position: 'absolute', left: 520, top: 190, perspective: 1600, opacity: guide}}>
        <div style={{transform: `rotateY(${(1 - guide) * 40}deg) translateX(${(1 - guide) * 300}px)`, transformOrigin: '0 50%'}}>
          <Crop src={shot('tv-09-guia-dias')} x={0} y={0} w={1920} h={1080} scale={0.66} r={26} />
          {/* recordatorio */}
          <div style={{position: 'absolute', right: 36, top: 36, background: GOLD, color: INK, fontFamily: montserrat, fontWeight: 900, fontSize: 30, padding: '12px 26px', borderRadius: 99, display: 'flex', gap: 12, alignItems: 'center', transform: `scale(${bell})`, boxShadow: `0 0 50px ${GOLD}88`}}>
            <span style={{display: 'inline-block', transform: `rotate(${ring}deg)`, transformOrigin: '50% 0'}}>🔔</span> Te avisamos cuando empiece
          </div>
        </div>
      </div>
      <BigPill text="POR CATEGORÍAS" v={lerp(f, 8, 22, 0, 1) * lerp(f, 56, 66, 1, 0)} bottom={46} />
      <BigPill text="FAVORITOS" v={lerp(f, 66, 80, 0, 1) * lerp(f, 100, 110, 1, 0)} bottom={46} />
      <BigPill text="GUÍA DE VARIOS DÍAS" v={lerp(f, 114, 128, 0, 1) * lerp(f, 142, 150, 1, 0)} bottom={46} />
      <BigPill text="CON RECORDATORIOS" v={lerp(f, 152, 166, 0, 1)} bottom={46} />
    </AbsoluteFill>
  );
};

const SceneDispositivos: React.FC = () => {
  const f = useCurrentFrame(); // 0..180
  const orbit = lerp(f, 0, 180, -28, 28, Easing.inOut(Easing.sin));
  const zoom = lerp(f, 0, 180, -700, 150);
  const p = (a: number) => spring({frame: f - a, fps: 30, config: {damping: 13}});
  const py = (a: number) => (1 - p(a)) * 400;
  return (
    <AbsoluteFill style={{perspective: 1600}}>
      <div style={{position: 'absolute', inset: 0, transformStyle: 'preserve-3d', transform: `translateZ(${zoom}px) rotateY(${orbit}deg)`}}>
        <Tv t={f} shots={[{src: shot('tv-03-en-vivo'), at: 0}]} style={{position: 'absolute', left: 480, top: 130, transform: `translateZ(-300px) translateY(${py(0)}px) scale(${0.8 + p(0) * 0.2})`}} />
        <Laptop t={f} shots={[{src: shot('tv-08-guia'), at: 0}]} style={{position: 'absolute', left: -60, top: 500, transform: `translateZ(80px) rotateY(18deg) translateY(${py(20)}px)`}} />
        <Tablet t={f} shots={[{src: shot('atv-05-lista'), at: 0}]} style={{position: 'absolute', left: 1180, top: 540, transform: `translateZ(120px) rotateY(-18deg) translateY(${py(35)}px)`}} />
        <Phone t={f} shots={[{src: shot('phone-08-guia'), at: 0}]} style={{position: 'absolute', left: 850, top: 560, transform: `translateZ(300px) translateY(${py(50)}px) scale(.8)`}} />
      </div>
      <div style={{position: 'absolute', left: 90, top: 70, zIndex: 6}}><PantallinVivo h={250} start={6} wave talking={f > 12 && f < 150} look={[0.6, 0.3]} /></div>
      <Label text="LG · SAMSUNG" f={f} at={10} style={{left: 700, top: 60}} />
      <Label text="NAVEGADOR" f={f} at={50} style={{left: 100, top: 440}} />
      <Label text="ANDROID TV" f={f} at={90} style={{right: 110, top: 440}} />
      <Label text="CELULAR" f={f} at={130} style={{left: 835, bottom: 40}} />
    </AbsoluteFill>
  );
};
const AppCta: React.FC = () => {
  const f = useCurrentFrame(); // 0..210
  const zoomOut = lerp(f, 0, 90, 900, -150, Easing.out(Easing.cubic));
  const ry = lerp(f, 0, 210, 14, -10);
  const mascot = spring({frame: f - 85, fps: 30, config: {damping: 12}});
  return (
    <AbsoluteFill style={{perspective: 1800}}>
      <AbsoluteFill style={{alignItems: 'center', justifyContent: 'center', transformStyle: 'preserve-3d', transform: `translateZ(${zoomOut}px) rotateY(${ry}deg) translateY(-90px)`, opacity: lerp(f, 60, 100, 1, 0.12)}}>
        <Tv t={f} shots={[{src: shot('atv-02-en-vivo'), at: 0}]} />
      </AbsoluteFill>
      <div style={{position: 'absolute', left: 130, top: 250, opacity: lerp(f, 70, 100, 0, 1), transform: `translateX(${lerp(f, 70, 110, -80, 0)}px)`}}>
        <Img src={brand('horizontal-transparente-blanco')} style={{width: 860}} />
        <div style={{fontFamily: montserrat, fontWeight: 900, fontSize: 74, color: C.white, marginTop: 30, lineHeight: 1.05}}>PÍDELO A<br /><span style={{color: C.lime}}>TU OPERADOR</span></div>
        <div style={{display: 'flex', gap: 18, marginTop: 36, opacity: lerp(f, 110, 135, 0, 1)}}>
          {['LG', 'Samsung', 'Android TV', 'Navegador'].map((x) => <div key={x} style={{fontFamily: oswald, fontWeight: 600, fontSize: 38, color: C.bg, padding: '12px 30px', borderRadius: 16, background: C.lime}}>{x}</div>)}
        </div>
        <div style={{fontFamily: oswald, fontSize: 46, letterSpacing: 9, color: C.dim, marginTop: 34, opacity: lerp(f, 135, 160, 0, 1)}}>TU TELE, DONDE TÚ ESTÉS</div>
      </div>
      <div style={{position: 'absolute', right: 120, top: 150, transformOrigin: '50% 100%', opacity: lerp(f, 80, 96, 0, 1)}}>
        <PantallinVivo h={700} start={88} build exitAt={82} wave={f > 100} talking={f > 18 && f < 86 ? false : f > 96 && f < 150} look={[-0.5, 0]} />
      </div>
    </AbsoluteFill>
  );
};

// Video 1: app Nodo Play (motion graphics a partir de las capturas reales de Nodo TV)
export const PromoNodo: React.FC = () => (
  <AbsoluteFill style={{background: C.bg}}><LipRoot lip={lipApp as number[]}>
    <Audio src={staticFile('nodo/nodo_mix.wav')} />
    <Bg />
    <Sequence from={0} durationInFrames={200}><Intro /></Sequence>
    <Sequence from={192} durationInFrames={224}><SceneEncender /></Sequence>
    <Sequence from={408} durationInFrames={248}><SceneVivo /></Sequence>
    <Sequence from={648} durationInFrames={200}><SceneLista /></Sequence>
    <Sequence from={840} durationInFrames={188}><SceneDispositivos /></Sequence>
    <Sequence from={1020} durationInFrames={210}><AppCta /></Sequence>
    <Flash cuts={[192, 408, 648, 840, 1020]} />
  </LipRoot></AbsoluteFill>
);

// Video 2: panel de operación Nodo Panel (captura real del panel IPTV + modo demo)
export const PromoPanel: React.FC = () => (
  <AbsoluteFill style={{background: C.bg}}><LipRoot lip={lipPanel as number[]}>
    <Audio src={staticFile('nodo/panel_mix.wav')} />
    <Bg />
    <Sequence from={0} durationInFrames={190}><Intro pill="pastilla-panel-lima" pillW={215} /></Sequence>
    <Sequence from={180} durationInFrames={424}><PanelInicio len={424} /></Sequence>
    <Sequence from={594} durationInFrames={214}><PanelShot seg={1} len={214} talk={[18, 182]} /></Sequence>
    <Sequence from={798} durationInFrames={232}><PanelShot seg={2} len={232} talk={[18, 200]} /></Sequence>
    <Sequence from={1020} durationInFrames={240}><PanelOutro /></Sequence>
    <Flash cuts={[180, 410, 594, 798, 1020]} />
  </LipRoot></AbsoluteFill>
);
