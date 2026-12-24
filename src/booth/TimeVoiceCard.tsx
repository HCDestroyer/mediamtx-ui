import { useState } from "react";
import { Card, ToggleButton, toast } from "@heroui/react";
import { api, type TimeVoice, type VoiceName } from "./api";
import { B, errorText, usePoll } from "./common";
import { Choice } from "../components/Choice";
import { boothAuto } from "../i18n/es/boothAuto";

const V = boothAuto.timeVoice;

/** Who says the time, when there is more than one voice. Saved at once. */
export function TimeVoiceCard() {
  const saved = usePoll(api.timeVoice, 0);
  const [chosen, setChosen] = useState<TimeVoice | null>(null);
  const v = chosen ?? saved.data;
  if (!v?.voices || v.voices.length < 2) return null;
  const set = async (voice: VoiceName) => {
    if (voice === v.voice) return;
    setChosen({ ...v, voice });
    try {
      setChosen(await api.saveTimeVoice(voice));
      toast.success(V.saved);
    } catch (e) {
      setChosen(null);
      saved.reload();
      toast.danger(B.failed, { description: errorText(e) });
    }
  };
  return (
    <Card data-testid="booth-time-voice">
      <Card.Header><Card.Title>{V.title}</Card.Title></Card.Header>
      <Card.Content className="flex flex-col gap-3">
        <p className="text-sm text-[var(--muted)]">{V.help}</p>
        <Choice value={v.voice} onChange={(x: VoiceName) => void set(x)} aria-label={V.title} className="flex flex-wrap gap-2">
          {v.voices.map((x) => <ToggleButton key={x} id={x} data-testid={`booth-time-voice-${x}`}>{V.voices[x]}</ToggleButton>)}
        </Choice>
      </Card.Content>
    </Card>
  );
}
