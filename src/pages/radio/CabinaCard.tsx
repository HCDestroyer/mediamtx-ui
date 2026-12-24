import { useCallback, useRef, useState } from "react";
import { Button, Card, toast } from "@heroui/react";
import { MonitorDown, Trash2, Upload } from "lucide-react";
import type { RadioApi } from "../../core/agent/radio";
import { fmt } from "../../i18n/es";
import { R, errorText, readBase64, useLoad } from "./common";

const C = R.cabina;
const MAX = 64 << 20;

/** The booth program's installer this server offers to its booths. Only administrators see the card. */
export function CabinaCard({ api }: { api: RadioApi }) {
  const { data, reload } = useLoad(useCallback(() => api.cabina(), [api]));
  const file = useRef<HTMLInputElement>(null);
  const [busy, setBusy] = useState("");
  if (!data) return null;
  const run = async (what: string, work: () => Promise<string>) => {
    setBusy(what);
    try {
      toast.success(await work());
      reload();
    } catch (e) {
      const why = errorText(e);
      toast.danger(R.failed, { description: /not a Nodo Radio Cabina installer/.test(why) ? C.notInstaller : why });
    } finally {
      setBusy("");
    }
  };
  const upload = (f: File) => {
    if (f.size > MAX) return void toast.danger(C.tooBig);
    return void run("upload", async () => fmt(C.done, { version: (await api.setCabina(await readBase64(f))).version ?? "" }));
  };
  return (
    <Card className="max-w-2xl" data-testid="radio-cabina">
      <Card.Header>
        <Card.Title>{C.title}</Card.Title>
        <Card.Description>{C.help}</Card.Description>
      </Card.Header>
      <Card.Content className="flex flex-col gap-3">
        {data.version ? (
          <div className="flex flex-wrap items-center gap-x-2 gap-y-1 rounded-xl border border-[var(--border)] px-3 py-2">
            <MonitorDown size={16} aria-hidden className="shrink-0 text-[var(--muted)]" />
            <span className="min-w-0 flex-1 basis-40 text-sm">
              {fmt(C.version, { version: data.version })}
              <span className="block text-xs text-[var(--muted)]">
                {fmt(C.detail, {
                  size: ((data.size ?? 0) / (1 << 20)).toLocaleString("es", { maximumFractionDigits: 1 }),
                  when: new Date((data.uploaded ?? 0) * 1000).toLocaleString("es", { dateStyle: "short", timeStyle: "short" }),
                })}
              </span>
            </span>
            <Button size="sm" variant="ghost" isIconOnly aria-label={C.remove} isPending={busy === "remove"} isDisabled={busy !== ""}
              onPress={() => void run("remove", async () => { await api.removeCabina(); return C.removed; })}><Trash2 size={16} aria-hidden /></Button>
          </div>
        ) : <p className="text-sm text-[var(--muted)]">{C.none}</p>}
        {/* native: hidden file picker opened from a HeroUI Button; HeroUI has no file trigger */}
        <input ref={file} type="file" accept=".exe" className="hidden" data-testid="radio-cabina-file"
          onChange={(e) => { const f = e.target.files?.[0]; e.target.value = ""; if (f) upload(f); }} />
        <Button variant="secondary" className="self-start" isPending={busy === "upload"} isDisabled={busy !== ""} onPress={() => file.current?.click()}>
          <Upload size={16} aria-hidden /> {busy === "upload" ? C.uploading : C.upload}
        </Button>
      </Card.Content>
    </Card>
  );
}
