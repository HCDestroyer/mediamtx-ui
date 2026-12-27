import { useContext, useState } from "react";
import { Button, Card, Chip, Input, Label, ListBox, ProgressBar, Select, TextField, ToggleButton, toast } from "@heroui/react";
import { ArrowDown, ArrowUp, Clock, Download, ListPlus, Play, RadioTower, SkipForward, Square, SquareCheck, X } from "lucide-react";
import { api, logUrl, minutes, noEnd, trackName, type AutoMode, type AutoStatus, type PlayingTrack, type QueueItem, type Settings } from "./api";
import { MicCard } from "./MicCard";
import { PageTabs, usePageTab } from "./PageTabs";
import { RelayForm } from "./RelayForm";
import { RotationCard } from "./RotationCard";
import { B, clock, errorText, fmt, useCanSave, useOnPhone, usePoll, GoTo } from "./common";
import { Choice } from "../components/Choice";
import { boothAuto } from "../i18n/es/boothAuto";
import { boothLists } from "../i18n/es/boothLists";

const A = boothAuto.auto;
const T = boothAuto.tabs.auto;

type Props = { settings: Settings; onSaved: () => void };

/** The automation: what plays, what comes and when, and its buttons. */
export function AutoPage({ settings, onSaved }: Props) {
  const auto = usePoll(api.auto, 500);
  const phone = useOnPhone();
  const [tab, setTab] = usePageTab<keyof typeof T>("auto");
  const st = auto.data;
  const run = async (f: () => Promise<unknown>) => {
    try {
      await f();
      auto.reload();
    } catch (e) {
      toast.danger(B.failed, { description: errorText(e) });
    }
  };
  const useAsInput = () => run(async () => {
    await (phone ? api.inputAuto() : api.save({ ...settings, input: "auto" }));
    onSaved();
  });
  return (
    <div className="flex flex-col gap-4">
      <header>
        <h1 className="text-2xl font-black">{A.title}</h1>
        <p className="text-sm text-[var(--muted)]">{A.help}</p>
      </header>
      {settings.input !== "auto" ? (
        <div className="flex flex-wrap items-center gap-3 rounded-xl bg-[var(--surface-secondary)] p-3 text-sm" data-testid="booth-auto-not-input">
          <span className="min-w-0 flex-1 basis-56">{A.notInput}</span>
          <Button size="sm" variant="primary" onPress={() => void useAsInput()}>{A.useIt}</Button>
        </div>
      ) : null}
      {st ? (
        <PageTabs page="auto" label={A.title} tab={tab} onTab={setTab} tabs={[
          { id: "player", label: T.player, content: (
            <>
              <div className="grid items-start gap-4 lg:grid-cols-[3fr_2fr]">
                <NowCard st={st} run={run} />
                <MicCard />
              </div>
              <QueueCard st={st} run={run} />
            </>
          ) },
          { id: "rotation", label: T.rotation, content: <RotationCard /> },
          { id: "log", label: T.log, content: <LogCard st={st} /> },
        ]} />
      ) : null}
    </div>
  );
}

type Run = (f: () => Promise<unknown>) => Promise<void>;

function NowCard({ st, run }: { st: AutoStatus; run: Run }) {
  const [relay, setRelay] = useState(false);
  return (
    <Card>
      <Card.Header className="flex flex-row flex-wrap items-center gap-2">
        <Card.Title className="min-w-0 flex-1">{A.now}</Card.Title>
        {!st.playing ? <Chip size="sm">{A.stopped}</Chip> : null}
      </Card.Header>
      <Card.Content className="flex flex-col gap-4">
        {st.now ? <Deck p={st.now} testId="booth-auto-now" /> : <p className="text-sm text-[var(--muted)]">{A.nothing}</p>}
        {st.next ? <p className="break-words text-sm text-[var(--muted)]">{fmt(A.comingIn, { name: trackName(st.next.track) })}</p> : null}
        {st.error ? <p className="break-words text-sm text-[var(--warning)]" data-testid="booth-auto-error">{fmt(A.failed, { error: st.error })}</p> : null}
        <div className="flex flex-wrap items-center gap-2">
          {st.playing ? (
            <Button variant="secondary" onPress={() => void run(() => api.autoAction("stop"))} data-testid="booth-auto-stop">
              <Square size={14} aria-hidden />{A.stop}
            </Button>
          ) : (
            <Button variant="primary" onPress={() => void run(() => api.autoAction("play"))} data-testid="booth-auto-play">
              <Play size={14} aria-hidden />{A.play}
            </Button>
          )}
          <Button variant="ghost" isDisabled={!st.now} onPress={() => void run(() => api.autoAction("next"))} data-testid="booth-auto-next">
            <SkipForward size={14} aria-hidden />{A.next}
          </Button>
          <Button variant="ghost" onPress={() => void run(() => api.autoAction("time"))} data-testid="booth-auto-time">
            <Clock size={14} aria-hidden />{A.sayTime}
          </Button>
          <ToggleButton isSelected={!!st.stopAfter} isDisabled={!st.now || !st.playing || noEnd(st.now.left)} onChange={() => void run(() => api.autoAction("after"))} data-testid="booth-auto-after">
            <SquareCheck size={14} aria-hidden />{A.stopAfter}
          </ToggleButton>
          <Button variant="ghost" isDisabled={relay} onPress={() => setRelay(true)} data-testid="booth-auto-relay">
            <RadioTower size={14} aria-hidden />{A.relay}
          </Button>
        </div>
        {st.stopAfter ? <p className="text-sm text-[var(--warning)]" data-testid="booth-auto-stopping">{A.stoppingAfter}</p> : null}
        {relay ? <RelayForm onDone={() => setRelay(false)} /> : null}
        <div className="flex flex-col gap-2">
          <Choice value={st.mode} onChange={(m: AutoMode) => void run(() => api.autoMode(m))} aria-label={A.mode} className="flex flex-wrap gap-2">
            {(["auto", "assisted"] as const).map((m) => <ToggleButton key={m} id={m} data-testid={`booth-auto-mode-${m}`}>{A.modes[m]}</ToggleButton>)}
          </Choice>
          <p className="text-xs text-[var(--muted)]">{A.modeHelp[st.mode]}</p>
        </div>
      </Card.Content>
    </Card>
  );
}

