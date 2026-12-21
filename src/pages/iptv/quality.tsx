import { useCallback, useEffect, useState } from "react";
import { Chip } from "@heroui/react";
import { TriangleAlert, Users, Clock, Radio, ChartColumn, Network } from "lucide-react";
import { type IptvApi, type IptvDevice, netAdvice, netIssues, qualityRows, type QualityRow, type QualityDay, type QualityHistory, type AudienceReport, type LiveAudience } from "../../core/agent/iptv";
import { EmptyView, ErrorView, LoadingView, problemOf } from "../../components/StateViews";
import { fmt } from "../../i18n/es";
import { QUALITY_BG, QUALITY_ORDER } from "./packages";
import { Kpi, NetLine, Pick, T } from "./shared";

/** The colour key for the quality charts: a dot and its words, never colour alone. */
export function QualityLegend() {
  return (
    <ul className="flex flex-wrap gap-x-4 gap-y-1 text-xs text-[var(--muted)]">
      {QUALITY_ORDER.map((q) => (
        <li key={q} className="flex items-center gap-1.5"><span className={`size-2.5 rounded-sm ${QUALITY_BG[q]}`} aria-hidden />{T.dev.net.quality[q]}</li>
      ))}
    </ul>
  );
}

/** Segments of a stacked bar, 2px apart; empty ones are left out. */
export function QualitySegments({ c, vertical }: { c: { good: number; fair: number; bad: number }; vertical: boolean }) {
  return (
    <>
      {QUALITY_ORDER.filter((q) => c[q] > 0).map((q) => (
        <span key={q} className={`${QUALITY_BG[q]} ${vertical ? "w-full" : "h-full"}`} style={{ flex: `${c[q]} 0 0` }} />
      ))}
    </>
  );
}

export const dayLabel = (day: string, opts: Intl.DateTimeFormatOptions) => new Date(`${day}T12:00:00`).toLocaleDateString("es", opts);

/** The days of the history as stacked columns, with the counts of a day on hover or focus. */
export function QualityDays({ days }: { days: QualityDay[] }) {
  const Q = T.dev.quality;
  const [hover, setHover] = useState<number | null>(null);
  const top = Math.max(1, ...days.map((d) => d.good + d.fair + d.bad));
  const shown = hover === null ? null : days[hover]!;
  const every = days.length > 31 ? 7 : days.length > 14 ? 2 : 1;
  return (
    <div className="flex flex-col gap-2">
      <p className="text-right text-[10px] tabular-nums text-[var(--muted)]" aria-hidden>{fmt(Q.dayTotal, { n: top })}</p>
      <div className="relative -mt-1.5 h-36" onMouseLeave={() => setHover(null)}>
        <div className="absolute inset-x-0 top-0 border-t border-dashed border-[var(--border)]" aria-hidden />
        <div className="absolute inset-0 flex items-end gap-1 border-b border-[var(--border)]">
          {days.map((d, i) => {
            const total = d.good + d.fair + d.bad;
            return (
              <button
                key={d.day}
                type="button"
                className="flex h-full min-w-0 flex-1 items-end rounded-sm outline-offset-2 focus-visible:outline-2"
                onMouseEnter={() => setHover(i)}
                onFocus={() => setHover(i)}
                onBlur={() => setHover(null)}
                aria-label={`${dayLabel(d.day, { weekday: "long", day: "numeric", month: "long" })}: ${QUALITY_ORDER.map((q) => `${d[q]} ${T.dev.net.quality[q]}`).join(", ")}`}
              >
                {total > 0 ? (
                  <span className={`flex w-full flex-col-reverse gap-[2px] overflow-hidden rounded-t ${hover === i ? "opacity-100" : hover === null ? "" : "opacity-60"}`} style={{ height: `${(total / top) * 100}%` }}>
                    <QualitySegments c={d} vertical />
                  </span>
                ) : null}
              </button>
            );
          })}
        </div>
        {shown ? (
          <div
            className="pointer-events-none absolute z-10 -translate-x-1/2 rounded-lg border border-[var(--border)] bg-[var(--surface)] px-3 py-2 text-xs shadow-lg"
            style={{ left: `${((hover! + 0.5) / days.length) * 100}%`, bottom: "100%", minWidth: "12rem" }}
            role="status"
          >
            <p className="font-semibold">{dayLabel(shown.day, { weekday: "short", day: "numeric", month: "short" })}</p>
            {QUALITY_ORDER.map((q) => (
              <p key={q} className="flex items-center gap-1.5"><span className={`size-2 rounded-sm ${QUALITY_BG[q]}`} aria-hidden /><span className="flex-1 whitespace-nowrap">{T.dev.net.quality[q]}</span><span className="tabular-nums">{shown[q]}</span></p>
            ))}
          </div>
        ) : null}
      </div>
      <div className="flex gap-1 text-center text-[10px] tabular-nums text-[var(--muted)]" aria-hidden>
        {days.map((d, i) => (
          <span key={d.day} className="min-w-0 flex-1 truncate">{i === days.length - 1 ? Q.today : i % every === (days.length - 1) % every ? dayLabel(d.day, { day: "numeric" }) : ""}</span>
        ))}
      </div>
    </div>
  );
}

