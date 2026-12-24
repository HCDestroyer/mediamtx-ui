// Remotion Studio / render entry for the landing's motion graphics, to export them as video (social media, a TV
// loop at a fair): `npx remotion studio apps/landing/remotion/index.ts`, or
// `npx remotion render apps/landing/remotion/index.ts hero hero.mp4`. The page itself plays them live with
// @remotion/player (apps/landing/src/motion/MotionPlayer.tsx).
import { registerRoot } from "remotion";
import { Root } from "./Root";

registerRoot(Root);
