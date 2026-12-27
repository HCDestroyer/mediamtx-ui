import { useRef, useState } from "react";
import { Button, Label, ListBox, Select, toast } from "@heroui/react";
import { ImagePlus } from "lucide-react";
import { isHexColor, type LandingApi, type MediaItem } from "../../core/agent/landing";
import { fitPicture } from "../../core/pictures";
import type { Card, Faq, FooterLink } from "../../core/landing/types";
import { fmt } from "../../i18n/es";
import { BoxList, IconSelect, SITE_PICTURE, StringList, T, Text, TitleFields, errorText } from "./common";

const C = T.content;
const NONE = "__none__";

/** Picks an uploaded image as the logo, or uploads one right there. */
export function LogoPicker({ api, value, onChange, media, onUploaded }: {
  api: LandingApi; value: string; onChange: (name: string) => void; media: MediaItem[]; onUploaded: () => void;
}) {
  const file = useRef<HTMLInputElement>(null);
  const [busy, setBusy] = useState(false);
  const current = media.find((m) => m.name === value);
  const upload = async (f: File | undefined) => {
    if (!f) return;
    setBusy(true);
    try {
      const ready = await fitPicture(f, SITE_PICTURE);
      if (!ready) {
        toast.danger(T.media.tooBig);
        return;
      }
      const saved = await api.uploadMedia(ready);
      onUploaded();
      onChange(saved.name);
      toast.success(T.media.uploaded);
    } catch (e) {
      toast.danger(T.failed, { description: errorText(e) });
    } finally {
      setBusy(false);
    }
  };
  return (
    <div className="flex min-w-0 flex-col gap-2">
      <div className="flex min-w-0 flex-wrap items-end gap-3">
        <span className="flex h-16 w-28 shrink-0 items-center justify-center overflow-hidden rounded-xl border border-[var(--border)] bg-[repeating-conic-gradient(var(--surface-secondary)_0_25%,transparent_0_50%)] bg-[length:16px_16px]">
          {current ? <img src={api.mediaUrl(current)} alt="" className="max-h-full max-w-full object-contain p-1" /> : <span className="text-xs text-[var(--muted)]">—</span>}
        </span>
        <Select selectedKey={value || NONE} onSelectionChange={(k) => onChange(k === NONE || k == null ? "" : String(k))} aria-label={C.brand.logo} className="min-w-0 flex-1 basis-48">
          <Label>{C.brand.logo}</Label>
          <Select.Trigger>
            <Select.Value className="truncate" />
            <Select.Indicator />
          </Select.Trigger>
          <Select.Popover>
            <ListBox>
              <ListBox.Item key={NONE} id={NONE} textValue={C.brand.logoNone}>{C.brand.logoNone}<ListBox.ItemIndicator /></ListBox.Item>
              {/* A logo whose image was deleted stays chosen, so it can be seen and replaced. */}
              {value && !current ? <ListBox.Item key={value} id={value} textValue={value}>{value}<ListBox.ItemIndicator /></ListBox.Item> : null}
              {media.map((m) => (
                <ListBox.Item key={m.name} id={m.name} textValue={m.name}>
                  <span className="break-all">{m.name}</span>
                  <ListBox.ItemIndicator />
                </ListBox.Item>
              ))}
            </ListBox>
          </Select.Popover>
        </Select>
        {/* native: hidden file picker opened from a HeroUI Button; HeroUI has no file trigger */}
        <input ref={file} type="file" accept="image/png,image/jpeg,image/webp,image/svg+xml" className="hidden"
          onChange={(e) => { void upload(e.target.files?.[0]); e.target.value = ""; }} data-testid="landing-logo-file" />
        <Button variant="secondary" isPending={busy} onPress={() => file.current?.click()}><ImagePlus size={16} aria-hidden /> {C.brand.logoUpload}</Button>
      </div>
      <p className="text-xs text-[var(--muted)]">{C.brand.logoHelp}</p>
    </div>
  );
}