/** The quality history: the days as columns and the zones, the most troubled first, each with a table view. */
export const hoursText = (h: number) => (h < 1 ? `${Math.round(h * 60)} min` : `${h.toLocaleString("es", { maximumFractionDigits: h < 10 ? 1 : 0 })} ${T.audience.hoursShort}`);

/** Who watches now, refreshed every 10 seconds: everyone, the homes, and each channel with how it is received. */
export function LiveAudienceCard({ api }: { api: IptvApi }) {
  const A = T.audience;
  const [live, setLive] = useState<LiveAudience | null>(null);
  useEffect(() => {
    let on = true;
    const load = () => api.liveAudience().then((v) => on && setLive(v), () => undefined);
    void load();
    const timer = window.setInterval(load, 10_000);
    return () => { on = false; window.clearInterval(timer); };
  }, [api]);
  if (!live) return null;
  const top = Math.max(1, ...live.channels.map((c) => c.viewers));
  const many = live.channels.filter((c, i) => i < 10 || c.viewers > 1);
  const rest = live.channels.length - many.length;
  const label = (kind: string) => (A.kinds as Record<string, string>)[kind] ?? kind;
  // One way of watching: just its name; several: how many each.
  const kinds = (k: Record<string, number>) => {
    const list = Object.entries(k).sort((a, b) => b[1] - a[1]);
    return list.length === 1 ? label(list[0]![0]) : list.map(([kind, n]) => `${n} ${label(kind)}`).join(" · ");
  };
  return (
    <section className="flex flex-col gap-3 rounded-2xl border border-[var(--border)] bg-[var(--surface)] p-4 sm:p-5" data-testid="iptv-audience-now">
      <div className="flex flex-wrap items-baseline justify-between gap-2">
        <h3 className="flex items-center gap-2 font-semibold">
          <span className="relative flex size-2.5" aria-hidden>
            {live.viewers ? <span className="absolute inline-flex size-full animate-ping rounded-full bg-[var(--success)] opacity-60" /> : null}
            <span className={`relative inline-flex size-2.5 rounded-full ${live.viewers ? "bg-[var(--success)]" : "bg-[var(--muted)]"}`} />
          </span>
          {A.now}
        </h3>
        <span className="text-xs text-[var(--muted)]">{A.nowHelp}</span>
      </div>
      {live.viewers === 0 ? <p className="text-sm text-[var(--muted)]">{A.nowNobody}</p> : (
        <div className="grid gap-4 sm:grid-cols-[10rem_1fr]">
          <div>
            <p className="text-4xl font-bold tabular-nums" aria-live="polite">{live.viewers}</p>
            <p className="text-sm text-[var(--muted)]">{live.viewers === 1 ? A.nowViewer : A.nowViewers} · {live.subscribers === 1 ? A.nowHome : fmt(A.nowHomes, { n: live.subscribers })}</p>
          </div>
          <ul className="flex flex-col gap-2">
            {many.map((c) => (
              <li key={c.channel} className="grid grid-cols-[minmax(0,10rem)_1fr_auto] items-center gap-3 text-sm">
                <span className="truncate font-medium" title={c.name}>{c.name}</span>
                <span className="h-2 rounded-full bg-[var(--surface-secondary)]" aria-hidden>
                  <span className="block h-full rounded-full bg-[var(--accent)] transition-[width] duration-500" style={{ width: `${Math.max(4, (c.viewers / top) * 100)}%` }} />
                </span>
                <span className="text-right text-xs tabular-nums text-[var(--muted)]" title={kinds(c.kinds)}><span className="font-semibold text-[var(--foreground)]">{c.viewers}</span> · {kinds(c.kinds)}</span>
              </li>
            ))}
            {rest > 0 ? <li className="text-xs text-[var(--muted)]">{fmt(A.nowMore, { n: rest })}</li> : null}
          </ul>
        </div>
      )}
    </section>
  );
}

