import { useCallback, useMemo, useState } from "react";
import { Button, Card, Chip, ToggleButton } from "@heroui/react";
import { ChartColumn, Clock, Eye, RefreshCw, Upload } from "lucide-react";
import { Choice } from "../../components/Choice";
import { KpiCard } from "../../components/KpiCard";
import { EmptyView, ErrorView, LoadingView, problemOf } from "../../components/StateViews";
import {
  byPlatform, bytesText, duration, hoursByDay, platformOf, rateText, sessionsSince, totalsOf, type RestreamApi, type RestreamSession,
} from "../../core/agent/restream";
import { fmt } from "../../i18n/es";
import { useLoad } from "../radio/common";
import { DayColumns, TimeLine } from "./charts";
import { PlatformTile, X, whenText } from "./common";

const S = X.stats;
const PAGE = 10;

function SessionRow({ s }: { s: RestreamSession }) {
  const [open, setOpen] = useState(false);
  const seconds = Math.max(1, (Date.parse(s.to) - Date.parse(s.from)) / 1000);
  const points = s.points ?? [];
  const targets = s.targets ?? [];
  const time = (x: number) => whenText(new Date(x * 1000).toISOString(), new Date(s.from));
  const gap = points.length > 1 ? 3 * Math.max(10, (points[points.length - 1]!.t - points[0]!.t) / (points.length - 1)) : 30;
  return (
    <li className="flex flex-col gap-3 border-t border-[var(--border)] py-4 first:border-0 first:pt-0" data-testid="restream-session">
      <div className="flex flex-wrap items-center gap-x-4 gap-y-2">
        <div className="min-w-0 flex-1 basis-52">
          <p className="flex flex-wrap items-center gap-2 font-medium"><span className="break-words">{s.name}</span>{s.on ? <Chip size="sm" color="success" variant="soft">{S.now}</Chip> : null}</p>
          <p className="text-sm text-[var(--muted)]">{whenText(s.from)} · {duration(seconds)} · {s.by === "schedule" ? S.schedule : S.manual}</p>
        </div>
        <ul className="flex flex-wrap gap-1">{targets.map((x) => <li key={x.dest}><PlatformTile platform={x.platform} size={24} /><span className="sr-only">{x.name}</span></li>)}</ul>
        {s.peak ? <span className="inline-flex items-center gap-1 text-sm tabular-nums"><Eye size={14} aria-hidden /> {s.peak}</span> : null}
        <Button size="sm" variant="ghost" onPress={() => setOpen(!open)} aria-expanded={open}>{open ? S.hide : S.detail}</Button>
      </div>
      {open ? (
        <div className="flex flex-col gap-5 rounded-2xl bg-[var(--surface-secondary)] p-4">
          {s.backup || s.lost ? <p className="text-sm">{[s.backup ? fmt(S.backup, { time: duration(s.backup) }) : "", s.lost ? fmt(S.lost, { time: duration(s.lost) }) : ""].filter(Boolean).join(" · ")}</p> : null}
          <ul className="flex flex-col gap-3">
            {targets.map((x) => (
              <li key={x.dest} className="flex flex-wrap items-center gap-x-4 gap-y-1 text-sm">
                <span className="flex min-w-0 flex-1 basis-40 items-center gap-2 font-medium"><PlatformTile platform={x.platform} size={24} /> <span className="break-words">{x.name || platformOf(x.platform).label}</span></span>
                <span className="tabular-nums">{duration(x.seconds)}</span>
                <span className="tabular-nums">{bytesText(x.bytes)}</span>
                {x.seconds ? <span className="tabular-nums">{rateText((x.bytes * 8) / 1000 / x.seconds)}</span> : null}
                {x.peak ? <span className="tabular-nums">{fmt(S.atMost, { n: x.peak })}</span> : null}
                {x.retries ? <span className="tabular-nums">{fmt(X.room.retries, { n: x.retries })}</span> : null}
                {x.error ? <span className="basis-full text-xs text-[var(--muted)]">{X.errors[x.error] ?? x.error}</span> : null}
              </li>
            ))}
          </ul>
          {points.length > 5 ? (
            <figure><figcaption className="mb-2 text-sm font-medium">{X.room.rate}</figcaption>
              <TimeLine name={X.room.rate} gap={gap} label={time} value={(v) => rateText(v * 1000)} items={points.map((p) => ({ x: p.t, v: p.k / 1000, title: time(p.t) }))} /></figure>
          ) : null}
          {s.peak && points.length > 5 ? (
            <figure><figcaption className="mb-2 text-sm font-medium">{X.room.viewersChart}</figcaption>
              <TimeLine whole name={X.room.viewersChart} gap={gap} label={time} value={(v) => fmt(X.live.viewers, { n: v })} items={points.map((p) => ({ x: p.t, v: p.v ?? 0, title: time(p.t) }))} /></figure>
          ) : null}
        </div>
      ) : null}
    </li>
  );
}

