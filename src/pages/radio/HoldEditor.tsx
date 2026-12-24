import { useRef, useState } from "react";
import { Button, toast } from "@heroui/react";
import { ArrowDown, ArrowUp, Music, Trash2, Upload } from "lucide-react";
import { addsUp, type RadioApi, type RadioHoldFile, type RadioStation } from "../../core/agent/radio";
import { SwitchField } from "../../components/SwitchField";
import { fmt } from "../../i18n/es";
import { Field, R, errorText, formatName, readBase64 } from "./common";

const F = R.form;
const HOLD_MAX = 20 << 20;

function clock(seconds: number): string {
  const s = Math.round(seconds);
  return `${Math.floor(s / 60)}:${String(s % 60).padStart(2, "0")}`;
}

/** The audios that play while no booth broadcasts. The list is saved as it changes; the title and the order with the form. */
export function HoldEditor({ api, station, value, onChange, onSaved }: {
  api: RadioApi; station?: string; value: Pick<RadioStation, "holds" | "holdTitle" | "holdShuffle">;
  onChange: (p: Partial<RadioStation>) => void; onSaved: () => void;
}) {
  const [busy, setBusy] = useState("");
  const file = useRef<HTMLInputElement>(null);
  const list = value.holds ?? [];
  const show = (holds: RadioHoldFile[]) => { onChange({ holds }); onSaved(); };
  const run = async (what: string, work: () => Promise<void>) => {
    setBusy(what);
    try {
      await work();
    } catch (e) {
      toast.danger(R.failed, { description: errorText(e) });
    } finally {
      setBusy("");
    }
  };

  const upload = (files: File[]) => run("upload", async () => {
    let added = 0;
    for (const [i, f] of files.entries()) {
      if (f.size > HOLD_MAX) {
        toast.danger(fmt(F.holdTooBig, { name: f.name }));
        continue;
      }
      setBusy(files.length > 1 ? fmt(F.holdUploadingOf, { n: i + 1, total: files.length }) : "upload");
      try {
        show(await api.addHold(station ?? "", f.name, await readBase64(f)));
        added++;
      } catch (e) {
        const why = errorText(e);
        toast.danger(f.name, { description: /all in one format/.test(why) ? fmt(F.holdFormat, { format: formatName(value.holds?.[0]?.format) }) : why });
      }
    }
    if (file.current) file.current.value = "";
    if (added) toast.success(added === 1 ? F.holdDone : fmt(F.holdDoneMany, { n: added }));
  });
  const move = (i: number, by: number) => run("order", async () => {
    const ids = list.map((f) => f.id);
    ids.splice(i + by, 0, ...ids.splice(i, 1));
    show(await api.orderHolds(station ?? "", ids));
  });
  const remove = (f: RadioHoldFile) => run("remove", async () => {
    await api.removeHold(station ?? "", f.id);
    show(list.filter((x) => x.id !== f.id));
  });

  return (
    <section className="flex flex-col gap-3" data-testid="radio-hold">
      <div>
        <h3 className="font-semibold">{F.hold}</h3>
        <p className="text-xs text-[var(--muted)]">{F.holdHelp}</p>
      </div>
      {station ? (
        <>
          {list.length ? (
            <ol className="flex flex-col gap-2">
              {list.map((f, i) => (
                <li key={f.id} className="flex flex-wrap items-center gap-x-2 gap-y-1 rounded-xl border border-[var(--border)] px-3 py-2" data-testid={`radio-hold-item-${i}`}>
                  <Music size={16} aria-hidden className="shrink-0 text-[var(--muted)]" />
                  <span className="min-w-0 flex-1 basis-40 break-words text-sm">
                    {f.name}
                    {f.seconds ? <span className="block text-xs text-[var(--muted)]">{clock(f.seconds)} · {formatName(f.format)}</span> : null}
                  </span>
                  <span className="flex gap-1">
                    {list.length > 1 && !value.holdShuffle ? (
                      <>
                        <Button size="sm" isIconOnly variant="ghost" aria-label={fmt(F.holdUp, { name: f.name })} isDisabled={i === 0 || busy !== ""} onPress={() => void move(i, -1)}><ArrowUp size={16} aria-hidden /></Button>
                        <Button size="sm" isIconOnly variant="ghost" aria-label={fmt(F.holdDown, { name: f.name })} isDisabled={i === list.length - 1 || busy !== ""} onPress={() => void move(i, 1)}><ArrowDown size={16} aria-hidden /></Button>
                      </>
                    ) : null}
                    <Button size="sm" isIconOnly variant="ghost" aria-label={fmt(F.holdRemove, { name: f.name })} isDisabled={busy !== ""} onPress={() => void remove(f)}><Trash2 size={16} aria-hidden /></Button>
                  </span>
                </li>
              ))}
            </ol>
          ) : null}
          <div className="flex flex-wrap items-center gap-x-3 gap-y-1">
            {/* native: hidden file picker opened from a HeroUI Button; HeroUI has no file trigger */}
            <input ref={file} type="file" multiple accept="audio/mpeg,audio/aac,audio/ogg,.mp3,.aac,.ogg,.opus" className="hidden" data-testid="radio-hold-file"
              onChange={(e) => { const files = [...(e.target.files ?? [])]; if (files.length) void upload(files); }} />
            <Button variant="secondary" isPending={busy !== "" && busy !== "order" && busy !== "remove"} onPress={() => file.current?.click()}>
              <Upload size={16} aria-hidden /> {busy === "upload" ? F.holdUploading : busy && busy !== "order" && busy !== "remove" ? busy : list.length ? F.holdAdd : F.holdUpload}
            </Button>
            {list.length > 1 ? <span className="text-xs text-[var(--muted)]">{fmt(F.holdTotal, { n: list.length, time: clock(addsUp(list)) })}</span> : null}
          </div>
          {list.length > 1 ? <SwitchField label={F.holdShuffle} isSelected={Boolean(value.holdShuffle)} onChange={(holdShuffle) => onChange({ holdShuffle })} /> : null}
        </>
      ) : <p className="text-sm text-[var(--muted)]">{F.holdAfterCreate}</p>}
      <Field label={F.holdTitle} value={value.holdTitle ?? ""} onChange={(v) => onChange({ holdTitle: v })} placeholder={F.holdTitlePlaceholder}
        help={list.length > 1 ? F.holdTitleMany : F.holdTitleHelp} />
    </section>
  );
}
