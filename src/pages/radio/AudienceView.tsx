import { useCallback, useMemo, useState, type ReactNode } from "react";
import { Button, Card, Label, ListBox, Select, ToggleButton } from "@heroui/react";
import { Clock, Download, Headphones, TrendingUp, Users } from "lucide-react";
import type { RadioApi, RadioStationView } from "../../core/agent/radio";
import {
  addDays, localDay, rangeDays, statsCsv, statsSeries, type RadioAudience, type RadioShare, type RadioStats, type StatsRange,
} from "../../core/agent/radioStats";
import { downloadText } from "../../core/download";
import { Choice } from "../../components/Choice";
import { KpiCard } from "../../components/KpiCard";
import { EmptyView, ErrorView, LoadingView, problemOf } from "../../components/StateViews";
import { fmt } from "../../i18n/es";
import { AudienceLine, HourColumns, num } from "./AudienceCharts";
import { Field, R, useLoad } from "./common";

const A = R.audience;
const RANGES: StatsRange[] = ["today", "yesterday", "7", "30", "90", "365", "custom"];

const date = (day: string, opts: Intl.DateTimeFormatOptions) => new Date(`${day}T12:00:00`).toLocaleDateString("es", opts);
const short = (day: string) => date(day, { day: "numeric", month: "short" });
const long = (day: string) => date(day, { weekday: "short", day: "numeric", month: "short" });

/** "2026-01-02 15:05" as people read it. */
function when(at: string): string {
  const time = at.slice(11);
  return `${long(at.slice(0, 10))}${time ? `, ${time.length === 2 ? `${time}:00` : time}` : ""}`;
}

/** The audience of a station over time: how many listened, when, with what, and the figures for a spreadsheet. */
export function AudienceView({ api }: { api: RadioApi }) {
  const stations = useLoad(useCallback(() => api.stations(), [api]));
  const [picked, setPicked] = useState("");
  const list = stations.data;
  if (stations.error && !list) return <ErrorView title={R.failed} problem={problemOf(stations.error)} onRetry={stations.reload} />;
  if (!list) return <LoadingView label={R.loading} variant="cards" />;
  const station = list.find((s) => s.id === picked) ?? list[0];
  if (!station) return <EmptyView icon={Headphones} title={R.stations.empty} text={A.noStations} />;
  return <StationAudience api={api} stations={list} station={station} onStation={setPicked} />;
}

function StationAudience({ api, stations, station, onStation }: {
  api: RadioApi; stations: readonly RadioStationView[]; station: RadioStationView; onStation: (id: string) => void;
}) {
  const [range, setRange] = useState<StatsRange>("7");
  const [today, setToday] = useState(() => localDay());
  const [custom, setCustom] = useState(() => rangeDays("30", localDay()));
  const { from, to } = range === "custom" ? custom : rangeDays(range, today);
  const load = useCallback(async () => {
    const r = await api.stats(station.id, from, to);
    setToday(r.today); // the days are the server's
    return r;
  }, [api, station.id, from, to]);
  const { data, error, reload } = useLoad(load, 60000);
  const shown = data && data.from === from && data.to === to;

  return (
    <section className="flex flex-col gap-4">
      <div className="flex flex-wrap items-end gap-3">
        {stations.length > 1 ? (
          <Select value={station.id} onChange={(k) => { if (k) onStation(String(k)); }} className="w-full sm:w-64" data-testid="radio-audience-station">
            <Label>{A.station}</Label>
            <Select.Trigger><Select.Value /><Select.Indicator /></Select.Trigger>
            <Select.Popover>
              <ListBox>
                {stations.map((s) => <ListBox.Item key={s.id} id={s.id} textValue={s.name}>{s.name}<ListBox.ItemIndicator /></ListBox.Item>)}
              </ListBox>
            </Select.Popover>
          </Select>
        ) : null}
        <Choice value={range} onChange={setRange} aria-label={A.range} className="flex flex-wrap justify-start gap-2">
          {RANGES.map((r) => <ToggleButton key={r} id={r} data-testid={`radio-audience-${r}`}>{A.ranges[r]}</ToggleButton>)}
        </Choice>
      </div>
      {range === "custom" ? (
        <div className="grid max-w-md grid-cols-2 gap-3">
          <Field label={A.from} type="date" value={custom.from} testId="radio-audience-from"
            onChange={(v) => v && setCustom((c) => ({ from: v, to: c.to < v || c.to > addDays(v, 365) ? v : c.to }))} />
          <Field label={A.to} type="date" value={custom.to} testId="radio-audience-to"
            onChange={(v) => v && setCustom((c) => ({ to: v, from: c.from > v || c.from < addDays(v, -365) ? v : c.from }))} />
        </div>
      ) : null}
      {error && !data ? <ErrorView title={R.failed} problem={problemOf(error)} onRetry={reload} /> : null}
      {!data && !error ? <LoadingView label={R.loading} variant="cards" /> : null}
      {data ? <div className={shown ? "" : "opacity-50"}><Report station={station} data={data} /></div> : null}
    </section>
  );
}

