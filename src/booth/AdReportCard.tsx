import { useEffect, useState } from "react";
import { Button, Card, Chip, Input, Label, ListBox, Select, Spinner, TextField } from "@heroui/react";
import { Download } from "lucide-react";
import { api, reportUrl, type AdReport } from "./api";
import { B, errorText, fmt, num, useCanSave } from "./common";
import { dayText, rangeDays, type ReportRange } from "./lists";
import { boothLists } from "../i18n/es/boothLists";

const R = boothLists.ads.report;
const RANGES: ReportRange[] = ["today", "week", "month", "last"];
const PAGE = 100;

/** What went out between two days, from the broadcast log: how often each spot, and each time it did. */
export function AdReportCard() {
  const canSave = useCanSave();
  const [days, setDays] = useState(() => rangeDays("month", new Date()));
  const [who, setWho] = useState("");
  const [rep, setRep] = useState<AdReport | null>(null);
  const [error, setError] = useState("");
  const [shown, setShown] = useState(PAGE);
  useEffect(() => {
    if (!days.from || !days.to) return;
    let stale = false;
    setShown(PAGE);
    api.adReport(days.from, days.to, who).then(
      (r) => { if (!stale) { setRep(r); setError(""); } },
      (e) => { if (!stale) { setRep(null); setError(errorText(e)); } },
    );
    return () => { stale = true; };
  }, [days, who]);
  const names = who && !rep?.advertisers.includes(who) ? [who, ...(rep?.advertisers ?? [])] : rep?.advertisers ?? [];
  const plays = [...(rep?.plays ?? [])].reverse();
  return (
    <Card>
      <Card.Content className="flex flex-col gap-4">
        <p className="text-xs text-[var(--muted)]">{R.help}</p>
        <div className="flex flex-wrap gap-2">
          {RANGES.map((r) => <Button key={r} size="sm" variant="secondary" onPress={() => setDays(rangeDays(r, new Date()))} data-testid={`booth-report-${r}`}>{R.ranges[r]}</Button>)}
        </div>
        <div className="flex flex-wrap items-end gap-3">
          <TextField type="date" value={days.from} onChange={(v) => setDays((d) => ({ ...d, from: v }))} className="w-44"><Label className="text-xs">{R.from}</Label><Input /></TextField>
          <TextField type="date" value={days.to} onChange={(v) => setDays((d) => ({ ...d, to: v }))} className="w-44"><Label className="text-xs">{R.to}</Label><Input /></TextField>
          <Select selectedKey={who || "*"} onSelectionChange={(k) => k !== null && setWho(k === "*" ? "" : String(k))} className="flex min-w-0 max-w-sm flex-1 basis-48 flex-col gap-1.5">
            <Label className="text-xs">{R.advertiser}</Label>
            <Select.Trigger><Select.Value /><Select.Indicator /></Select.Trigger>
            <Select.Popover>
              <ListBox>
                <ListBox.Item id="*" textValue={R.all}>{R.all}</ListBox.Item>
                {names.map((n) => <ListBox.Item key={n} id={n} textValue={n}>{n}</ListBox.Item>)}
              </ListBox>
            </Select.Popover>
          </Select>
          {!canSave ? null : <Button variant="secondary" isDisabled={!plays.length} onPress={() => { window.location.href = reportUrl(days.from, days.to, who); }} data-testid="booth-report-download">
            <Download size={14} aria-hidden />{R.download}
          </Button>}
        </div>
        {error ? <p className="text-sm text-[var(--warning)]">{error}</p> : !rep ? <Spinner aria-label={B.loading} /> : plays.length === 0 ? (
          <p className="text-sm text-[var(--muted)]">{R.none}</p>
        ) : (
          <>
            <ul className="flex flex-col divide-y divide-[var(--border)]" data-testid="booth-report-totals">
              {rep.totals.map((t) => (
                <li key={`${t.advertiser}|${t.name}`} className="flex flex-wrap items-center gap-x-3 gap-y-1 py-2">
                  <span className="flex min-w-0 flex-1 basis-48 flex-col">
                    <span className="break-words text-sm font-semibold">{t.advertiser}</span>
                    <span className="break-words text-xs text-[var(--muted)]">{t.name}</span>
                  </span>
                  <span className="text-sm font-bold tabular-nums">{t.plays === 1 ? R.playsOne : fmt(R.plays, { n: t.plays })}</span>
                  {t.failed ? <Chip size="sm" color="warning">{fmt(R.failed, { n: t.failed })}</Chip> : null}
                </li>
              ))}
            </ul>
            <div className="flex flex-col gap-1">
              <span className="text-xs font-semibold">{R.detail}</span>
              <ul className="flex flex-col divide-y divide-[var(--border)]" data-testid="booth-report-plays">
                {plays.slice(0, shown).map((p, i) => {
                  const [day, hour] = p.at.split(" ");
                  return (
                    <li key={`${p.at}-${i}`} className="flex flex-wrap items-center gap-x-3 gap-y-1 py-1.5 text-sm">
                      <span className="w-40 shrink-0 tabular-nums text-[var(--muted)]">{dayText(day ?? "")} {hour}</span>
                      <span className="min-w-0 flex-1 basis-48 break-words">{p.advertiser} · {p.name}{p.break ? <span className="text-[var(--muted)]"> · {p.break}</span> : null}</span>
                      <span className="tabular-nums text-[var(--muted)]">{fmt(R.secs, { s: num(p.secs, 1) })}</span>
                      {p.result ? <Chip size="sm" color="warning">{R.results[p.result]}</Chip> : null}
                    </li>
                  );
                })}
              </ul>
              {plays.length > shown ? <div><Button size="sm" variant="ghost" onPress={() => setShown((n) => n + PAGE)}>{R.more}</Button></div> : null}
            </div>
          </>
        )}
      </Card.Content>
    </Card>
  );
}
