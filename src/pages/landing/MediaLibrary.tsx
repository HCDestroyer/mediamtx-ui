import { useCallback, useRef, useState } from "react";
import { Button, Card, Chip, toast, useOverlayState } from "@heroui/react";
import { Copy, ImagePlus, Trash2 } from "lucide-react";
import { fileSize, type LandingApi, type MediaItem } from "../../core/agent/landing";
import { fitPicture } from "../../core/pictures";
import { RowMenu } from "../../components/RowMenu";
import { LoadingView } from "../../components/StateViews";
import { copyText } from "../../core/clipboard";
import { fmt } from "../../i18n/es";
import { Confirm, SITE_PICTURE, T, errorText, useLoad } from "./common";

const M = T.media;

/** The images the site can use: upload, copy the name, delete. */
export function MediaLibrary({ api, logo, onChanged }: { api: LandingApi; logo?: string; onChanged?: () => void }) {
  const { data, reload } = useLoad(useCallback(() => api.media(), [api]));
  const [busy, setBusy] = useState(false);
  const [target, setTarget] = useState<MediaItem | null>(null);
  const del = useOverlayState();
  const file = useRef<HTMLInputElement>(null);
  const upload = async (files: FileList | null) => {
    const list = [...(files ?? [])];
    if (!list.length) return;
    setBusy(true);
    let done = 0;
    try {
      for (const f of list) {
        const ready = await fitPicture(f, SITE_PICTURE);
        if (!ready) {
          toast.danger(M.tooBig, { description: f.name });
          continue;
        }
        await api.uploadMedia(ready);
        done += 1;
      }
      if (done) toast.success(M.uploaded);
    } catch (e) {
      toast.danger(T.failed, { description: errorText(e) });
    } finally {
      setBusy(false);
      reload();
    }
  };
  const remove = async () => {
    if (!target) return;
    try {
      await api.removeMedia(target.name);
      toast.success(M.removed);
      reload();
      onChanged?.(); // deleting the logo's image clears the logo
    } catch (e) {
      toast.danger(T.failed, { description: errorText(e) });
    }
  };
  return (
    <Card>
      <Card.Header>
        <Card.Title>{M.title}</Card.Title>
        <Card.Description>{M.help}</Card.Description>
      </Card.Header>
      <Card.Content className="flex min-w-0 flex-col gap-3">
        <div>
          {/* native: hidden file picker opened from a HeroUI Button; HeroUI has no file trigger */}
          <input ref={file} type="file" multiple accept="image/png,image/jpeg,image/webp,image/svg+xml" className="hidden"
            onChange={(e) => { void upload(e.target.files); e.target.value = ""; }} data-testid="landing-media-file" />
          <Button variant="secondary" isPending={busy} onPress={() => file.current?.click()}><ImagePlus size={16} aria-hidden /> {M.upload}</Button>
        </div>
        {!data ? <LoadingView label={T.loading} rows={1} /> : null}
        {data && data.length === 0 ? <p className="text-sm text-[var(--muted)]">{M.empty}</p> : null}
        {data && data.length > 0 ? (
          <ul className="grid min-w-0 grid-cols-[repeat(auto-fill,minmax(9.5rem,1fr))] gap-3" data-testid="landing-media">
            {data.map((m) => (
              <li key={m.name} className="flex min-w-0 flex-col overflow-hidden rounded-xl border border-[var(--border)]">
                <span className="flex h-24 items-center justify-center overflow-hidden bg-[repeating-conic-gradient(var(--surface-secondary)_0_25%,transparent_0_50%)] bg-[length:16px_16px] p-2">
                  <img src={api.mediaUrl(m)} alt="" loading="lazy" className="max-h-full max-w-full object-contain" />
                </span>
                <div className="flex min-w-0 items-start gap-1 p-2">
                  <div className="flex min-w-0 flex-1 flex-col">
                    <span className="break-all text-xs font-medium">{m.name}</span>
                    <span className="text-[11px] text-[var(--muted)]">{fileSize(m.size)}</span>
                    {logo === m.name ? <Chip size="sm" variant="soft" color="accent" className="mt-1 w-fit">{M.inUse}</Chip> : null}
                  </div>
                  <RowMenu label={fmt(M.menu, { name: m.name })} actions={[
                    { id: "copy", label: M.copy, icon: Copy, onAction: () => void copyText(m.name).then((ok) => (ok ? toast.success(M.copied) : toast.danger(T.failed))) },
                    { id: "remove", label: M.remove, icon: Trash2, danger: true, onAction: () => { setTarget(m); del.open(); } },
                  ]} />
                </div>
              </li>
            ))}
          </ul>
        ) : null}
      </Card.Content>
      <Confirm state={del} danger title={fmt(M.removeTitle, { name: target?.name ?? "" })} body={M.removeText} action={M.remove} onConfirm={() => void remove()} />
    </Card>
  );
}