export function StatsView({ api }: { api: RestreamApi }) {
  const { data, error, reload } = useLoad(useCallback(() => api.history(), [api]), 30000);
  const [range, setRange] = useState("30");
  const [shown, setShown] = useState(PAGE);
  const list = useMemo(() => sessionsSince(data ?? [], Number(range), Date.now()), [data, range]);
  if (error && !data) return <ErrorView title={X.failed} problem={problemOf(error)} onRetry={reload} />;
  if (!data) return <LoadingView label={X.loading} variant="cards" />;
  if (data.length === 0) return <EmptyView icon={ChartColumn} title={S.empty} text={S.emptyHint} />;
  const sum = totalsOf(list);
  const platforms = byPlatform(list);
  const oldest = Math.ceil((Date.now() - Math.min(...data.map((s) => Date.parse(s.from)))) / 86400000);
  const days = hoursByDay(list, Number(range) || Math.min(90, Math.max(7, oldest)), new Date());
  const dayText = (d: Date) => d.toLocaleDateString("es", { day: "numeric", month: "short" });
  return (
    <div className="flex flex-col gap-6">
      <Choice value={range} onChange={(r) => { setRange(r); setShown(PAGE); }} aria-label={S.range} isDetached className="flex-wrap justify-start gap-1.5 self-start">
        {["7", "30", "90", "0"].map((r) => <ToggleButton key={r} id={r}>{S.ranges[r]}</ToggleButton>)}
      </Choice>
      {list.length === 0 ? <EmptyView icon={ChartColumn} title={S.emptyRange} /> : (
        <>
          <div className="grid grid-cols-2 gap-3 xl:grid-cols-4">
            <KpiCard icon={<Clock size={16} aria-hidden />} label={S.hours} value={duration(sum.seconds)} hint={fmt(S.hoursHint, { n: sum.sessions })} />
            <KpiCard icon={<Upload size={16} aria-hidden />} label={S.sent} value={bytesText(sum.bytes)} />
            <KpiCard icon={<Eye size={16} aria-hidden />} label={S.peak} value={sum.peak ? String(sum.peak) : "—"} hint={S.peakHint} />
            <KpiCard icon={<RefreshCw size={16} aria-hidden />} label={S.cuts} value={String(sum.retries)} hint={fmt(S.cutsHint, { time: duration(sum.backup) })} />
          </div>
          <div className="grid grid-cols-1 items-start gap-6 lg:grid-cols-2">
            <Card>
              <Card.Header><Card.Title>{S.perDay}</Card.Title></Card.Header>
              <Card.Content>
                <DayColumns name={S.perDay} value={(v) => duration(v * 3600)} label={(i) => dayText(days[i]!.day)} items={days.map((d) => ({ x: d.day.getTime(), v: d.hours, title: dayText(d.day) }))} />
              </Card.Content>
            </Card>
            <Card>
              <Card.Header><Card.Title>{S.perPlatform}</Card.Title></Card.Header>
              <Card.Content>
                <ul className="flex flex-col gap-4">
                  {platforms.map((p) => (
                    <li key={p.platform} className="flex items-center gap-3">
                      <PlatformTile platform={p.platform} />
                      <div className="min-w-0 flex-1">
                        <div className="flex flex-wrap items-baseline justify-between gap-x-3 text-sm"><span className="font-medium">{platformOf(p.platform).label}</span><span className="tabular-nums">{duration(p.seconds)}</span></div>
                        <div className="mt-1.5 h-2 rounded bg-[var(--surface-secondary)]"><div className="h-2 rounded bg-[var(--accent-soft-foreground)]" style={{ width: `${Math.max(1, (100 * p.seconds) / Math.max(1, platforms[0]!.seconds))}%` }} /></div>
                        <p className="mt-1 text-xs tabular-nums text-[var(--muted)]">{[bytesText(p.bytes), p.peak ? fmt(S.atMost, { n: p.peak }) : "", p.retries ? fmt(X.room.retries, { n: p.retries }) : ""].filter(Boolean).join(" · ")}</p>
                      </div>
                    </li>
                  ))}
                </ul>
              </Card.Content>
            </Card>
          </div>
          <Card>
            <Card.Header><Card.Title>{S.list}</Card.Title></Card.Header>
            <Card.Content className="flex flex-col gap-3">
              <ul>{list.slice(0, shown).map((s) => <SessionRow key={s.id} s={s} />)}</ul>
              {list.length > shown ? <Button variant="secondary" className="self-center" onPress={() => setShown(shown + PAGE)}>{S.showMore}</Button> : null}
              <p className="text-xs text-[var(--muted)]">{S.kept}</p>
            </Card.Content>
          </Card>
        </>
      )}
    </div>
  );
}
