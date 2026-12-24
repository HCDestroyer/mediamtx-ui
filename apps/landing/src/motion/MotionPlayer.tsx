// A Remotion composition playing in the page: muted, looping, no controls. It plays only while it is on screen
// (and never for visitors who asked for less motion: they get a still frame).
import { Player, type PlayerRef } from "@remotion/player";
import { useEffect, useRef, useState, type ComponentType } from "react";
import { HERO, HeroReel } from "./HeroReel";
import { PANEL, PanelDash } from "./PanelDash";
import { RADIO, RadioWave } from "./RadioWave";
import { TVZAP, TvZap } from "./TvZap";
import type { MotionProps } from "./shared";

const SCENES = {
  hero: { component: HeroReel, ...HERO, still: 40 },
  tv: { component: TvZap, ...TVZAP, still: 136 },
  radio: { component: RadioWave, ...RADIO, still: 30 },
  panel: { component: PanelDash, ...PANEL, still: 20 },
} as const;

export type SceneName = keyof typeof SCENES;

export default function MotionPlayer({ scene, accent, className, label }: { scene: SceneName; accent: string; className?: string; label: string }) {
  const s = SCENES[scene];
  const ref = useRef<PlayerRef>(null);
  const box = useRef<HTMLDivElement>(null);
  const [reduced] = useState(() => typeof matchMedia === "function" && matchMedia("(prefers-reduced-motion: reduce)").matches);

  useEffect(() => {
    const p = ref.current;
    const el = box.current;
    if (!p || !el) return;
    if (reduced) {
      p.seekTo(s.still);
      return;
    }
    const io = new IntersectionObserver(([e]) => (e?.isIntersecting ? p.play() : p.pause()), { threshold: 0.15 });
    io.observe(el);
    return () => io.disconnect();
  }, [reduced, s.still]);

  return (
    <div ref={box} className={className} role="img" aria-label={label}>
      <Player
        ref={ref}
        component={s.component as ComponentType<MotionProps>}
        inputProps={{ accent }}
        durationInFrames={s.durationInFrames}
        fps={s.fps}
        compositionWidth={s.width}
        compositionHeight={s.height}
        loop
        autoPlay={false}
        controls={false}
        clickToPlay={false}
        doubleClickToFullscreen={false}
        spaceKeyToPlayOrPause={false}
        initialFrame={s.still}
        style={{ width: "100%", height: "auto", aspectRatio: `${s.width} / ${s.height}` }}
      />
    </div>
  );
}
