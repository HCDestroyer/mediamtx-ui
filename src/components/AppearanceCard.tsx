import { Card, ToggleButton } from "@heroui/react";
import { Check } from "lucide-react";
import { t } from "../i18n/es";
import { Choice } from "./Choice";
import { ACCENTS, usePrefs, type AccentPref, type TextSizePref, type ThemePref } from "../store/prefs";

const T = t.appearance;

/** The swatch of each theme, as it looks in light mode. */
const SWATCH: Record<AccentPref, string> = {
  lima: "#b8ff3d", azul: "#2f6fed", ambar: "#ffc83d", verde: "#20a464", coral: "#f0623f", violeta: "#7c5cff", grafito: "#3a3f48",
};

/** Segmented choice: a row of buttons, one pressed. */
function Segmented<V extends string>({ label, value, options, onChange }: { label: string; value: V; options: Array<[V, string]>; onChange: (v: V) => void }) {
  return (
    <div className="flex flex-col gap-2">
      <span className="text-sm font-medium">{label}</span>
      <Choice<V> aria-label={label} value={value} onChange={onChange} isDetached className="flex w-fit max-w-full flex-wrap justify-start gap-1 rounded-xl bg-[var(--surface-secondary)] p-1">
        {options.map(([id, text]) => (
          <ToggleButton key={id} id={id}
            className={`plain min-h-10 rounded-lg px-4 text-sm font-semibold transition-colors ${value === id ? "bg-[var(--surface)] shadow-sm" : "text-[var(--muted)] hover:text-[var(--foreground)]"}`}>
            {text}
          </ToggleButton>
        ))}
      </Choice>
    </div>
  );
}

/**
 * AppearanceCard picks how the panel looks on this device: one of seven colour themes, light or dark, and the text size.
 * It is kept in this browser, so each person chooses their own.
 */
export function AppearanceCard() {
  const { theme, accent, textSize, setTheme, setAccent, setTextSize } = usePrefs();
  return (
    <Card>
      <Card.Header>
        <Card.Title>{T.title}</Card.Title>
        <Card.Description>{T.help}</Card.Description>
      </Card.Header>
      <Card.Content className="flex flex-col gap-6">
        <div className="flex flex-col gap-2">
          <span className="text-sm font-medium">{T.theme}</span>
          <Choice<AccentPref> aria-label={T.theme} value={accent} onChange={setAccent} isDetached className="grid w-full grid-cols-2 gap-2 sm:grid-cols-3">
            {ACCENTS.map((id) => (
              <ToggleButton key={id} id={id} data-testid={`accent-${id}`}
                className={`plain flex min-h-12 items-center gap-3 rounded-xl border-2 bg-[var(--surface)] px-3 text-left text-sm font-semibold transition-colors ${accent === id ? "border-[var(--accent)]" : "border-[var(--border)] hover:border-[var(--muted)]"}`}>
                <span className="grid size-6 shrink-0 place-items-center rounded-md" style={{ background: SWATCH[id] }}>
                  {accent === id ? <Check size={14} color={id === "ambar" || id === "lima" ? "#16181d" : "#ffffff"} aria-hidden /> : null}
                </span>
                {T.accents[id]}
              </ToggleButton>
            ))}
          </Choice>
        </div>
        <div className="flex flex-wrap gap-6">
          <Segmented<ThemePref> label={T.mode} value={theme} onChange={setTheme}
            options={[["light", t.settings.themeLight], ["dark", t.settings.themeDark], ["system", T.modeAuto]]} />
          <Segmented<TextSizePref> label={T.size} value={textSize} onChange={setTextSize}
            options={[["normal", T.sizeNormal], ["big", T.sizeBig]]} />
        </div>
      </Card.Content>
    </Card>
  );
}
