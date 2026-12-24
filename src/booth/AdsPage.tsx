import { useState } from "react";
import { Button, Card, Chip, Spinner, ToggleButton, toast } from "@heroui/react";
import { Pencil, Play, Plus, Trash2 } from "lucide-react";
import { api, type AdBreak, type AdSpot, type Ads } from "./api";
import { Choice } from "../components/Choice";
import { AdReportCard } from "./AdReportCard";
import { BreakForm, SpotForm } from "./AdForms";
import { ConfirmRemove } from "./ConfirmRemove";
import { B, errorText, fmt, usePoll } from "./common";
import { dayText, isoDay, spotState } from "./lists";
import { boothAuto } from "../i18n/es/boothAuto";
import { boothLists } from "../i18n/es/boothLists";

const A = boothLists.ads;
const DAYS = boothAuto.events.dayNames;
type Tab = "breaks" | "spots" | "report";

/** The advertising: each advertiser's spots, the breaks that play them and the proof of when they went out. */
export function AdsPage() {
  const ads = usePoll(api.ads, 10000);
  const [tab, setTab] = useState<Tab>("breaks");
  const v = ads.data;
  const save = async (next: Ads) => {
    try {
      await api.saveAds(next);
      toast.success(B.saved);
      ads.reload();
      return true;
    } catch (e) {
      toast.danger(B.failed, { description: errorText(e) });
      return false;
    }
  };
  const at = v?.next ? new Date(v.next.at) : null;
  const time = at?.toLocaleTimeString("es", { hour: "2-digit", minute: "2-digit" }) ?? "";
  return (
    <div className="flex flex-col gap-4">
      <header>
        <h1 className="text-2xl font-black">{A.title}</h1>
        <p className="text-sm text-[var(--muted)]">{A.help}</p>
      </header>
      {v?.next && at ? (
        <p className="text-sm font-semibold" data-testid="booth-ads-next">
          {fmt(A.next, { name: v.next.name, when: isoDay(at) === isoDay(new Date()) ? fmt(A.today, { time }) : fmt(A.otherDay, { day: DAYS[at.getDay()] ?? "", time }) })}
        </p>
      ) : null}
      <Choice value={tab} onChange={setTab} aria-label={A.title} className="flex flex-wrap gap-2">
        {(["breaks", "spots", "report"] as const).map((t) => <ToggleButton key={t} id={t} data-testid={`booth-ads-tab-${t}`}>{A.tabs[t]}</ToggleButton>)}
      </Choice>
      {!v ? <Spinner aria-label={B.loading} />
        : tab === "breaks" ? <Breaks ads={v} save={save} />
        : tab === "spots" ? <Spots ads={v} save={save} />
        : <AdReportCard />}
    </div>
  );
}

type Props = { ads: Ads; save: (a: Ads) => Promise<boolean> };

/** The element at `at` changed, or added at the end with -1. */
function put<T>(list: T[], at: number, x: T): T[] {
  return at < 0 ? [...list, x] : list.map((y, i) => (i === at ? x : y));
}

function Breaks({ ads, save }: Props) {
  const T = A.break;
  const [editing, setEditing] = useState<{ at: number; b: AdBreak } | null>(null);
  const [removing, setRemoving] = useState<AdBreak | null>(null);
  const play = async (b: AdBreak) => {
    try {
      await api.playBreak(b.id);
      toast.success(b.cut ? T.playingCut : T.playing);
    } catch (e) {
      toast.danger(B.failed, { description: errorText(e) });
    }
  };
  if (editing) {
    return <BreakForm value={editing.b} spots={ads.spots} onCancel={() => setEditing(null)}
      onSave={async (b) => { if (await save({ spots: ads.spots, breaks: put(ads.breaks, editing.at, b) })) setEditing(null); }} />;
  }
  return (
    <>
      <div>
        <Button variant="primary" onPress={() => setEditing({ at: -1, b: { id: "", name: "", times: [], spots: [] } })} data-testid="booth-break-add">
          <Plus size={14} aria-hidden />{T.add}
        </Button>
      </div>
      <Card>
        <Card.Content>
          {ads.breaks.length === 0 ? <p className="text-sm text-[var(--muted)]">{T.none}</p> : (
            <ul className="flex flex-col divide-y divide-[var(--border)]" data-testid="booth-breaks">
              {ads.breaks.map((b, i) => (
                <li key={b.id} className="flex flex-wrap items-center gap-x-3 gap-y-2 py-3">
                  <span className="flex min-w-0 flex-1 basis-56 flex-col gap-0.5">
                    <span className="break-words text-sm font-semibold">{b.name || A.tabs.breaks}</span>
                    <span className="break-words text-xs tabular-nums text-[var(--muted)]">
                      {b.times.length ? b.times.join(" · ") : T.manual}
                    </span>
                    <span className="break-words text-xs text-[var(--muted)]">
                      {b.days?.length && b.days.length < 7 ? b.days.map((d) => DAYS[d]).join(", ") : boothAuto.events.everyDay}
                      {" · "}{b.spots.length === 1 ? T.countOne : fmt(T.count, { n: b.spots.length })}
                      {b.max ? ` · ${fmt(T.turns, { n: b.max })}` : ""}
                    </span>
                  </span>
                  <span className="flex flex-wrap items-center gap-1">
                    {b.disabled ? <Chip size="sm">{B.state.disabled}</Chip> : null}
                    <Button size="sm" variant="secondary" isDisabled={!b.spots.length} onPress={() => void play(b)} data-testid="booth-break-play"><Play size={14} aria-hidden />{T.play}</Button>
                    <Button isIconOnly size="sm" variant="ghost" aria-label={A.edit} onPress={() => setEditing({ at: i, b })}><Pencil size={14} aria-hidden /></Button>
                    <Button isIconOnly size="sm" variant="ghost" aria-label={A.remove} onPress={() => setRemoving(b)}><Trash2 size={14} aria-hidden /></Button>
                  </span>
                </li>
              ))}
            </ul>
          )}
        </Card.Content>
      </Card>
      {removing ? (
        <ConfirmRemove title={A.remove} text={fmt(T.removeText, { name: removing.name })} action={A.remove} onClose={() => setRemoving(null)}
          onConfirm={() => void save({ spots: ads.spots, breaks: ads.breaks.filter((x) => x.id !== removing.id) })} />
      ) : null}
    </>
  );
}

