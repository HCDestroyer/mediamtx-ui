import { useState, type FormEvent } from "react";
import { Button, Card, Chip, toast, useOverlayState } from "@heroui/react";
import { Podcast, Square, Trash2, Unplug, UserPlus, UserRound, X as Close } from "lucide-react";
import { ResponsiveOverlay } from "../../components/ResponsiveOverlay";
import { RowMenu } from "../../components/RowMenu";
import { platformOf, type RestreamApi, type RestreamDestination, type RestreamForeign } from "../../core/agent/restream";
import { fmt } from "../../i18n/es";
import { Confirm, Field } from "../radio/common";
import { PlatformTile, X, sayError } from "./common";

const S = X.lending;

/** Who else may send to a destination. Each change is saved at once: taking somebody out also cuts what they were sending. */
export function LendOverlay({ api, destination, onClose, onSaved }: { api: RestreamApi; destination: RestreamDestination; onClose: () => void; onSaved: () => void }) {
  const state = useOverlayState({ isOpen: true, onOpenChange: (open) => { if (!open) onClose(); } });
  const [people, setPeople] = useState(destination.shared ?? []);
  const [name, setName] = useState("");
  const [busy, setBusy] = useState(false);
  const save = async (next: string[], said: string) => {
    setBusy(true);
    try {
      setPeople((await api.lendDestination(destination.id, next)).shared ?? []);
      setName("");
      toast.success(said);
      onSaved();
    } catch (e) {
      sayError(e);
    } finally {
      setBusy(false);
    }
  };
  const add = (e: FormEvent) => {
    e.preventDefault();
    const who = name.trim();
    if (who && !busy) void save([...people, who], fmt(S.added, { user: who }));
  };
  return (
    <ResponsiveOverlay state={state} title={fmt(S.title, { name: destination.name })} footer={null} cancel={X.back}>
      <div className="flex flex-col gap-5" data-testid="restream-lend-form">
        <p className="text-sm text-[var(--muted)]">{S.help}</p>
        <form onSubmit={add} className="flex flex-col gap-3 sm:flex-row sm:items-end">
          <div className="min-w-0 flex-1"><Field label={S.user} value={name} onChange={setName} testId="restream-lend-user" /></div>
          <Button type="submit" variant="primary" isDisabled={!name.trim()} isPending={busy} data-testid="restream-lend-add"><UserPlus size={16} aria-hidden /> {S.add}</Button>
        </form>
        {people.length ? (
          <ul className="flex flex-col gap-2" data-testid="restream-lend-list">
            {people.map((p) => (
              <li key={p} className="flex items-center gap-3 rounded-2xl border border-[var(--border)] py-1.5 pl-4 pr-1.5">
                <UserRound size={16} aria-hidden className="shrink-0 text-[var(--muted)]" />
                <span className="min-w-0 flex-1 break-words text-sm font-medium">{p}</span>
                <Button size="sm" variant="ghost" isDisabled={busy} aria-label={`${S.takeBack} ${p}`} onPress={() => void save(people.filter((x) => x !== p), fmt(S.takenBack, { user: p }))}><Close size={15} aria-hidden /> {S.takeBack}</Button>
              </li>
            ))}
          </ul>
        ) : <p className="text-sm">{S.nobody}</p>}
      </div>
    </ResponsiveOverlay>
  );
}

/** For an administrator: what other people have here, to stop it or take it away. It says nothing of how it is connected. */
export function ForeignCard({ api, list, reload }: { api: RestreamApi; list: RestreamForeign[]; reload: () => void }) {
  const ask = useOverlayState();
  const [target, setTarget] = useState<RestreamForeign | null>(null);
  const act = async (run: () => Promise<unknown>, said: string) => {
    try {
      await run();
      toast.success(said);
      reload();
    } catch (e) {
      sayError(e);
    }
  };
  const remove = (f: RestreamForeign) => (f.kind === "account" ? api.removeAccount(f.id) : f.kind === "destination" ? api.removeDestination(f.id) : api.removeBroadcast(f.id));
  if (!list.length) return null;
  return (
    <Card data-testid="restream-foreign">
      <Card.Header><Card.Title>{S.others}</Card.Title></Card.Header>
      <Card.Content className="flex flex-col gap-4">
        <p className="max-w-3xl text-sm text-[var(--muted)]">{S.othersHelp}</p>
        <ul className="grid grid-cols-1 gap-3 sm:grid-cols-2 xl:grid-cols-3">
          {list.map((f) => (
            <li key={f.kind + f.id} className="flex items-center gap-3 rounded-2xl border border-[var(--border)] px-4 py-3">
              {f.platform ? <PlatformTile platform={f.platform} /> : <span aria-hidden className="grid size-8 shrink-0 place-items-center rounded-lg bg-[var(--surface-secondary)]"><Podcast size={16} /></span>}
              <div className="min-w-0 flex-1">
                <p className="break-words text-sm font-medium">{f.name}</p>
                <p className="break-words text-xs text-[var(--muted)]">{fmt(S.kinds[f.kind], { platform: platformOf(f.platform ?? "").label })} · {fmt(S.of, { user: f.owner })}</p>
              </div>
              {f.on ? <Chip size="sm" variant="soft" color="success">{X.states.live}</Chip> : null}
              <RowMenu label={`${X.more}: ${f.name}`} actions={[
                f.on && { id: "stop", label: X.live.stop, icon: Square, onAction: () => void act(() => api.stop(f.id), X.live.stopped) },
                { id: "remove", label: f.kind === "account" ? X.destinations.disconnect : X.remove, icon: f.kind === "account" ? Unplug : Trash2, danger: true, onAction: () => { setTarget(f); ask.open(); } },
              ]} />
            </li>
          ))}
        </ul>
      </Card.Content>
      <Confirm state={ask} title={fmt(target?.kind === "account" ? X.destinations.disconnectTitle : X.live.removeTitle, { name: target?.name ?? "" })}
        body={fmt(S.removeBody[target?.kind ?? "account"], { user: target?.owner ?? "" })} action={target?.kind === "account" ? X.destinations.disconnect : X.remove}
        onConfirm={() => { if (target) void act(() => remove(target), S.removed); }} />
    </Card>
  );
}
