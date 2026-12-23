import { useCallback } from "react";
import type { UseOverlayStateReturn } from "@heroui/react";
import { Headphones } from "lucide-react";
import { since, type RadioApi, type RadioStationView } from "../../core/agent/radio";
import { humanBytes } from "../../core/agent/service";
import { ResponsiveOverlay } from "../../components/ResponsiveOverlay";
import { EmptyView, ErrorView, LoadingView, problemOf } from "../../components/StateViews";
import { fmt } from "../../i18n/es";
import { R, useLoad } from "./common";

const L = R.listeners;

/** Who is listening to a station now, refreshed every few seconds. */
export function ListenersOverlay({ api, state, station }: { api: RadioApi; state: UseOverlayStateReturn; station: RadioStationView }) {
  const { data, error, reload } = useLoad(useCallback(() => api.listeners(station.id), [api, station.id]), 3000);
  const rows = [...(data ?? [])].sort((a, b) => Date.parse(a.since) - Date.parse(b.since));
  return (
    <ResponsiveOverlay state={state} size="lg" title={fmt(L.title, { name: station.name })} cancel={L.close} footer={null}>
      {error && !data ? <ErrorView title={R.failed} problem={problemOf(error)} onRetry={reload} /> : null}
      {!data && !error ? <LoadingView label={R.loading} rows={3} /> : null}
      {data && rows.length === 0 ? <EmptyView icon={Headphones} title={L.empty} /> : null}
      {rows.length > 0 ? (
        <ul className="flex flex-col divide-y divide-[var(--border)]" data-testid="radio-listeners">
          {rows.map((l, i) => (
            <li key={`${l.addr}-${l.since}-${i}`} className="flex flex-wrap items-center gap-x-3 gap-y-0.5 py-2">
              <span className="min-w-0 flex-1 basis-40">
                <span className="block break-all font-mono text-sm">{l.addr}</span>
                <span className="block break-words text-xs text-[var(--muted)]">{l.agent || "—"}</span>
              </span>
              <span className="text-sm tabular-nums">{fmt(L.since, { t: since(l.since) })}</span>
              <span className="text-sm tabular-nums text-[var(--muted)]">{humanBytes(l.bytes)}</span>
              {l.skips ? <span className="w-full text-xs text-[var(--warning)]">{fmt(L.skips, { n: l.skips })}</span> : null}
            </li>
          ))}
        </ul>
      ) : null}
    </ResponsiveOverlay>
  );
}
