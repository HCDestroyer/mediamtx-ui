import { toast } from "@heroui/react";
import { fmt } from "../i18n/es";
import { enlace as E } from "../i18n/es/enlace";
import type { Plan } from "./api";

export { E, fmt };

/** What the program answered (in English) in the page's words. */
export function wordsFor(raw: string, port: number): string {
  if (/not one of a reception/.test(raw)) return E.address.bad;
  if (/no address to send/.test(raw)) return E.errors.noAddress;
  if (/port must be/.test(raw)) return E.errors.port;
  if (/bind|address already in use|Only one usage/i.test(raw)) return fmt(E.errors.busyPort, { port });
  if (/^dns:/.test(raw)) return E.errors.dns;
  if (raw === "full") return E.errors.full;
  if (/OBS does not answer/.test(raw)) return E.program.obsAway;
  if (/did not take the password/.test(raw)) return E.program.obsBadPassword;
  if (/OBS is streaming/.test(raw)) return E.errors.obsBusy;
  if (/OBS is recording/.test(raw)) return E.errors.obsActive;
  if (/remote control off/.test(raw)) return E.errors.obsOff;
  if (/there is no OBS/.test(raw)) return E.errors.obsMissing;
  if (/did not start streaming/.test(raw)) return E.errors.obsStart;
  if (/nothing lighter/.test(raw)) return E.errors.lightest;
  if (/a program is sending/.test(raw)) return E.errors.measureBusy;
  if (/no link reaches/.test(raw)) return E.errors.noLinks;
  if (/Failed to fetch|NetworkError/i.test(raw)) return E.lost;
  return fmt(E.errors.other, { why: raw });
}

export function say(e: unknown, port: number) {
  toast.danger(wordsFor(e instanceof Error ? e.message : String(e), port));
}

export const mbps = (v: number) => `${v.toLocaleString("es", { minimumFractionDigits: 1, maximumFractionDigits: 1 })} Mbps`;

/** «1080p · 60 cuadros · 7,5 Mbps»: the short side names the size, also when the picture is upright. */
export function planWords(p: Plan, video = p.video): string {
  const fps = (p.rate.num / p.rate.den).toLocaleString("es", { maximumFractionDigits: 2 });
  return `${Math.min(p.width, p.height)}p · ${fps} ${E.quality.frames} · ${mbps(video / 1000)}`;
}

export function size(bytes: number): string {
  const [v, unit] = bytes >= 1e9 ? [bytes / 1e9, "GB"] : [bytes / 1e6, "MB"];
  return `${v.toLocaleString("es", { maximumFractionDigits: unit === "GB" ? 2 : 0 })} ${unit}`;
}

export function clock(seconds: number): string {
  const s = Math.max(0, Math.floor(seconds));
  const two = (n: number) => String(n).padStart(2, "0");
  return `${Math.floor(s / 3600)}:${two(Math.floor(s / 60) % 60)}:${two(s % 60)}`;
}
