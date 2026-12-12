import { useEffect, useRef, useState } from "react";
import { Button, toast } from "@heroui/react";
import { ImagePlus, Trash2 } from "lucide-react";
import { AgentError, type AgentClient } from "../core/agent/api";
import { t } from "../i18n/es";

const MAX_BYTES = 2 << 20;

/** Reads a file as plain base64 (the agent takes pictures inside JSON). */
function toBase64(file: File): Promise<string> {
  return new Promise((resolve, reject) => {
    const reader = new FileReader();
    reader.onerror = () => reject(reader.error);
    reader.onload = () => resolve(String(reader.result).replace(/^data:[^;]*;base64,/, ""));
    reader.readAsDataURL(file);
  });
}

interface Props {
  client: AgentClient;
  /** Id of the chosen picture; empty means the generated card. */
  value: string;
  onChange: (id: string) => void;
  isDisabled?: boolean;
}

/** Chooses the picture of a waiting screen: shows it, uploads a new one or goes back to the generated card. */
export function SlatePicture({ client, value, onChange, isDisabled }: Props) {
  const file = useRef<HTMLInputElement>(null);
  const [src, setSrc] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);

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
    if (!/^image\/(png|jpeg)$/.test(picked.type)) {
      toast.danger(t.slate.notImage);
      return;
    }
    if (picked.size > MAX_BYTES) {
      toast.danger(t.slate.tooBig);
      return;
    }
    setBusy(true);
    try {
      const id = await client.slateUpload(await toBase64(picked));
      const old = value;
      onChange(id);
      // A picture nobody uses any more is dropped; the agent refuses while a service or the default still has it.
      if (old && old !== id) void client.slateDeleteImage(old).catch(() => undefined);
      toast.success(t.slate.uploaded);
    } catch (e) {
      toast.danger((e instanceof AgentError && e.detail) || t.slate.uploadFailed);
    } finally {
      setBusy(false);
    }
  };

  return (
    <div className="flex flex-col gap-2">
      <div className="flex flex-wrap items-center gap-3">
        <div className="grid h-[72px] w-32 shrink-0 place-items-center overflow-hidden rounded-lg border border-[var(--border)] bg-[var(--surface-secondary)] text-center text-xs text-[var(--muted)]">
          {value && src ? <img src={src} alt={t.slate.preview} className="size-full object-contain" /> : value ? "…" : t.slate.card}
        </div>
        <div className="flex flex-wrap gap-2">
          <Button size="sm" variant="secondary" onPress={() => file.current?.click()} isPending={busy} isDisabled={isDisabled}>
            <ImagePlus size={14} aria-hidden />
            {busy ? t.slate.uploading : t.slate.choose}
          </Button>
          {value ? (
            <Button size="sm" variant="ghost" onPress={() => onChange("")} isDisabled={isDisabled || busy}>
              <Trash2 size={14} aria-hidden />
              {t.slate.remove}
            </Button>
          ) : null}
        </div>
        <input
          ref={file}
          type="file"
          accept="image/png,image/jpeg"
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