/** A track on a deck: its name, how far it went and what is left. */
function Deck({ p, testId }: { p: PlayingTrack; testId: string }) {
  const start = p.track.analyzed ? p.track.cueIn ?? 0 : 0;
  const total = Math.max(1, p.pos + p.left - start);
  const done = Math.min(100, Math.max(0, ((p.pos - start) / total) * 100));
  return (
    <div className="flex flex-col gap-2" data-testid={testId}>
      <div className="flex flex-wrap items-baseline gap-2">
        <span className="min-w-0 flex-1 basis-56 break-words text-lg font-bold">{trackName(p.track)}</span>
        {p.ad ? <Chip size="sm" color="accent">{fmt(A.spot, { advertiser: p.ad.advertiser })}</Chip> : null}
        {p.fading ? <Chip size="sm" color="warning">{A.fading}</Chip> : null}
      </div>
      {noEnd(p.left) ? null : (
        <ProgressBar aria-label={trackName(p.track)} value={done} className="w-full">
          <ProgressBar.Track><ProgressBar.Fill /></ProgressBar.Track>
        </ProgressBar>
      )}
      <div className="flex justify-between gap-2 text-xs tabular-nums text-[var(--muted)]">
        <span>{minutes(p.pos - start)}</span>
        <span>{noEnd(p.left) ? boothAuto.relay.staying : fmt(A.left, { t: minutes(p.left) })}</span>
      </div>
    </div>
  );
}

function QueueCard({ st, run }: { st: AutoStatus; run: Run }) {
  const go = useContext(GoTo);
  const now = Date.now();
  const move = (it: QueueItem, to: number) => run(() => api.queueMove(it.id, to));
  return (
    <Card>
      <Card.Header><Card.Title>{A.queue}</Card.Title></Card.Header>
      <Card.Content className="flex flex-col gap-3">
        {st.queue.length === 0 ? (
          <div className="flex flex-col items-start gap-3">
            <p className="text-sm text-[var(--muted)]">{st.mode === "auto" ? A.queueEmptyAuto : A.queueEmpty}</p>
            <Button size="sm" variant="secondary" onPress={() => go("library")}>{A.goLibrary}</Button>
          </div>
        ) : (
          <ul className="flex flex-col divide-y divide-[var(--border)]" data-testid="booth-auto-queue">
            {st.queue.map((it, i) => (
              <li key={it.id} className="flex flex-wrap items-center gap-x-3 gap-y-1 py-2">
                <span className="w-16 shrink-0 text-xs tabular-nums text-[var(--muted)]">
                  {noEnd(it.eta) ? boothAuto.relay.afterIt : clock(new Date(now + it.eta * 1000).toISOString()).slice(0, 5)}
                </span>
                <span className="flex min-w-0 flex-1 basis-48 flex-col">
                  <span className="break-words text-sm font-semibold">{it.ad ? it.ad.name : trackName(it.track)}</span>
                  <span className="text-xs text-[var(--muted)]">
                    {it.track.path.startsWith("nodo:radio:0:") ? boothAuto.relay.staying : minutes(it.track.duration)}{it.ad ? ` · ${fmt(A.spot, { advertiser: it.ad.advertiser })}` : ""}{it.auto ? ` · ${A.chosen}` : ""}{it.event ? ` · ${fmt(A.event, { name: it.event })}` : ""}
                  </span>
                </span>
                <span className="flex shrink-0 gap-1">
                  <Button isIconOnly size="sm" variant="ghost" aria-label={A.up} isDisabled={i === 0} onPress={() => void move(it, i - 1)}>
                    <ArrowUp size={14} aria-hidden />
                  </Button>
                  <Button isIconOnly size="sm" variant="ghost" aria-label={A.down} isDisabled={i === st.queue.length - 1} onPress={() => void move(it, i + 1)}>
                    <ArrowDown size={14} aria-hidden />
                  </Button>
                  <Button isIconOnly size="sm" variant="ghost" aria-label={A.remove} onPress={() => void run(() => api.queueRemove(it.id))}>
                    <X size={14} aria-hidden />
                  </Button>
                </span>
              </li>
            ))}
          </ul>
        )}
        {st.queue.some((it) => !it.auto) ? <QueueTools run={run} /> : null}
      </Card.Content>
    </Card>
  );
}