function Report({ station, data }: { station: RadioStationView; data: RadioStats }) {
  const series = useMemo(() => statsSeries(data), [data]);
  if (!data.total.measured) return <EmptyView icon={Headphones} title={A.empty} text={A.emptyHint} />;
  const single = data.from === data.to;
  const t = data.total;
  const file = (by: string) => `audiencia-${station.id}-${data.from}${single ? "" : `_${data.to}`}-${by}.csv`;
  const axis = (x: number) => {
    if (single) return `${String(Math.floor(x / 60)).padStart(2, "0")}:00`;
    return short(addDays(data.from, Math.floor(x / 1440)));
  };
  return (
    <div className="flex flex-col gap-4" data-testid="radio-audience-report">
      <div className="grid grid-cols-2 gap-3 xl:grid-cols-4">
        <KpiCard icon={<Headphones size={16} aria-hidden />} label={A.average} value={num(t.average)} hint={fmt(A.air, { n: num((100 * t.air) / t.measured) })} />
        <KpiCard icon={<TrendingUp size={16} aria-hidden />} label={A.peak} value={num(t.peak)} hint={data.peakAt ? when(data.peakAt) : undefined} />
        <KpiCard icon={<Users size={16} aria-hidden />} label={A.sessions} value={num(t.sessions)}
          hint={single ? fmt(A.unique, { n: num(t.unique ?? 0) }) : fmt(A.perDay, { n: num(t.sessions / Math.max(1, data.days.length)) })} />
        <KpiCard icon={<Clock size={16} aria-hidden />} label={A.hours} value={num(t.hours)} unit="h" hint={fmt(A.each, { n: num(data.sessionMinutes) })} />
      </div>
      <Block title={A.line} help={series.step === 5 ? A.lineSlots : series.step === 60 ? A.lineHours : A.lineDays}>
        <AudienceLine series={series} label={axis} name={A.line} title={(a) => (single ? a.at ?? "" : when(a.at ?? ""))} />
      </Block>
      {single ? null : <Block title={A.byHour} help={A.byHourHelp}><HourColumns hours={data.byHour} name={A.byHour} /></Block>}
      <div className={`grid gap-4 ${data.outputs.length > 1 ? "lg:grid-cols-2" : ""}`}>
        <Block title={A.players} help={A.playersHelp}><Shares rows={data.players} total={t.hours} name={(n) => n || A.playerOther} /></Block>
        {data.outputs.length > 1 ? (
          <Block title={A.outputs} help={A.outputsHelp}><Shares rows={data.outputs} total={t.hours} name={(n) => `/${n}`} /></Block>
        ) : null}
      </div>
      <Block title={single ? A.tableHours : A.tableDays} help={A.tableHelp}
        actions={(
          <>
            <Button size="sm" variant="secondary" data-testid="radio-audience-csv-days" onPress={() => downloadText(file("dias"), statsCsv(data.days, A.csv), "text/csv")}>
              <Download size={14} aria-hidden /> {A.csvDays}
            </Button>
            {data.hours ? (
              <Button size="sm" variant="secondary" data-testid="radio-audience-csv-hours" onPress={() => downloadText(file("horas"), statsCsv(data.hours ?? [], A.csv), "text/csv")}>
                <Download size={14} aria-hidden /> {A.csvHours}
              </Button>
            ) : null}
          </>
        )}>
        <Rows rows={[...(single ? data.hours ?? [] : data.days)].reverse()} single={single} />
      </Block>
    </div>
  );
}

