import { useEffect, useRef, useState } from "react";
import { Button, toast } from "@heroui/react";
import { Film, ImagePlus, Trash2 } from "lucide-react";
import { AgentError, type AgentClient } from "../core/agent/api";
import { isSlateVideo, slateFileKind, slateTakes } from "../core/agent/form";
import { videosApi } from "../core/agent/videos";
import { fitPicture, PICTURE_BYTES } from "../core/pictures";
import { fmt, t } from "../i18n/es";
import { videoProblem } from "./VideoPicker";

const PICTURE = { maxBytes: PICTURE_BYTES, maxWidth: 1920, maxHeight: 1080, types: ["image/png", "image/jpeg"] };
/** What a waiting screen plays of a video. */
const CLIP_SEC = 60;
const MAX_VIDEO_BYTES = 40 << 20;

/** Reads a file as plain base64 (the agent takes pictures inside JSON). */
function toBase64(file: Blob): Promise<string> {
  return new Promise((resolve, reject) => {
    const reader = new FileReader();
    reader.onerror = () => reject(reader.error);
    reader.onload = () => resolve(String(reader.result).replace(/^data:[^;]*;base64,/, ""));
    reader.readAsDataURL(file);
  });
}

/** A video that the waiting screen does not take as it is, converted first: any format, any weight, its beginning. */
async function convertClip(client: AgentClient, file: File, tell: (text: string) => void): Promise<string> {
  const api = videosApi(client);
  const { maxBytes } = await api.list();
  if (file.size > maxBytes) throw new AgentError(413, "too big", null);
  const sent = await api.upload(file, { quality: "normal", maxSec: CLIP_SEC, onProgress: (n) => tell(fmt(t.videos.uploading, { n })) });
  tell(t.videos.convertingStart);
  const made = await api.ready(sent.id, (n) => tell(n ? fmt(t.videos.converting, { n }) : t.videos.convertingStart));
  if (made?.state === "ready") return api.toSlate(made.id);
  if (made) void api.remove(made.id).catch(() => undefined);
  throw new AgentError(422, "not converted", t.videos.why[made?.why ?? ""] ?? null);
}

interface Props {
  client: AgentClient;
  /** Id of the chosen picture or video; empty means the generated card. */
  value: string;
  onChange: (id: string) => void;
  isDisabled?: boolean;
}

/** Chooses the picture or video of a waiting screen: shows it (a video by its poster), uploads a new one or goes back
 * to the generated card. */
export function SlatePicture({ client, value, onChange, isDisabled }: Props) {
  const file = useRef<HTMLInputElement>(null);
  const [src, setSrc] = useState<string | null>(null);
  const [busy, setBusy] = useState("");

  useEffect(() => {
    setSrc(null);
    if (!value) return;
    let live = true;
    client.slateImage(value).then((url) => live && setSrc(url), () => live && setSrc(null));
    return () => {
      live = false;
    };
  }, [client, value]);

  const upload = async (picked: File | undefined) => {
    if (!picked) return;
    const kind = slateFileKind(picked);
    if (!kind) {
      toast.danger(t.slate.notImage);
      return;
    }
    setBusy(kind === "video" ? t.slate.uploadingVideo : t.slate.uploading);
    try {
      let id: string;
      if (kind === "video" && !slateTakes(picked, MAX_VIDEO_BYTES)) {
        id = await convertClip(client, picked, setBusy);
      } else {
        const ready = kind === "video" ? picked : await fitPicture(picked, PICTURE);
        if (!ready) {
          toast.danger(t.slate.notImage);
          return;
        }
        id = await client.slateUpload(await toBase64(ready));
      }
      const old = value;
      onChange(id);
      // A picture nobody uses any more is dropped; the agent refuses while a service or the default still has it.
      if (old && old !== id) void client.slateDeleteImage(old).catch(() => undefined);
      toast.success(t.slate.uploaded);
    } catch (e) {
      const refused = e instanceof AgentError && [413, 415, 507].includes(e.status);
      toast.danger(refused ? videoProblem(e, 8 * 2 ** 30) : (e instanceof AgentError && e.detail) || t.slate.uploadFailed);
    } finally {
      setBusy("");
    }
  };

  return (
    <div className="flex flex-col gap-2">
      <div className="flex flex-wrap items-center gap-3">
        <div className="relative grid h-[72px] w-32 shrink-0 place-items-center overflow-hidden rounded-lg border border-[var(--border)] bg-[var(--surface-secondary)] text-center text-xs text-[var(--muted)]">
          {value && src ? <img src={src} alt={t.slate.preview} className="size-full object-contain" /> : value ? "…" : t.slate.card}
          {value && isSlateVideo(value) ? (
            <span className="absolute bottom-1 left-1 flex items-center gap-1 rounded bg-black/70 px-1 py-0.5 text-[10px] text-white" data-testid="slate-video-badge">
              <Film size={10} aria-hidden />
              {t.slate.video}
            </span>
          ) : null}
        </div>
        <div className="flex flex-wrap gap-2">
          <Button size="sm" variant="secondary" onPress={() => file.current?.click()} isPending={!!busy} isDisabled={isDisabled}>
            <ImagePlus size={14} aria-hidden />
            {busy || t.slate.choose}
          </Button>
          {value ? (
            <Button size="sm" variant="ghost" onPress={() => onChange("")} isDisabled={isDisabled || !!busy}>
              <Trash2 size={14} aria-hidden />
              {t.slate.remove}
            </Button>
          ) : null}
        </div>
        {/* native: hidden file picker opened from a HeroUI Button; HeroUI has no file trigger */}
        <input
          ref={file}
          type="file"
          accept="image/png,image/jpeg,image/webp,video/*,.ts,.mts,.m2ts,.mp4,.mov,.mkv,.avi,.wmv"
          hidden
          data-testid="slate-file"
          onChange={(event) => {
            void upload(event.target.files?.[0]);
            event.target.value = "";
          }}
        />
      </div>
      <p className="text-xs text-[var(--muted)]">{t.slate.pictureHelp}</p>
    </div>
  );
}