/** Saves what the operator queued as a list, or empties the queue. */
function QueueTools({ run }: { run: Run }) {
  const L = boothLists.lists;
  const [name, setName] = useState<string | null>(null);
  if (name === null) {
    return (
      <div className="flex flex-wrap gap-2">
        <Button size="sm" variant="ghost" onPress={() => setName("")} data-testid="booth-queue-save"><ListPlus size={14} aria-hidden />{L.saveQueue}</Button>
        <Button size="sm" variant="ghost" onPress={() => void run(api.queueClear)} data-testid="booth-queue-clear"><X size={14} aria-hidden />{L.clearQueue}</Button>
      </div>
    );
  }
  const save = () => run(async () => {
    await api.saveQueue(name);
    toast.success(L.saved);
    setName(null);
  });
  return (
    <form className="flex flex-col gap-1" onSubmit={(e) => { e.preventDefault(); void save(); }}>
      <div className="flex flex-wrap items-end gap-2">
        <TextField value={name} onChange={setName} autoFocus className="min-w-0 max-w-sm flex-1 basis-48">
          <Label className="text-xs">{L.name}</Label>
          <Input placeholder={L.namePlaceholder} data-testid="booth-queue-name" />
        </TextField>
        <Button type="submit" variant="primary" isDisabled={!name.trim()}>{L.save}</Button>
        <Button variant="ghost" onPress={() => setName(null)}>{B.cancel}</Button>
      </div>
      <p className="text-xs text-[var(--muted)]">{L.saveQueueHelp}</p>
    </form>
  );
}

function LogCard({ st }: { st: AutoStatus }) {
  const log = [...(st.log ?? [])].reverse().slice(0, 10);
  const canSave = useCanSave();
  const days = usePoll(api.logDays, 60000);
  const [day, setDay] = useState<string | null>(null);
  const list = days.data?.days ?? [];
  const chosen = day && list.includes(day) ? day : list[0] ?? null;
  return (
    <Card>
      <Card.Header><Card.Title>{A.log}</Card.Title></Card.Header>
      <Card.Content>
        {log.length === 0 ? <p className="text-sm text-[var(--muted)]">{A.logEmpty}</p> : (
          <ul className="flex flex-col gap-1" data-testid="booth-auto-log">
            {log.map((p) => (
              <li key={p.at + p.path} className="flex flex-wrap gap-x-3 text-sm">
                <span className="w-16 shrink-0 tabular-nums text-[var(--muted)]">{clock(p.at).slice(0, 5)}</span>
                <span className="min-w-0 flex-1 basis-48 break-words">{p.advertiser ? `${p.advertiser} · ` : ""}{p.name}</span>
                {p.kind ? <Chip size="sm">{A.kinds[p.kind]}</Chip> : null}
                {p.result ? <Chip size="sm" color="warning">{A.results[p.result]}</Chip> : null}
              </li>
            ))}
          </ul>
        )}
        {!canSave ? null : <div className="mt-4 flex flex-col gap-2 border-t border-[var(--border)] pt-4">
          <p className="text-xs text-[var(--muted)]">{A.downloadHelp}</p>
          {list.length === 0 ? <p className="text-xs text-[var(--muted)]">{A.noDays}</p> : (
            <div className="flex flex-wrap items-end gap-2">
              <Select selectedKey={chosen} onSelectionChange={(k) => k !== null && setDay(String(k))} className="flex w-44 flex-col gap-1.5">
                <Label className="text-xs">{A.day}</Label>
                <Select.Trigger><Select.Value /><Select.Indicator /></Select.Trigger>
                <Select.Popover>
                  <ListBox>{list.map((d) => <ListBox.Item key={d} id={d} textValue={d}>{d}</ListBox.Item>)}</ListBox>
                </Select.Popover>
              </Select>
              <Button variant="secondary" isDisabled={!chosen} onPress={() => { if (chosen) window.location.href = logUrl(chosen); }} data-testid="booth-auto-download">
                <Download size={14} aria-hidden />{A.download}
              </Button>
            </div>
          )}
        </div>}
      </Card.Content>
    </Card>
  );
}