function Spots({ ads, save }: Props) {
  const T = A.spot;
  const [editing, setEditing] = useState<{ at: number; s: AdSpot } | null>(null);
  const [removing, setRemoving] = useState<AdSpot | null>(null);
  const today = isoDay(new Date());
  if (editing) {
    return <SpotForm value={editing.s} advertisers={[...new Set(ads.spots.map((s) => s.advertiser))].sort()} onCancel={() => setEditing(null)}
      onSave={async (s) => { if (await save({ spots: put(ads.spots, editing.at, s), breaks: ads.breaks })) setEditing(null); }} />;
  }
  const sorted = ads.spots.map((s, i) => ({ s, i })).sort((a, b) => a.s.advertiser.localeCompare(b.s.advertiser) || a.s.name.localeCompare(b.s.name));
  return (
    <>
      <div>
        <Button variant="primary" onPress={() => setEditing({ at: -1, s: { id: "", advertiser: "", name: "", path: "" } })} data-testid="booth-spot-add">
          <Plus size={14} aria-hidden />{T.add}
        </Button>
      </div>
      <Card>
        <Card.Content>
          {sorted.length === 0 ? <p className="text-sm text-[var(--muted)]">{T.none}</p> : (
            <ul className="flex flex-col divide-y divide-[var(--border)]" data-testid="booth-spots">
              {sorted.map(({ s, i }) => {
                const state = spotState(s, today);
                const n = ads.breaks.filter((b) => b.spots.includes(s.id)).length;
                const dates = s.from && s.to ? fmt(T.dates.both, { from: dayText(s.from), to: dayText(s.to) })
                  : s.from ? fmt(T.dates.from, { from: dayText(s.from) }) : s.to ? fmt(T.dates.to, { to: dayText(s.to) }) : "";
                return (
                  <li key={s.id} className="flex flex-wrap items-center gap-x-3 gap-y-2 py-3">
                    <span className="flex min-w-0 flex-1 basis-56 flex-col gap-0.5">
                      <span className="break-words text-sm font-semibold">{s.advertiser}</span>
                      <span className="break-words text-sm">{s.name}</span>
                      <span className="break-words text-xs text-[var(--muted)]">
                        {dates ? `${dates} · ` : ""}{n === 0 ? T.inNone : n === 1 ? T.inOneBreak : fmt(T.inBreaks, { n })}
                      </span>
                    </span>
                    <span className="flex flex-wrap items-center gap-1">
                      <Chip size="sm" color={state === "running" ? "success" : "default"}>
                        {state === "waiting" ? fmt(T.waiting, { date: dayText(s.from ?? "") }) : state === "over" ? fmt(T.over, { date: dayText(s.to ?? "") }) : T[state]}
                      </Chip>
                      <Button isIconOnly size="sm" variant="ghost" aria-label={A.edit} onPress={() => setEditing({ at: i, s })}><Pencil size={14} aria-hidden /></Button>
                      <Button isIconOnly size="sm" variant="ghost" aria-label={A.remove} onPress={() => setRemoving(s)}><Trash2 size={14} aria-hidden /></Button>
                    </span>
                  </li>
                );
              })}
            </ul>
          )}
        </Card.Content>
      </Card>
      {removing ? (
        <ConfirmRemove title={A.remove} text={fmt(T.removeText, { name: removing.name })} action={A.remove} onClose={() => setRemoving(null)}
          onConfirm={() => void save({ spots: ads.spots.filter((x) => x.id !== removing.id), breaks: ads.breaks.map((b) => ({ ...b, spots: b.spots.filter((id) => id !== removing.id) })) })} />
      ) : null}
    </>
  );
}