/** The accent color as text, with a swatch that shows it. */
export function AccentField({ value, onChange }: { value: string; onChange: (v: string) => void }) {
  const ok = isHexColor(value);
  return (
    <div className="flex min-w-0 items-start gap-3">
      <span aria-hidden className="mt-7 size-9 shrink-0 rounded-xl border border-[var(--border)]" style={{ background: ok ? value : "transparent" }} />
      <div className="min-w-0 flex-1">
        <Text label={C.brand.accent} value={value} onChange={(v) => onChange(v.trim().slice(0, 7))} help={ok ? C.brand.accentHelp : C.brand.accentBad}
          invalid={!ok} placeholder="#b8ff3d" mode="url" testId="landing-accent" />
      </div>
    </div>
  );
}

/** A text with its length under it, for the search engine fields. */
export function Counted({ label, value, onChange, help, rows }: { label: string; value: string; onChange: (v: string) => void; help: string; rows?: number }) {
  return <Text label={label} value={value} onChange={onChange} rows={rows} help={`${help} · ${fmt(C.brand.chars, { n: value.length })}`} />;
}

type CardSection = { title: string; subtitle: string; items: Card[] };

/** A section made of cards: its title, then each card with icon, title, text and (optionally) points. */
export function CardsSection({ value, onChange, points, testId }: { value: CardSection; onChange: (v: CardSection) => void; points?: boolean; testId?: string }) {
  return (
    <>
      <TitleFields value={value} onChange={(v) => onChange({ ...value, ...v })} />
      <BoxList<Card> items={value.items} onChange={(items) => onChange({ ...value, items })} addLabel={C.addCard} testId={testId}
        title={(c) => c.title} make={() => ({ icon: "star", title: "", text: "", ...(points ? { points: [] } : {}) })}
        render={(c, set) => (
          <div className="grid min-w-0 gap-3 md:grid-cols-[12rem_minmax(0,1fr)]">
            <IconSelect value={c.icon} onChange={(icon) => set({ ...c, icon })} />
            <Text label={C.cardTitle} value={c.title} onChange={(title) => set({ ...c, title })} />
            <div className="md:col-span-2"><Text label={C.cardText} value={c.text} onChange={(text) => set({ ...c, text })} rows={2} /></div>
            {points ? (
              <div className="md:col-span-2">
                <StringList label={C.points} items={c.points ?? []} onChange={(p) => set({ ...c, points: p })} addLabel={C.addPoint} itemLabel={C.point} />
              </div>
            ) : null}
          </div>
        )} />
    </>
  );
}

export function FaqList({ items, onChange }: { items: Faq[]; onChange: (v: Faq[]) => void }) {
  return (
    <BoxList<Faq> items={items} onChange={onChange} addLabel={C.faq.add} title={(f) => f.q} make={() => ({ q: "", a: "" })} testId="landing-faq"
      render={(f, set) => (
        <div className="flex min-w-0 flex-col gap-3">
          <Text label={C.faq.question} value={f.q} onChange={(q) => set({ ...f, q })} />
          <Text label={C.faq.answer} value={f.a} onChange={(a) => set({ ...f, a })} rows={3} />
        </div>
      )} />
  );
}

export function LinksList({ items, onChange }: { items: FooterLink[]; onChange: (v: FooterLink[]) => void }) {
  return (
    <BoxList<FooterLink> items={items} onChange={onChange} addLabel={C.footer.add} title={(l) => l.label} make={() => ({ label: "", url: "" })}
      render={(l, set) => (
        <div className="grid min-w-0 gap-3 md:grid-cols-2">
          <Text label={C.footer.label} value={l.label} onChange={(label) => set({ ...l, label })} />
          <Text label={C.footer.url} value={l.url} onChange={(url) => set({ ...l, url })} mode="url" placeholder="https://" />
        </div>
      )} />
  );
}
