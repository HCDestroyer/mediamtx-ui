import { useEffect, useState } from "react";
import { Button, Spinner, type UseOverlayStateReturn } from "@heroui/react";
import { AgentError } from "../core/agent/api";
import type { AgentView } from "../core/agent/types";
import { isMixedContentBlocked } from "../core/http";
import { createDemoStream } from "../core/preview/demoStream";
import { startHls } from "../core/preview/hls";
import { useActiveAgent } from "../hooks/useAgentClient";
import { fmt, t } from "../i18n/es";
import { ResponsiveOverlay } from "./ResponsiveOverlay";

type Phase = "starting" | "playing" | "error";

/** What to tell the person for a refusal from the agent. */
export function previewErrorText(error: unknown): string {
  const text = t.services.preview.errors;
  if (error instanceof AgentError) {
    if (error.status === 409) return text.notRunning;
    if (error.status === 429) return text.busy;
    if (error.status === 501) return text.noFfmpeg;
    if (error.status === 502) return error.detail ?? text.noSignal;
  }
  return text.failed;
}

interface ServicePreviewProps {
  state: UseOverlayStateReturn;
  view?: AgentView;
}

/**
 * Look at a running service: the agent turns it into a small HLS stream while this window is open, and ends it
 * when it closes. Mounted only while open, so every open starts a fresh session.
 */
export function ServicePreview({ state, view }: ServicePreviewProps) {
  return state.isOpen && view ? <PreviewBody key={view.service.id} state={state} view={view} /> : null;
}

function PreviewBody({ state, view }: { state: UseOverlayStateReturn; view: AgentView }) {
  const { client, server } = useActiveAgent();
  const id = view.service.id;
  const [video, setVideo] = useState<HTMLVideoElement | null>(null);
  const [phase, setPhase] = useState<Phase>("starting");
  const [error, setError] = useState<string | null>(null);

  useEffect(() => {
    if (!video || !client) return;
    let cancelled = false;
    let stopPlayer: (() => void) | undefined;
    let started = false;
    const fail = (text: string) => {
      if (cancelled) return;
      setError(text);
      setPhase("error");
    };

    void (async () => {
      try {
        if (server?.demo) {
          const demo = createDemoStream(view.service.name);
          stopPlayer = demo.stop;
          video.srcObject = demo.stream;
          void video.play().catch(() => undefined);
          setPhase("playing");
          return;
        }
        started = true;
        const preview = await client.previewStart(id);
        if (cancelled) return;
        if (isMixedContentBlocked(preview.url)) return fail(t.services.preview.errors.mixed);
        const stop = await startHls({
          video,
          url: preview.url,
          headers: preview.headers,
          onPlaying: () => !cancelled && setPhase("playing"),
          onError: () => fail(t.services.preview.errors.playback),
        });
        if (cancelled) stop();
        else stopPlayer = stop;
      } catch (e) {
        fail(previewErrorText(e));
      }
    })();

    return () => {
      cancelled = true;
      stopPlayer?.();
      video.srcObject = null;
      // Frees the encoder at once instead of waiting for the agent's idle timeout.
      if (started) void client.previewStop(id).catch(() => undefined);
    };
  }, [video, client, server?.demo, id, view.service.name]);

  return (
    <ResponsiveOverlay
      state={state}
      title={fmt(t.services.preview.title, { name: view.service.name })}
      size="lg"
      footer={<Button variant="secondary" onPress={state.close}>{t.services.preview.close}</Button>}
    >
      <div className="flex flex-col gap-2">
        <div className="relative aspect-video w-full overflow-hidden rounded-lg bg-black">
          <video ref={setVideo} className="size-full" controls muted playsInline aria-label={view.service.name} />
          {phase === "starting" && (
            <div className="absolute inset-0 grid place-items-center gap-2 text-sm text-white/80" role="status">
              <span className="flex items-center gap-2"><Spinner size="sm" /> {t.services.preview.starting}</span>
            </div>
          )}
        </div>
        {phase === "error" && error ? <p role="alert" className="text-sm text-[var(--danger)]">{error}</p> : null}
        <p className="text-xs text-[var(--muted)]">{server?.demo ? t.services.preview.demo : t.services.preview.note}</p>
      </div>
    </ResponsiveOverlay>
  );
}