/** Who watched what: hours by channel, the most at once, the hours of the day, and the channels nobody watched. */
export function AudienceSection({ api }: { api: IptvApi }) {
  const A = T.audience;
  const [days, setDays] = useState("7");
  const [rep, setRep] = useState<AudienceReport | null>(null);
  const [failed, setFailed] = useState<ReturnType<typeof problemOf> | null>(null);
  const [hour, setHour] = useState<number | null>(null);
  const [showAll, setShowAll] = useState(false);
  const [allUnwatched, setAllUnwatched] = useState(false);
  const load = useCallback(async () => {
    try {
      setRep(await api.audience(Number(days)));
      setFailed(null);
    } catch (e) {
      setFailed(problemOf(e));
    }
  }, [api, days]);
  useEffect(() => { setRep(null); void load(); }, [load]);

  if (rep === null) return failed ? <ErrorView title={T.loadFailed} problem={failed} onRetry={load} /> : <LoadingView rows={4} />;
  const top = Math.max(0.001, ...rep.channels.map((c) => c.hours));
  const hourTop = Math.max(0.001, ...rep.byHour);
  const shown = showAll ? rep.channels : rep.channels.slice(0, 10);
  const peakHour = rep.byHour.indexOf(Math.max(...rep.byHour));
  const unwatched = allUnwatched ? rep.unwatched : rep.unwatched.slice(0, 12);
  return (
    <div className="flex flex-col gap-4" data-testid="iptv-audience">
      <LiveAudienceCard api={api} />
      {/* The report's period, with where its count starts, heads what follows. */}
      <div className="flex flex-wrap items-end justify-between gap-3 rounded-2xl border border-[var(--border)] bg-[var(--surface)] p-4">
        <div className="min-w-0">
          <h3 className="font-semibold">{A.report}</h3>
          <p className="text-xs text-[var(--muted)]">{rep.since ? fmt(A.since, { day: dayLabel(rep.since, { day: "numeric", month: "long" }) }) : A.reportHelp}</p>
        </div>
        <div role="group" aria-label={A.period} className="flex rounded-xl bg-[var(--surface-secondary)] p-1 max-sm:w-full">
          {["7", "30", "90"].map((n) => (
            <button key={n} type="button" aria-pressed={days === n} onClick={() => setDays(n)}
              className={`min-h-9 flex-1 rounded-lg px-4 text-sm font-medium sm:flex-none ${days === n ? "bg-[var(--surface)] shadow-sm" : "text-[var(--muted)]"}`}>
              {fmt(A.daysShort, { n })}
            </button>
          ))}
        </div>
      </div>
      {rep.channels.length === 0 ? <EmptyView icon={ChartColumn} title={A.empty} text={A.emptyHelp} /> : (
        <>
          <div className="grid gap-3 [grid-template-columns:repeat(auto-fill,minmax(9.5rem,1fr))] sm:[grid-template-columns:repeat(auto-fill,minmax(11rem,1fr))]">
            <div className="flex min-w-0 items-center gap-3 rounded-2xl border border-[var(--border)] bg-[var(--surface)] px-3.5 py-3">
              <span className="grid size-10 shrink-0 place-items-center rounded-xl bg-[var(--surface-secondary)] text-[var(--muted)]"><Clock size={18} aria-hidden /></span>
              <span className="flex min-w-0 flex-col">
                <span className="text-2xl font-bold leading-tight tabular-nums">{hoursText(rep.hours)}</span>
                <span className="truncate text-xs text-[var(--muted)]">{A.hours}</span>
              </span>
            </div>
            <Kpi icon={Users} label={A.peak} value={rep.peak} tone="accent" />
            <div className="flex min-w-0 items-center gap-3 rounded-2xl border border-[var(--border)] bg-[var(--surface)] px-3.5 py-3">
              <span className="grid size-10 shrink-0 place-items-center rounded-xl bg-[var(--surface-secondary)] text-[var(--muted)]"><Clock size={18} aria-hidden /></span>
              <span className="flex min-w-0 flex-col">
                <span className="text-2xl font-bold leading-tight tabular-nums">{peakHour}:00</span>
                <span className="truncate text-xs text-[var(--muted)]">{A.peakHour}</span>
              </span>
            </div>
            <Kpi icon={Radio} label={A.watched} value={rep.channels.length} />
            <Kpi icon={TriangleAlert} label={A.unwatched} value={rep.unwatched.length} tone="warning" />
          </div>
          <div className="grid gap-4 lg:grid-cols-[3fr_2fr]">
            <section className="flex flex-col gap-3 rounded-2xl border border-[var(--border)] bg-[var(--surface)] p-4 sm:p-5">
              <div>
                <h3 className="font-semibold">{A.top}</h3>
                <p className="text-xs text-[var(--muted)]">{A.topHelp}</p>
              </div>
              <ol className="flex flex-col gap-2.5" data-testid="iptv-audience-top">
                {shown.map((c, i) => (
                  <li key={c.channel} className="flex flex-col gap-1">
                    <div className="flex flex-col gap-0.5 text-sm sm:flex-row sm:items-baseline sm:justify-between sm:gap-2">
                      <span className="flex min-w-0 items-baseline gap-2">
                        <span className="w-5 shrink-0 text-right tabular-nums text-[var(--muted)]">{i + 1}</span>
                        <span className={`truncate ${i === 0 ? "font-semibold" : "font-medium"}`}>{c.name}</span>
                      </span>
                      <span className="pl-7 text-xs tabular-nums text-[var(--muted)] sm:shrink-0 sm:pl-0">
                        {hoursText(c.hours)} · {Math.round(c.share * 100)} % · {fmt(A.peakLine, { n: c.peak })}
                      </span>
                    </div>
                    <div className="ml-7 h-2 rounded-full bg-[var(--surface-secondary)] sm:ml-7" aria-hidden>
                      <div className={`h-full rounded-full ${i === 0 ? "bg-[var(--accent)]" : "bg-[var(--accent)] opacity-60"}`} style={{ width: `${Math.max(2, (c.hours / top) * 100)}%` }} />
                    </div>
                  </li>
                ))}
              </ol>
              {rep.channels.length > 10 ? (
                <button type="button" onClick={() => setShowAll((v) => !v)} className="self-start rounded-lg px-1 text-sm font-medium underline underline-offset-2">
                  {showAll ? A.showLess : fmt(A.showAll, { n: rep.channels.length })}
                </button>
              ) : null}
              <details className="text-xs">
                <summary className="cursor-pointer text-[var(--muted)]">{A.asTable}</summary>
                <table className="mt-2 w-full tabular-nums">
                  <thead className="text-left text-[var(--muted)]"><tr><th className="font-medium">{A.channel}</th><th className="text-right font-medium">{A.hours}</th><th className="text-right font-medium">{A.share}</th><th className="text-right font-medium">{A.peak}</th></tr></thead>
                  <tbody>{rep.channels.map((c) => <tr key={c.channel}><td>{c.name}</td><td className="text-right">{hoursText(c.hours)}</td><td className="text-right">{Math.round(c.share * 100)} %</td><td className="text-right">{c.peak}</td></tr>)}</tbody>
                </table>
              </details>
            </section>
            <div className="flex flex-col gap-4">
              <section className="flex flex-col gap-3 rounded-2xl border border-[var(--border)] bg-[var(--surface)] p-4 sm:p-5">
                <div>
                  <h3 className="font-semibold">{A.byHour}</h3>
                  <p className="text-xs text-[var(--muted)]">{A.byHourHelp}</p>
                </div>
                <p className="-mb-1 text-[10px] tabular-nums text-[var(--muted)]">{fmt(A.axisMax, { n: hourTop.toLocaleString("es", { maximumFractionDigits: 1 }) })}</p>
                <div className="relative h-28" onMouseLeave={() => setHour(null)} data-testid="iptv-audience-hours">
                  <div className="absolute inset-0 flex items-end gap-[2px] border-b border-[var(--border)]">
                    {rep.byHour.map((v, h) => (
                      <button
                        key={h}
                        type="button"
                        className="flex h-full min-w-0 flex-1 items-end outline-offset-2 focus-visible:outline-2"
                        onMouseEnter={() => setHour(h)}
                        onFocus={() => setHour(h)}
                        onBlur={() => setHour(null)}
                        aria-label={fmt(A.hourTip, { h, n: v.toLocaleString("es", { maximumFractionDigits: 1 }) })}
                      >
                        {v > 0 ? <span className={`w-full rounded-t bg-[var(--accent)] ${(hour === null ? h === peakHour : hour === h) ? "" : "opacity-50"}`} style={{ height: `${Math.max(3, (v / hourTop) * 100)}%` }} /> : null}
                      </button>
                    ))}
                  </div>
                  {hour !== null ? (
                    <div className="pointer-events-none absolute z-10 -translate-x-1/2 rounded-lg border border-[var(--border)] bg-[var(--surface)] px-3 py-1.5 text-xs shadow-lg" style={{ left: `${((hour + 0.5) / 24) * 100}%`, bottom: "100%" }} role="status">
                      {fmt(A.hourTip, { h: hour, n: rep.byHour[hour]!.toLocaleString("es", { maximumFractionDigits: 1 }) })}
                    </div>
                  ) : null}
                </div>
                <div className="flex justify-between text-[10px] tabular-nums text-[var(--muted)]" aria-hidden>{[0, 6, 12, 18, 23].map((h) => <span key={h}>{h}:00</span>)}</div>
              </section>
              {rep.unwatched.length ? (
                <section className="flex flex-col gap-2 rounded-2xl border border-[var(--border)] bg-[var(--surface)] p-4 sm:p-5" data-testid="iptv-audience-unwatched">
                  <h3 className="font-semibold">{A.noneWatched}</h3>
                  <p className="text-xs text-[var(--muted)]">{A.noneWatchedHelp}</p>
                  <ul className="flex flex-wrap gap-1.5">
                    {unwatched.map((n) => <li key={n} className="max-w-full truncate rounded-full border border-[var(--border)] px-2.5 py-0.5 text-xs">{n}</li>)}
                    {rep.unwatched.length > 12 ? <li><button type="button" onClick={() => setAllUnwatched((v) => !v)} className="rounded-full px-2.5 py-0.5 text-xs font-medium underline underline-offset-2">{allUnwatched ? A.showLess : fmt(A.moreUnwatched, { n: rep.unwatched.length - 12 })}</button></li> : null}
                  </ul>
                </section>
              ) : null}
            </div>
          </div>
        </>
      )}
    </div>
  );
}