function Block({ title, help, actions, children }: { title: string; help: string; actions?: ReactNode; children: ReactNode }) {
  return (
    <Card>
      <Card.Header className="flex flex-row flex-wrap items-start gap-3">
        <div className="min-w-0 flex-1 basis-52">
          <Card.Title>{title}</Card.Title>
          <Card.Description>{help}</Card.Description>
        </div>
        {actions}
      </Card.Header>
      <Card.Content>{children}</Card.Content>
    </Card>
  );
}

function Shares({ rows, total, name }: { rows: readonly RadioShare[]; total: number; name: (n: string) => string }) {
  if (!rows.length || total <= 0) return <p className="text-sm text-[var(--muted)]">{A.nobody}</p>;
  return (
    <ul className="flex flex-col gap-3">
      {rows.slice(0, 10).map((r) => {
        const pct = (100 * r.hours) / total;
        return (
          <li key={r.name} className="flex flex-col gap-1 text-sm">
            <span className="flex items-baseline gap-2">
              <span className="min-w-0 flex-1 break-words">{name(r.name)}</span>
              <span className="tabular-nums text-[var(--muted)]">{num(r.hours)} h</span>
              <span className="w-12 text-right font-medium tabular-nums">{num(pct, 0)} %</span>
            </span>
            <svg viewBox="0 0 100 8" preserveAspectRatio="none" className="h-2 w-full" aria-hidden>
              <rect width="100" height="8" className="fill-[var(--surface-secondary)]" />
              <rect width={Math.max(0.5, pct)} height="8" className="fill-[var(--accent-soft-foreground)]" />
            </svg>
          </li>
        );
      })}
    </ul>
  );
}

const PAGE = 31;

function Rows({ rows, single }: { rows: readonly RadioAudience[]; single: boolean }) {
  const [all, setAll] = useState(false);
  const visible = all ? rows : rows.slice(0, PAGE);
  const cell = "px-1.5 py-2 text-right tabular-nums sm:px-3";
  return (
    <div className="flex flex-col gap-2">
      <table className="w-full text-xs sm:text-sm" data-testid="radio-audience-table">
        <thead>
          <tr className="border-b border-[var(--border)] text-[var(--muted)]">
            <th scope="col" className="py-2 pr-1.5 text-left font-medium">{single ? A.colHour : A.colDay}</th>
            <th scope="col" className={`${cell} font-medium`}>{A.colAverage}</th>
            <th scope="col" className={`${cell} font-medium`}>{A.colPeak}</th>
            <th scope="col" className={`${cell} font-medium`}>{A.colSessions}</th>
            <th scope="col" className={`${cell} font-medium`}>{A.colHours}</th>
            {single ? null : <th scope="col" className={`${cell} hidden font-medium sm:table-cell`}>{A.colUnique}</th>}
          </tr>
        </thead>
        <tbody>
          {visible.map((a) => (
            <tr key={a.at} className="border-b border-[var(--border)] last:border-0">
              <th scope="row" className="py-2 pr-1.5 text-left font-medium">{single ? `${(a.at ?? "").slice(11)}:00` : long(a.at ?? "")}</th>
              <td className={cell}>{num(a.average)}</td>
              <td className={cell}>{num(a.peak)}</td>
              <td className={cell}>{num(a.sessions)}</td>
              <td className={cell}>{num(a.hours)}</td>
              {single ? null : <td className={`${cell} hidden sm:table-cell`}>{num(a.unique ?? 0)}</td>}
            </tr>
          ))}
        </tbody>
      </table>
      {!all && rows.length > PAGE ? <div><Button size="sm" variant="ghost" onPress={() => setAll(true)}>{fmt(A.showAll, { n: rows.length })}</Button></div> : null}
    </div>
  );
}
