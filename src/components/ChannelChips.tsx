import { Chip } from "@heroui/react";
import { maskUrlSecrets } from "../core/mask";
import { originOf } from "../core/mediamtx/labels";
import type { Channel } from "../core/mediamtx/types";
import { t } from "../i18n/es";

export function ChannelStatusChip({ live }: Pick<Channel, "live">) {
  return live ? (
    <Chip size="sm" color="success" variant="soft">
      <span className="size-1.5 rounded-full bg-current" aria-hidden />
      {t.channels.statusLive}
    </Chip>
  ) : (
    <Chip size="sm" variant="soft">
      <span className="size-1.5 rounded-full bg-current" aria-hidden />
      {t.channels.statusOffline}
    </Chip>
  );
}

export function DynamicChip({ kind }: Pick<Channel, "kind">) {
  return kind === "dynamic" ? (
    <Chip size="sm" color="accent" variant="soft">
      {t.channels.dynamic}
    </Chip>
  ) : null;
}

/** How the signal comes in: the protocol, and whether the server fetches it or somebody sends it. */
export function OriginText({ channel }: { channel: Channel }) {
  if (!channel.source) return <span className="text-[var(--muted)]">{t.routes.waiting}</span>;
  const { protocol, how } = originOf(channel.source.type);
  const from = how === "pulled" && channel.source.id.includes("://") ? maskUrlSecrets(channel.source.id) : "";
  return (
    <span className="flex min-w-0 flex-col">
      <span>{[protocol, t.routes[how]].filter(Boolean).join(" · ")}</span>
      {from ? <span className="text-xs text-[var(--muted)] [overflow-wrap:anywhere]">{from}</span> : null}
    </span>
  );
}

/** "H264 1080p" style summary of the video track, or an em dash. */
export function videoSummary(channel: Channel): string {
  const video = channel.tracks.find((track) => track.kind === "video");
  if (!video) return "—";
  const height = /×(\d+)/.exec(video.detail)?.[1];
  return height ? `${video.codec} ${height}p` : video.codec;
}