export function QualityHistoryView({ api }: { api: IptvApi }) {
  const Q = T.dev.quality;
  const [days, setDays] = useState("14");
  const [h, setH] = useState<QualityHistory | null>(null);
  useEffect(() => {
    let live = true;
    api.qualityHistory(Number(days)).then((v) => live && setH(v), () => live && setH({ days: [], zones: [] }));
    return () => { live = false; };
  }, [api, days]);
  if (!h) return <LoadingView rows={2} />;
  const empty = h.days.every((d) => d.good + d.fair + d.bad === 0);
  return (
    <>
    {h.worse?.length ? (
      <section className="flex gap-3 rounded-xl border border-[var(--danger)] bg-[color-mix(in_srgb,var(--danger)_8%,transparent)] p-4" role="alert" data-testid="iptv-quality-worse">
        <TriangleAlert className="mt-0.5 size-5 shrink-0 text-[var(--danger)]" aria-hidden />
        <div className="flex flex-col gap-1 text-sm">
          <h3 className="font-semibold">{Q.worseTitle}</h3>
          {h.worse.map((z) => (
            <p key={z.zone}>{fmt(Q.worseLine, { zone: z.zone, bad: z.badTvs, tvs: z.tvs, before: Math.round(z.before * 100) })}</p>
          ))}
          <p className="text-[var(--muted)]">{Q.worseHelp}</p>
        </div>
      </section>
    ) : null}
    <section className="flex flex-col gap-3 rounded-2xl border border-[var(--border)] bg-[var(--surface)] p-4 sm:p-5" data-testid="iptv-quality-history">
      <div className="flex flex-wrap items-end justify-between gap-3">
        <div>
          <h3 className="font-semibold">{Q.history}</h3>
          <p className="text-xs text-[var(--muted)]">{Q.historyHelp}</p>
        </div>
        <div className="w-36"><Pick label={Q.period} value={days} onChange={setDays} options={["7", "14", "30", "60"].map((n) => [n, fmt(Q.days, { n })])} /></div>
      </div>
      {empty ? <p className="text-sm text-[var(--muted)]">{Q.noHistory}</p> : (
        <>
          <QualityLegend />
          <div className="grid gap-6 lg:grid-cols-[3fr_2fr]">
            <div className="flex flex-col gap-2">
              <QualityDays days={h.days} />
              <details className="text-xs">
                <summary className="cursor-pointer text-[var(--muted)]">{Q.asTable}</summary>
                <table className="mt-2 w-full tabular-nums">
                  <thead className="text-left text-[var(--muted)]"><tr><th className="font-medium">{Q.day}</th>{QUALITY_ORDER.map((q) => <th key={q} className="text-right font-medium">{T.dev.net.quality[q]}</th>)}</tr></thead>
                  <tbody>{h.days.map((d) => <tr key={d.day}><td>{dayLabel(d.day, { weekday: "short", day: "numeric", month: "short" })}</td>{QUALITY_ORDER.map((q) => <td key={q} className="text-right">{d[q]}</td>)}</tr>)}</tbody>
                </table>
              </details>
            </div>
            <div className="flex flex-col gap-2">
              <div>
                <h4 className="text-sm font-semibold">{Q.zones}</h4>
                <p className="text-xs text-[var(--muted)]">{Q.zonesHelp}</p>
              </div>
              <ul className="flex flex-col gap-2.5" data-testid="iptv-quality-zones">
                {h.zones.map((z) => (
                  <li key={z.zone} className="flex flex-col gap-1">
                    <div className="flex items-baseline justify-between gap-2 text-sm">
                      <span className="truncate font-medium">{z.zone || Q.noZone}</span>
                      <span className="shrink-0 text-xs tabular-nums text-[var(--muted)]">
                        {[z.bad ? `${z.bad} ${T.dev.net.quality.bad.toLowerCase()}` : "", z.fair ? `${z.fair} ${T.dev.net.quality.fair.toLowerCase()}` : "", fmt(Q.zoneTvs, { n: z.tvs })].filter(Boolean).join(" · ")}
                      </span>
                    </div>
                    <span className="flex h-2 w-full gap-[2px] overflow-hidden rounded" aria-hidden><QualitySegments c={z} vertical={false} /></span>
                  </li>
                ))}
              </ul>
            </div>
          </div>
        </>
      )}
    </section>
    </>
  );
}

