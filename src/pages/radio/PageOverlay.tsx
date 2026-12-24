import { useState } from "react";
import { Button, ToggleButton, type UseOverlayStateReturn } from "@heroui/react";
import { ExternalLink, Globe, Pencil, TriangleAlert } from "lucide-react";
import { embedCode, listenUrl, type RadioEndpoint, type RadioStationView } from "../../core/agent/radio";
import { Choice } from "../../components/Choice";
import { ResponsiveOverlay } from "../../components/ResponsiveOverlay";
import { EmptyView } from "../../components/StateViews";
import { fmt } from "../../i18n/es";
import { CopyRow, R } from "./common";

const P = R.page;
const THEMES = ["auto", "claro", "oscuro"] as const;

/** The address of a station's public page, and the code that puts its player in another website. */
export function PageOverlay({ state, station, ep, onEdit }: {
  state: UseOverlayStateReturn; station: RadioStationView; ep: RadioEndpoint; onEdit: () => void;
}) {
  const [theme, setTheme] = useState<(typeof THEMES)[number]>("auto");
  const url = station.pagePath ? listenUrl(ep, station.pagePath) : "";
  return (
    <ResponsiveOverlay state={state} size="lg" title={fmt(P.title, { name: station.name })} cancel={P.close}
      footer={url ? (
        <Button variant="primary" onPress={() => window.open(url, "_blank", "noopener")} data-testid="radio-page-open"><ExternalLink size={16} aria-hidden /> {P.open}</Button>
      ) : undefined}>
      {!url ? (
        <EmptyView icon={Globe} title={P.off} text={P.offHint}
          action={<Button variant="primary" onPress={onEdit} data-testid="radio-page-turn-on"><Pencil size={16} aria-hidden /> {P.turnOn}</Button>} />
      ) : (
        <div className="flex flex-col gap-5" data-testid="radio-page">
          <CopyRow label={P.link} value={url} testId="radio-page-url" />
          <section className="flex flex-col gap-3">
            <div>
              <h3 className="font-semibold">{P.embed}</h3>
              <p className="text-xs text-[var(--muted)]">{P.embedHelp}</p>
            </div>
            <Choice value={theme} onChange={setTheme} aria-label={P.theme} className="flex flex-wrap gap-2">
              {THEMES.map((v) => <ToggleButton key={v} id={v}>{P.themes[v]}</ToggleButton>)}
            </Choice>
            <CopyRow label={P.embedCode} value={embedCode(url, station.name, theme === "auto" ? "" : theme)} testId="radio-page-embed" />
            {url.startsWith("https:") ? null : (
              <p className="flex items-start gap-2 text-sm text-[var(--muted)]"><TriangleAlert size={16} aria-hidden className="mt-0.5 shrink-0 text-[var(--warning)]" /> <span className="min-w-0">{P.notHttps}</span></p>
            )}
          </section>
        </div>
      )}
    </ResponsiveOverlay>
  );
}
