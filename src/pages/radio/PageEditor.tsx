import { useRef, useState } from "react";
import { Button, ToggleButton, toast } from "@heroui/react";
import { Image, Trash2, Upload } from "lucide-react";
import { PAGE_COLOR, pageColor, type RadioApi, type RadioPage } from "../../core/agent/radio";
import { Choice } from "../../components/Choice";
import { SwitchField } from "../../components/SwitchField";
import { fitPicture, PICTURE_BYTES } from "../../core/pictures";
import { Field, R, errorText, readBase64 } from "./common";

const F = R.form;
const LOGO = { maxBytes: PICTURE_BYTES, maxWidth: 2048, maxHeight: 2048, types: ["image/png", "image/jpeg", "image/webp"] };
const COLORS = Object.keys(F.pageColors) as (keyof typeof F.pageColors)[];

const Swatch = ({ color }: { color: string }) => (
  <svg viewBox="0 0 16 16" className="size-4 shrink-0" aria-hidden><circle cx="8" cy="8" r="7.5" fill={color} stroke="var(--border)" /></svg>
);

/** A station's public page: whether it has one, its color, its logo and what it shows. */
export function PageEditor({ api, station, value, onChange, onSaved }: {
  api: RadioApi;
  /** The station's mount point; absent until it exists (the logo is uploaded to it). */
  station: string | undefined;
  value: RadioPage | undefined; onChange: (patch: Partial<RadioPage>) => void; onSaved: () => void;
}) {
  const page = value ?? {};
  const color = page.color || PAGE_COLOR;
  const [other, setOther] = useState(!(COLORS as string[]).includes(color));
  const [text, setText] = useState(color);
  const [busy, setBusy] = useState(false);
  const file = useRef<HTMLInputElement>(null);

  const upload = async (f: File | undefined) => {
    if (!f || !station) return;
    setBusy(true);
    try {
      const ready = await fitPicture(f, LOGO);
      if (!ready) {
        toast.danger(F.logoTooBig);
        return;
      }
      onChange({ logo: (await api.setLogo(station, await readBase64(ready))).logo });
      toast.success(F.logoReady);
      onSaved();
    } catch (e) {
      toast.danger(R.failed, { description: errorText(e) });
    } finally {
      setBusy(false);
      if (file.current) file.current.value = "";
    }
  };
  const remove = async () => {
    if (!station) return;
    try {
      await api.removeLogo(station);
      onChange({ logo: undefined });
      toast.success(F.logoRemoved);
      onSaved();
    } catch (e) {
      toast.danger(R.failed, { description: errorText(e) });
    }
  };

  return (
    <section className="flex flex-col gap-3" data-testid="radio-page-editor">
      <div>
        <h3 className="font-semibold">{F.page}</h3>
        <p className="text-xs text-[var(--muted)]">{F.pageHelp}</p>
      </div>
      <SwitchField label={F.pageOn} isSelected={Boolean(page.on)} onChange={(on) => onChange({ on })} />
      {page.on ? (
        <>
          <div className="flex flex-col gap-2">
            <span className="text-sm font-medium">{F.pageColor}</span>
            <Choice value={other ? "other" : color} aria-label={F.pageColor} className="flex flex-wrap gap-2"
              onChange={(v) => {
                setOther(v === "other");
                if (v === "other") setText(color);
                else onChange({ color: v });
              }}>
              {[
                ...COLORS.map((c) => <ToggleButton key={c} id={c} data-testid={`radio-page-color-${c.slice(1)}`}><Swatch color={c} /> {F.pageColors[c]}</ToggleButton>),
                <ToggleButton key="other" id="other" data-testid="radio-page-color-other">{F.pageColorOther}</ToggleButton>,
              ]}
            </Choice>
            {other ? (
              <div className="flex max-w-60 items-end gap-2">
                <Field label={F.pageColorCode} value={text} placeholder={PAGE_COLOR} testId="radio-page-color-code"
                  help={pageColor(text) ? undefined : F.pageColorBad}
                  onChange={(v) => { setText(v.slice(0, 7)); const c = pageColor(v); if (c) onChange({ color: c }); }} />
                <span className="mb-2.5"><Swatch color={color} /></span>
              </div>
            ) : null}
          </div>
          <div className="flex flex-col gap-2">
            <span className="text-sm font-medium">{F.logo}</span>
            {station ? (
              <div className="flex flex-wrap items-center gap-2">
                {page.logo ? <span className="flex items-center gap-2 text-sm"><Image size={16} aria-hidden /> {F.logoReady}</span> : null}
                {/* native: hidden file picker opened from a HeroUI Button; HeroUI has no file trigger */}
                <input ref={file} type="file" accept="image/png,image/jpeg,image/webp" className="hidden" data-testid="radio-logo-file"
                  onChange={(e) => void upload(e.target.files?.[0])} />
                <Button variant="secondary" isPending={busy} onPress={() => file.current?.click()}><Upload size={16} aria-hidden /> {page.logo ? F.logoReplace : F.logoUpload}</Button>
                {page.logo ? <Button variant="ghost" onPress={() => void remove()}><Trash2 size={16} aria-hidden /> {F.logoRemove}</Button> : null}
              </div>
            ) : null}
            <p className="text-xs text-[var(--muted)]">{station ? F.logoHelp : F.logoAfterCreate}</p>
          </div>
          <SwitchField label={F.pageSongs} isSelected={!page.hideSongs} onChange={(v) => onChange({ hideSongs: !v })} />
        </>
      ) : null}
    </section>
  );
}
