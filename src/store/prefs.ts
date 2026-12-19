import { create } from "zustand";
import { persist } from "zustand/middleware";

export type ThemePref = "system" | "light" | "dark";

/** The colour themes: the accent that marks the active section, the main button and focus. Lima is the Nodo Play
 * brand's and the default. */
export const ACCENTS = ["lima", "azul", "ambar", "verde", "coral", "violeta", "grafito"] as const;
export type AccentPref = (typeof ACCENTS)[number];

/** Text size: "big" scales the whole panel (everything is sized in rem). */
export type TextSizePref = "normal" | "big";

export const POLL_INTERVALS_MS = [1000, 2000, 5000, 10000] as const;
export type PollIntervalMs = (typeof POLL_INTERVALS_MS)[number];

/** Minutes of inactivity before the panel locks itself; 0 means never. */
export const AUTO_LOCK_MINUTES = [5, 15, 30, 0] as const;
export type AutoLockMinutes = (typeof AUTO_LOCK_MINUTES)[number];

interface PrefsState {
  theme: ThemePref;
  accent: AccentPref;
  textSize: TextSizePref;
  /** Folding menu groups the person opened or closed; a group left out keeps its default. */
  navOpen: Partial<Record<string, boolean>>;
  setNavOpen: (group: string, open: boolean) => void;
  /** The desktop menu folded to icons. */
  navRail: boolean;
  setNavRail: (rail: boolean) => void;
  setAccent: (accent: AccentPref) => void;
  setTextSize: (textSize: TextSizePref) => void;
  /** Dashboard refresh interval (used from phase 2). */
  pollIntervalMs: PollIntervalMs;
  autoLockMinutes: AutoLockMinutes;
  setAutoLockMinutes: (value: AutoLockMinutes) => void;
  setTheme: (theme: ThemePref) => void;
  setPollIntervalMs: (value: PollIntervalMs) => void;
}

// The storage key is also read by the inline script in index.html.
export const usePrefs = create<PrefsState>()(
  persist(
    (set) => ({
      theme: "system",
      accent: "lima",
      textSize: "normal",
      navOpen: {},
      setNavOpen: (group, open) => set((s) => ({ navOpen: { ...s.navOpen, [group]: open } })),
      navRail: false,
      setNavRail: (navRail) => set({ navRail }),
      setAccent: (accent) => set({ accent }),
      setTextSize: (textSize) => set({ textSize }),
      pollIntervalMs: 2000,
      autoLockMinutes: 15,
      setAutoLockMinutes: (autoLockMinutes) => set({ autoLockMinutes }),
      setTheme: (theme) => set({ theme }),
      setPollIntervalMs: (pollIntervalMs) => set({ pollIntervalMs }),
    }),
    { name: "nodo:prefs", version: 1 },
  ),
);

export function resolveTheme(theme: ThemePref): "light" | "dark" {
  if (theme !== "system") return theme;
  return typeof matchMedia === "function" && matchMedia("(prefers-color-scheme: dark)").matches
    ? "dark"
    : "light";
}

export function applyTheme(theme: ThemePref, accent: AccentPref = usePrefs.getState().accent, textSize: TextSizePref = usePrefs.getState().textSize): void {
  const resolved = resolveTheme(theme);
  const root = document.documentElement;
  root.classList.toggle("dark", resolved === "dark");
  root.setAttribute("data-theme", resolved);
  root.setAttribute("data-accent", ACCENTS.includes(accent) ? accent : "lima");
  root.setAttribute("data-text", textSize === "big" ? "big" : "normal");
}

/** Keeps the document theme in sync with the preference and the OS setting. */
export function startThemeSync(): () => void {
  applyTheme(usePrefs.getState().theme);
  const unsubscribe = usePrefs.subscribe((state, previous) => {
    if (state.theme !== previous.theme || state.accent !== previous.accent || state.textSize !== previous.textSize) {
      applyTheme(state.theme, state.accent, state.textSize);
    }
  });
  const media = matchMedia("(prefers-color-scheme: dark)");
  const onChange = () => {
    if (usePrefs.getState().theme === "system") applyTheme("system");
  };
  media.addEventListener("change", onChange);
  return () => {
    unsubscribe();
    media.removeEventListener("change", onChange);
  };
}
