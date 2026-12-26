import { useState } from "react";
import { Label, ToggleButton, useOverlayState } from "@heroui/react";
import { Choice } from "../../components/Choice";
import { QrImage } from "../../components/QrImage";
import { ResponsiveOverlay } from "../../components/ResponsiveOverlay";
import { rtmpServer, senderUrl, type Reception, type Via } from "../../core/agent/bonded";
import { fmt, t } from "../../i18n/es";
import { CopyRow, Field } from "../radio/common";
import { X } from "./common";

const G = t.bonded.guide;

type Program = keyof typeof G.programs;
const PROGRAMS: Record<Via, readonly Program[]> = {
  srtla: ["enlace", "phone"],
  srt: ["obs", "vmix", "prism", "other"],
  rtmp: ["obs", "vmix", "prism", "camerafi", "other"],
};

/** How to send to a reception: the steps of each program and its data, ready to copy. */
export function ReceiveGuide({ r, host: known, onClose }: { r: Reception; host: string; onClose: () => void }) {
  const { input } = r;
  const { via } = input;
  const state = useOverlayState({ isOpen: true, onOpenChange: (open) => { if (!open) onClose(); } });
  const [host, setHost] = useState(known);
  const [program, setProgram] = useState<Program>(PROGRAMS[via][0]!);
  const at = host.trim() || known;
  const url = senderUrl(input, at);
  const parts = via === "srtla" ? program === "phone" : via === "srt" && (program === "vmix" || program === "other");
  const whole = via === "rtmp" ? program === "other" : program !== "vmix";
  return (
    <ResponsiveOverlay state={state} size="lg" title={fmt(G.title, { name: r.view.service.name })} footer={null} cancel={X.back}>
      <div className="flex flex-col gap-6" data-testid="bonded-guide">
        <div className="flex flex-col gap-1.5">
          <Label>{G.which}</Label>
          <Choice value={program} onChange={setProgram} aria-label={G.which} className="flex-wrap" isDetached>
            {PROGRAMS[via].map((p) => <ToggleButton key={p} id={p} data-testid={`guide-${p}`}>{G.programs[p]}</ToggleButton>)}
          </Choice>
        </div>
        <ol className="flex list-decimal flex-col gap-2 pl-5 text-sm" data-testid="guide-steps">{(G.steps[`${via}-${program}`] ?? []).map((s) => <li key={s}>{s}</li>)}</ol>
        <Field label={G.host} value={host} onChange={setHost} help={G.hostHelp} testId="bonded-host" />
        {via === "rtmp" ? (
          <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
            <CopyRow label={G.server} value={rtmpServer(input, at)} testId="rtmp-server" />
            <CopyRow label={G.key} value={input.streamid} testId="rtmp-key" />
          </div>
        ) : null}
        {whole ? <CopyRow label={G.url} value={url} testId="bonded-url" /> : null}
        {via === "srtla" && program === "phone" ? <div className="self-center"><QrImage text={url} label={G.qr} /></div> : null}
        {parts ? (
          <div className="grid grid-cols-1 gap-3 sm:grid-cols-2" data-testid="guide-parts">
            {via === "srt" ? (
              <>
                <CopyRow label={G.type} value="Caller" />
                <CopyRow label={G.hostname} value={at} />
                <CopyRow label={G.port} value={String(input.port)} />
                <CopyRow label={G.latency} value={String(input.latency)} />
              </>
            ) : null}
            {input.passphrase ? <CopyRow label={G.passphrase} value={input.passphrase} /> : null}
            {input.streamid ? <CopyRow label={G.streamid} value={input.streamid} /> : null}
          </div>
        ) : null}
        <p className="text-xs text-[var(--muted)]">{G.encoding} {G.secret}</p>
      </div>
    </ResponsiveOverlay>
  );
}
