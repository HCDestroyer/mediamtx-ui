import { useEffect, useState } from "react";
import { Spinner, ToggleButton, ToggleButtonGroup } from "@heroui/react";
import { ImageIcon } from "lucide-react";
import type { AgentClient } from "../core/agent/api";
import type { SlateBackground } from "../core/agent/types";
import { t } from "../i18n/es";

/** What a waiting screen shows behind its text: a drawn background, the general one (channels only) or a picture. */
export type SlateChoice = "" | SlateBackground | "image";

const DRAWN: SlateBackground[] = ["dark", "bars", "gradient", "grid"];

/** Small CSS copy of each background the agent draws, for the gallery tiles. */
const THUMB: Record<SlateBackground, string> = {
  dark: "#0f172a",
  bars: "linear-gradient(to bottom, transparent 75%, #101010 75%), linear-gradient(to right, #bfbfbf 0 14.28%, #bfbf00 0 28.57%, #00bfbf 0 42.85%, #00bf00 0 57.14%, #bf00bf 0 71.42%, #bf0000 0 85.71%, #0000bf 0)",
  gradient: "linear-gradient(135deg, #1e3a8a, #0f766e)",
  grid: "radial-gradient(circle, transparent 46%, #94a3b8 47%, transparent 49%), repeating-linear-gradient(0deg, #475569 0 1px, transparent 1px 12px), repeating-linear-gradient(90deg, #475569 0 1px, transparent 1px 12px), #111827",
};

interface PickerProps {
  value: SlateChoice;
  onChange: (value: SlateChoice) => void;
  /** Offers "the general one": a channel that leaves it to the agent's setting. */
  allowInherit?: boolean;
  isDisabled?: boolean;
}

/** The gallery of waiting-screen backgrounds. */
export function SlateBackgroundPicker({ value, onChange, allowInherit, isDisabled }: PickerProps) {
  const choices: SlateChoice[] = [...(allowInherit ? ([""] as SlateChoice[]) : []), ...DRAWN, "image"];
  return (
    <div className="flex flex-col gap-2">
      <span className="text-sm font-medium">{t.slate.background}</span>
      <ToggleButtonGroup
        aria-label={t.slate.background}
        selectionMode="single"
        disallowEmptySelection
        selectedKeys={new Set([value === "" ? "inherit" : value])}
        onSelectionChange={(keys) => {
          const key = [...keys][0];
          if (typeof key === "string") onChange(key === "inherit" ? "" : (key as SlateChoice));
        }}
        isDetached
        isDisabled={isDisabled}
        className="flex flex-wrap gap-2"
        data-testid="slate-backgrounds"
      >
        {choices.map((c) => {
          const id = c === "" ? "inherit" : c;
          return (
            <ToggleButton key={id} id={id} className="h-auto flex-col gap-1 p-1.5" aria-label={t.slate.backgrounds[id]}>
              <span
                aria-hidden
                className="grid h-[45px] w-20 place-items-center rounded-md border border-[var(--border)] text-[var(--muted)]"
                style={c === "" || c === "image" ? undefined : { background: THUMB[c] }}
              >
                {c === "image" ? <ImageIcon size={18} /> : c === "" ? <span className="text-[10px]">{t.slate.backgrounds.inheritShort}</span> : null}
              </span>
              <span className="text-xs">{t.slate.backgrounds[id]}</span>
            </ToggleButton>
          );
        })}
      </ToggleButtonGroup>
    </div>
  );
}

interface PreviewProps {
  client: AgentClient;
  title: string;
  text: string;
  /** Background to draw; empty (with no image) uses the general one. */
  background: string;
  /** Id of an uploaded picture: drawn instead of the background, with the title and the text over it. */
  image?: string;
  /** With a picture: draw it alone. */
  hideText?: boolean;
}

/** The card exactly as the agent will draw it, refreshed a moment after the fields stop changing. */
export function SlatePreview({ client, title, text, background, image, hideText }: PreviewProps) {
  const [src, setSrc] = useState<string | null>(null);
  const [failed, setFailed] = useState(false);
  useEffect(() => {
    let live = true;
    const timer = window.setTimeout(() => {
      client.slatePreview({ title, text, background, ...(image ? { image, ...(hideText ? { hideText: true } : {}) } : {}) }).then(
        (url) => live && (setSrc(url), setFailed(false)),
        () => live && setFailed(true),
      );
    }, 350);
    return () => {
      live = false;
      window.clearTimeout(timer);
    };
  }, [client, title, text, background, image, hideText]);
  if (failed) return null; // an older agent without previews: the gallery still shows the backgrounds
  return (
    <div className="flex flex-col gap-1">
      <span className="text-sm font-medium">{t.slate.previewTitle}</span>
      <div className="grid aspect-video w-full max-w-sm place-items-center overflow-hidden rounded-lg border border-[var(--border)] bg-[var(--surface-secondary)]">
        {src ? <img src={src} alt={t.slate.preview} className="size-full object-contain" data-testid="slate-preview" /> : <Spinner size="sm" />}
      </div>
    </div>
  );
}
