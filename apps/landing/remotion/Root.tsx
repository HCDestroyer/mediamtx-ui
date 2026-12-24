import { AbsoluteFill, Composition } from "remotion";
import type { ComponentType } from "react";
import { HERO, HeroReel } from "../src/motion/HeroReel";
import { PANEL, PanelDash } from "../src/motion/PanelDash";
import { RADIO, RadioWave } from "../src/motion/RadioWave";
import { TVZAP, TvZap } from "../src/motion/TvZap";
import type { MotionProps } from "../src/motion/shared";

const ACCENT = { accent: "#b8ff3d" };

/** The page draws them on its dark background; a video needs its own. */
function onDark(C: ComponentType<MotionProps>) {
  return function Dark(props: MotionProps) {
    return (
      <AbsoluteFill style={{ background: "radial-gradient(circle at 50% 40%, #101a2e, #05070d 70%)" }}>
        <C {...props} />
      </AbsoluteFill>
    );
  };
}

export function Root() {
  return (
    <>
      <Composition id="hero" component={onDark(HeroReel)} {...HERO} defaultProps={ACCENT} />
      <Composition id="tv" component={onDark(TvZap)} {...TVZAP} defaultProps={ACCENT} />
      <Composition id="radio" component={onDark(RadioWave)} {...RADIO} defaultProps={ACCENT} />
      <Composition id="panel" component={onDark(PanelDash)} {...PANEL} defaultProps={ACCENT} />
    </>
  );
}
