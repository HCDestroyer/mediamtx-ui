import { useState } from "react";
import { Button, Card, ToggleButton, toast } from "@heroui/react";
import { nextInputId, stationBody, withBooth, type BoothPlace } from "../../core/agent/radioConnect";
import type { RadioApi, RadioStationView } from "../../core/agent/radio";
import { Choice } from "../../components/Choice";
import { fmt } from "../../i18n/es";
import { Field, R, errorText } from "./common";

const G = R.guide;
const PLACES: BoothPlace[] = ["over", "under"];

/** A new booth without leaving the connect screen: its name and when it takes the air. Its password is made here. */
export function AddBooth({ api, station, onAdded, onCancel }: {
  api: RadioApi; station: RadioStationView; onAdded: (id: string) => void; onCancel?: () => void;
}) {
  const [name, setName] = useState(() => fmt(R.form.boothInput, { n: nextInputId(station.inputs).replace("cabina", "") }));
  const [place, setPlace] = useState<BoothPlace>("over");
  const [busy, setBusy] = useState(false);
  const save = async () => {
    setBusy(true);
    try {
      const { inputs, booth } = withBooth(station.inputs, name, place);
      await api.saveStation({ ...stationBody(station), inputs });
      toast.success(fmt(G.added, { name: booth.name }));
      onAdded(booth.id);
    } catch (e) {
      toast.danger(R.failed, { description: errorText(e) });
      setBusy(false);
    }
  };
  return (
    <Card data-testid="radio-guide-add-form">
      <Card.Content>
        <form className="flex flex-col gap-4" onSubmit={(e) => { e.preventDefault(); if (name.trim() && !busy) void save(); }}>
          <Field label={G.addName} value={name} onChange={(v) => setName(v.slice(0, 80))} testId="radio-guide-add-name" />
          <div className="flex flex-col gap-2">
            <span className="text-sm font-semibold">{G.addPlace}</span>
            <Choice value={place} onChange={setPlace} aria-label={G.addPlace} className="flex flex-wrap justify-start gap-2">
              {PLACES.map((p) => <ToggleButton key={p} id={p} data-testid={`radio-guide-add-${p}`}>{G.places[p]}</ToggleButton>)}
            </Choice>
            <p className="text-xs text-[var(--muted)]">{G.placeHelp[place]}</p>
          </div>
          <div className="flex flex-wrap justify-end gap-2">
            {onCancel ? <Button variant="ghost" onPress={onCancel}>{G.addCancel}</Button> : null}
            <Button type="submit" variant="primary" isPending={busy} isDisabled={!name.trim()} data-testid="radio-guide-add-save">{G.addSave}</Button>
          </div>
        </form>
      </Card.Content>
    </Card>
  );
}
