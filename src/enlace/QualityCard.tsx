import { useState } from "react";
import { Button, Card, Spinner, ToggleButton, toast } from "@heroui/react";
import { Gauge } from "lucide-react";
import { Choice } from "../components/Choice";
import { SwitchField } from "../components/SwitchField";
import { WANTS, api, outdated, type Settings, type State } from "./api";
import { E, fmt, mbps, planWords, say, wordsFor } from "./common";

const Q = E.quality;

function Measured({ state }: { state: State }) {
  const { settings } = state;
  const list = settings.measured ?? [];
  const used = list.filter((m) => !settings.uses?.[m.id] && m.mbps > 0).map((m) => m.mbps);
  const total = settings.mirror ? Math.min(...used) : used.reduce((a, b) => a + b, 0);
  const most = Math.max(...list.map((m) => m.mbps), 1);
  return (
    <div className="flex flex-col gap-3" data-testid="measured">
      {used.length ? <p className="font-medium">{fmt(settings.mirror ? Q.totalMirror : Q.total, { mbps: mbps(total) })}</p> : null}
      <ul className="flex flex-col gap-2">
        {list.map((m) => (
          <li key={m.id} className="flex flex-col gap-1">
            <span className="flex flex-wrap justify-between gap-x-3 text-sm"><span className="min-w-0 break-words">{m.name}</span><span className="tabular-nums text-[var(--muted)]">{m.mbps > 0 ? mbps(m.mbps) : Q.noAnswer}</span></span>
            <span className="h-1.5 rounded-full bg-[var(--surface-secondary)]" aria-hidden><span className="block h-full rounded-full bg-[var(--accent)]" style={{ width: `${(100 * m.mbps) / most}%` }} /></span>
          </li>
        ))}
      </ul>
      {settings.measuredAt ? <p className="text-xs text-[var(--muted)]">{fmt(Q.when, { when: new Date(settings.measuredAt * 1000).toLocaleString("es", { dateStyle: "medium", timeStyle: "short" }) })}</p> : null}
    </div>
  );
}

/** The stream that suits this computer and its links, and what it is made for. */
export function QualityCard({ state, save, set }: { state: State; save: (s: Partial<Settings>) => Promise<boolean>; set: (s: State) => void }) {
  const { plan, settings, obs, status } = state;
  const [busy, setBusy] = useState(false);
  const want = settings.want ?? "";
  const measured = Boolean(settings.measured?.length);
  const apply = async () => {
    setBusy(true);
    try {
      set(await api.obs("setup"));
      toast.success(Q.applied);
    } catch (e) {
      say(e, settings.port);
    } finally {
      setBusy(false);
    }
  };
  return (
    <Card data-testid="quality">
      <Card.Content className="flex flex-col gap-6">
        <div className="flex flex-col gap-1">
          <h2 className="text-lg font-semibold">{Q.title}</h2>
          <p className="text-xl font-semibold tabular-nums" data-testid="plan">{planWords(plan)}</p>
          <p className="text-sm text-[var(--muted)]">{fmt(plan.encoder.id === "x264" ? Q.by.cpu : Q.by.encoder, { name: plan.encoder.name })} {measured || plan.by !== "links" ? Q.limit[plan.by ?? ""] : Q.unmeasured}</p>
        </div>
        {outdated(state) && !obs.streaming ? (
          <div className="flex flex-wrap items-center gap-3 rounded-2xl bg-[var(--surface-secondary)] p-4" data-testid="outdated">
            <p className="min-w-0 flex-1 basis-48 text-sm">{fmt(Q.outdated, { plan: planWords(settings.using!) })}</p>
            <Button size="sm" variant="primary" isPending={busy} onPress={() => void apply()} data-testid="apply">{Q.apply}</Button>
          </div>
        ) : null}
        <div className="flex flex-col gap-2">
          <p className="text-sm font-medium">{Q.want}</p>
          <Choice value={want || "auto"} onChange={(v) => void save({ want: v === "auto" ? "" : v as Settings["want"] })} aria-label={Q.want} isDetached className="flex flex-wrap justify-start gap-2">
            {WANTS.map((w) => <ToggleButton key={w} id={w || "auto"}>{Q.wants[w]}</ToggleButton>)}
          </Choice>
          <p className="text-sm text-[var(--muted)]">{Q.wantHelp[want]}</p>
        </div>
        <div className="flex flex-col gap-4">
          {measured ? <Measured state={state} /> : null}
          {state.measuring ? <p className="flex items-center gap-3 text-sm" role="status"><Spinner size="sm" /> {Q.measuring}</p> : (
            <>
              <Button variant={measured ? "secondary" : "primary"} className="self-start" isDisabled={!status?.connected || status.source} data-testid="measure"
                onPress={() => void api.measure().then(set, (e: unknown) => say(e, settings.port))}><Gauge size={16} aria-hidden /> {measured ? Q.again : Q.measure}</Button>
              {state.measureError ? <p className="text-sm text-[var(--danger)]">{wordsFor(state.measureError, settings.port)}</p> : null}
              <p className="text-xs text-[var(--muted)]">{status?.connected ? status.source ? E.errors.measureBusy : Q.measureHelp : Q.connectFirst}</p>
            </>
          )}
        </div>
        <SwitchField label={Q.follow} help={Q.followHelp} isSelected={!settings.fixed} onChange={(v) => void save({ fixed: !v })} />
        {state.canHevc ? <SwitchField label={Q.hevc} help={Q.hevcHelp} isSelected={Boolean(settings.hevc)} onChange={(v) => void save({ hevc: v })} /> : null}
      </Card.Content>
    </Card>
  );
}
