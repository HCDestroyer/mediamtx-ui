import { useContext, useEffect, useState } from "react";
import { Button, Card, Chip, Input, Label, TextField, toast } from "@heroui/react";
import { Pencil, Plus, Trash2 } from "lucide-react";
import { api, type BoothState, type Output, type Settings } from "./api";
import { B, errorText, GoTo, outputState } from "./common";
import { OutputForm } from "./OutputForm";
import { PageTabs, usePageTab } from "./PageTabs";
import { boothAuto } from "../i18n/es/boothAuto";

const F = B.outputs;
const T = boothAuto.tabs.outputs;

type Props = { state: BoothState; settings: Settings; onSaved: () => void };

function nextId(outputs: Output[]): string {
  for (let i = 1; ; i++) if (!outputs.some((o) => o.id === `out${i}`)) return `out${i}`;
}

/** The station's name for the servers, and the outputs: one server and quality each. */
export function OutputsPage({ state, settings, onSaved }: Props) {
  const [tab, setTab] = usePageTab<keyof typeof T>("outputs");
  const fresh = (): Output => ({ id: nextId(settings.outputs), url: "", codec: "aac", kbps: 128 });
  // From «Al aire», with nothing to send to, it opens on the form.
  const opened = tab as string === "add";
  const [editing, setEditing] = useState<Output | null>(() => (opened ? fresh() : null));
  useEffect(() => { if (opened) setTab("outputs"); }, [opened, setTab]);
  const go = useContext(GoTo);
  const [station, setStation] = useState(settings.station);
  useEffect(() => setStation(settings.station), [settings.station]);
  const save = async (next: Settings, done?: () => void) => {
    try {
      await api.save(next);
      toast.success(B.saved);
      onSaved();
      done?.();
    } catch (e) {
      toast.danger(B.failed, { description: errorText(e) });
    }
  };
  const put = (o: Output) => {
    const has = settings.outputs.some((x) => x.id === o.id);
    const outputs = has ? settings.outputs.map((x) => (x.id === o.id ? o : x)) : [...settings.outputs, o];
    void save({ ...settings, outputs }, () => setEditing(null));
  };
  const stationChanged = JSON.stringify(station) !== JSON.stringify(settings.station);
  return (
    <div className="flex flex-col gap-4">
      <header className="flex flex-wrap items-end justify-between gap-3">
        <div>
          <h1 className="text-2xl font-black">{F.title}</h1>
          <p className="text-sm text-[var(--muted)]">{F.help}</p>
        </div>
        {!editing ? (
          <Button variant="primary" onPress={() => setEditing(fresh())} data-testid="booth-output-add">
            <Plus size={16} aria-hidden />{F.add}
          </Button>
        ) : null}
      </header>
      {editing ? <OutputForm initial={editing} onSave={put} onCancel={() => setEditing(null)} /> : <PageTabs page="outputs" label={F.title} tab={tab} onTab={setTab} tabs={[
        { id: "outputs", label: T.outputs, content: (
          <Card>
            <Card.Content className="flex flex-col gap-2">
              {!settings.outputs.length ? <p className="text-sm text-[var(--muted)]">{F.none}</p> : !state.onAir && settings.outputs.some((o) => !o.disabled) ? (
                <div className="flex flex-wrap items-center gap-x-3 gap-y-2">
                  <p className="min-w-0 flex-1 basis-48 text-sm">{F.next}</p>
                  <Button size="sm" variant="primary" onPress={() => go("onAir")} data-testid="booth-output-go">{F.goOnAir}</Button>
                </div>
              ) : null}
              {settings.outputs.map((o) => {
                const live = state.status.outputs?.find((x) => x.id === o.id);
                const st = live ? outputState(live, !!o.disabled) : null;
                return (
                  <div key={o.id} className="flex flex-wrap items-center gap-x-3 gap-y-2 rounded-xl border border-[var(--border)] px-3 py-2">
                    <span className="min-w-0 flex-1 basis-56">
                      <span className="block break-words font-semibold">{o.name || o.id}</span>
                      <span className="block break-all text-xs text-[var(--muted)]">{live?.target ?? ""} · {o.codec.toUpperCase()} {o.kbps} k{o.mono ? " mono" : ""}</span>
                    </span>
                    {st ? <Chip size="sm" variant="soft" color={st.tone}>{st.label}</Chip> : null}
                    <Button size="sm" variant="ghost" onPress={() => setEditing(o)}><Pencil size={14} aria-hidden />{F.edit}</Button>
                    <Button size="sm" variant="danger-soft" onPress={() => void save({ ...settings, outputs: settings.outputs.filter((x) => x.id !== o.id) })}>
                      <Trash2 size={14} aria-hidden />{F.remove}
                    </Button>
                  </div>
                );
              })}
            </Card.Content>
          </Card>
        ) },
        { id: "station", label: T.station, content: (
          <Card>
            <Card.Header><Card.Title>{F.station}</Card.Title></Card.Header>
            <Card.Content>
              <form className="grid gap-3 sm:grid-cols-2" onSubmit={(e) => { e.preventDefault(); void save({ ...settings, station }); }}>
                <TextField value={station.name ?? ""} onChange={(v) => setStation({ ...station, name: v })}>
                  <Label>{F.stationName}</Label>
                  <Input />
                </TextField>
                <TextField value={station.genre ?? ""} onChange={(v) => setStation({ ...station, genre: v })}>
                  <Label>{F.genre}</Label>
                  <Input />
                </TextField>
                <TextField value={station.description ?? ""} onChange={(v) => setStation({ ...station, description: v })} className="sm:col-span-2">
                  <Label>{F.description}</Label>
                  <Input />
                </TextField>
                <div className="flex justify-end sm:col-span-2">
                  <Button type="submit" variant="secondary" isDisabled={!stationChanged}>{B.save}</Button>
                </div>
              </form>
            </Card.Content>
          </Card>
        ) },
      ]} />}
    </div>
  );
}
