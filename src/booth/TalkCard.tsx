import { useEffect, useRef, useState } from "react";
import { Button, Card, ProgressBar } from "@heroui/react";
import { Mic, MicOff } from "lucide-react";
import { boothRemote } from "../i18n/es/boothRemote";
import { api, meterShare } from "./api";
import { fmt, usePoll } from "./common";
import { Talk, type TalkEnd } from "./talk";

const T = boothRemote.talk;

/** The phone's (or the cloud booth browser's) microphone over the air. It closes when the screen goes away: a voice
 * nobody remembers must not stay open. */
export function TalkCard({ onAir }: { onAir: boolean }) {
  const [talk, setTalk] = useState<Talk | null>(null);
  const [busy, setBusy] = useState(false);
  const [why, setWhy] = useState<TalkEnd | null>(null);
  const live = useRef<Talk | null>(null);
  const status = usePoll(api.talk, 250);
  const st = status.data;

  const close = () => {
    const t = live.current;
    live.current = null;
    setTalk(null);
    window.cabinaApp?.keepAwake(false);
    void t?.stop().then(status.reload);
  };
  const open = async () => {
    setBusy(true);
    setWhy(null);
    const t = new Talk((end) => { live.current = null; setTalk(null); setWhy(end); window.cabinaApp?.keepAwake(false); });
    live.current = t;
    const failed = await t.start();
    setBusy(false);
    if (failed) {
      live.current = null;
      setWhy(failed);
    } else if (live.current === t) {
      setTalk(t);
      window.cabinaApp?.keepAwake(true);
    }
  };
  useEffect(() => {
    const hidden = () => { if (document.hidden && live.current?.open) { close(); setWhy("ended"); } };
    document.addEventListener("visibilitychange", hidden);
    return () => {
      document.removeEventListener("visibilitychange", hidden);
      if (live.current) close();
    };
    // Only when the page comes and goes.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  if (!navigator.mediaDevices?.getUserMedia) return null;
  const other = st?.on && !talk ? st.who : "";
  return (
    <Card data-testid="booth-talk">
      <Card.Content className="flex flex-col gap-3">
        <Button
          variant={talk ? "danger" : "secondary"}
          isPending={busy}
          isDisabled={!!other}
          aria-pressed={!!talk}
          onPress={() => (talk ? close() : void open())}
          className="h-auto min-h-16 w-full gap-3 rounded-2xl text-lg font-black"
          data-testid="booth-talk-toggle"
        >
          {talk ? <MicOff size={22} aria-hidden /> : <Mic size={22} aria-hidden />}{talk ? T.stop : T.start}
        </Button>
        {talk ? (
          <div className="flex flex-col gap-2">
            {onAir ? <p className="text-center text-sm font-semibold" role="status">{T.on}</p> : null}
            <ProgressBar aria-label={T.title} value={meterShare(st?.peak ?? -100) * 100} className="w-full">
              <ProgressBar.Track><ProgressBar.Fill /></ProgressBar.Track>
            </ProgressBar>
          </div>
        ) : <p className="text-center text-xs text-[var(--muted)]">{other ? fmt(T.other, { who: other }) : T.help}</p>}
        {talk && !onAir ? <p className="text-center text-sm text-[var(--warning)]">{T.offAir}</p> : null}
        {why ? <p role="alert" className="text-center text-sm text-[var(--warning)]">{T[why]}</p> : null}
      </Card.Content>
    </Card>
  );
}