/** The first letter in capitals: a list of issues read as a sentence. */
export const sentence = (s: string) => s.charAt(0).toUpperCase() + s.slice(1);

export function QualitySection({ api }: { api: IptvApi }) {
  const Q = T.dev.quality;
  const [devices, setDevices] = useState<IptvDevice[] | null>(null);
  const [failed, setFailed] = useState<ReturnType<typeof problemOf> | null>(null);
  const [link, setLink] = useState("");
  const load = useCallback(async () => {
    try {
      setDevices(await api.devices());
      setFailed(null);
    } catch (e) {
      setFailed(problemOf(e));
    }
  }, [api]);
  useEffect(() => {
    void load();
    const timer = window.setInterval(() => void load(), 60_000);
    return () => window.clearInterval(timer);
  }, [load]);

  if (devices === null) return failed ? <ErrorView title={T.loadFailed} problem={failed} onRetry={load} /> : <LoadingView rows={4} />;
  const all = qualityRows(devices);
  const rows = all.filter((r) => !link || (link === "inalambrico") === (r.device.link === "inalambrico"));
  const count = (q: QualityRow["quality"]) => rows.filter((r) => r.quality === q).length;
  const QUALITY_TONE = { bad: "danger", fair: "warning", good: "success", none: undefined } as const;
  return (
    <div className="flex flex-col gap-4">
      <p className="max-w-2xl text-sm text-[var(--muted)]">{Q.intro}</p>
      <div className="flex flex-wrap items-end gap-3">
        <div className="grid flex-1 gap-2 [grid-template-columns:repeat(auto-fill,minmax(7.5rem,1fr))]" data-testid="iptv-quality-kpis">
          {(["bad", "fair", "good", "none"] as const).map((q) => (
            <Kpi key={q} label={q === "none" ? Q.none : T.dev.net.quality[q]} value={count(q)} tone={QUALITY_TONE[q]} />
          ))}
        </div>
        <div className="w-48"><Pick label={Q.link} value={link} onChange={setLink} options={[["", Q.all], ["fibra", Q.fibra], ["inalambrico", Q.wireless]]} /></div>
      </div>
      <QualityHistoryView api={api} />
      {rows.length === 0 ? <EmptyView icon={Network} title={Q.empty} /> : (
        <ul className="flex flex-col gap-2" data-testid="iptv-quality">
          {rows.map(({ device: d, quality, stale }) => {
            const wireless = d.link === "inalambrico";
            const issues = d.net ? netIssues(d.net) : [];
            const advice = d.net ? Q.advice[netAdvice(d.net, wireless)] : "";
            return (
              <li key={d.id} className="rounded-xl border border-[var(--border)] px-4 py-3">
                <div className="flex flex-wrap items-center gap-2 text-sm">
                  <span className="font-semibold">{d.subscriberName || d.username || d.label || d.code}</span>
                  <span className="min-w-0 max-w-full truncate text-xs text-[var(--muted)]" title={d.model}>
                    {[d.room ? fmt(T.dev.roomShort, { room: d.room }) : d.label, T.dev.kinds[d.kind] ?? d.kind, d.model].filter(Boolean).join(" · ")}
                  </span>
                  <Chip size="sm" variant="soft">{wireless ? Q.wireless : Q.fibra}</Chip>
                  {stale ? <Chip size="sm" variant="soft" color="default">{Q.stale}</Chip> : null}
                </div>
                {d.net ? <NetLine net={d.net} /> : <p className="text-xs text-[var(--muted)]">{Q.noneHelp}</p>}
                {quality !== "good" && issues.length ? (
                  <p className="mt-1 text-sm"><span className="font-medium">{sentence(issues.map((i) => Q.issues[i]).join(", "))}.</span> {advice}</p>
                ) : null}
              </li>
            );
          })}
        </ul>
      )}
    </div>
  );
}

// ---------------------------------------------------------------------------------------------------------------
// Messages on the TVs
