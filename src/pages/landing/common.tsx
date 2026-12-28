import { useEffect, useId, useState, type ReactNode } from "react";
import { Button, Chip, Input, Label, ListBox, Select, TextArea, TextField } from "@heroui/react";
import {
  ArrowDown, ArrowUp, AudioLines, Baby, BookOpen, ChartColumn, ChevronDown, Globe, Heart, Hotel, LayoutDashboard, MessageSquare,
  Monitor, Cable, Plug, Plus, Radio, Server, Shield, Smartphone, Star, Tv, Users, Wifi, X, Zap, type LucideIcon,
} from "lucide-react";
import { AgentError } from "../../core/agent/api";
import { move } from "../../core/agent/landing";
import { PICTURE_BYTES } from "../../core/pictures";
import { fmt, t } from "../../i18n/es";

/** What the site takes for a picture; anything heavier is made lighter before it goes. */
export const SITE_PICTURE = { maxBytes: PICTURE_BYTES, maxWidth: 3840, maxHeight: 3840, types: ["image/png", "image/jpeg", "image/webp", "image/gif", "image/svg+xml"] };

export const T = t.landing;
export { Confirm, useLoad } from "../service/common";

export function errorText(e: unknown): string {
  if (e instanceof AgentError && e.detail) return e.detail;
  return T.failed;
}

export function dateTime(unix: number): string {
  return new Date(unix * 1000).toLocaleString("es", { day: "numeric", month: "short", year: "numeric", hour: "2-digit", minute: "2-digit" });
}

/** The landing's icon set, the same keys as apps/landing. */
export const ICONS: Record<string, LucideIcon> = {
  tv: Tv, phone: Smartphone, monitor: Monitor, smart: Tv, radio: Radio, hotel: Hotel, fiber: Cable, wifi: Wifi, server: Server,
  plug: Plug, panel: LayoutDashboard, guide: BookOpen, kids: Baby, message: MessageSquare, users: Users, shield: Shield,
  chart: ChartColumn, bolt: Zap, audio: AudioLines, globe: Globe, star: Star, heart: Heart,
};
export const ICON_KEYS = Object.keys(T.icons) as Array<keyof typeof T.icons>;

/** Warns before leaving the page with changes not saved. */
export function useLeaveGuard(dirty: boolean): void {
  useEffect(() => {
    if (!dirty) return;
    const on = (e: BeforeUnloadEvent) => e.preventDefault();
    window.addEventListener("beforeunload", on);
    return () => window.removeEventListener("beforeunload", on);
  }, [dirty]);
}

export function Text({ label, value, onChange, help, placeholder, mode, type, rows, testId, invalid, maxLength }: {
  label: string; value: string; onChange: (v: string) => void; help?: ReactNode; placeholder?: string; mode?: "text" | "numeric" | "decimal" | "url" | "email" | "tel";
  type?: string; rows?: number; testId?: string; invalid?: boolean; maxLength?: number;
}) {
  return (
    <TextField value={value} onChange={onChange} isInvalid={invalid} className="min-w-0">
      <Label>{label}</Label>
      {rows ? (
        <TextArea rows={rows} placeholder={placeholder} maxLength={maxLength} data-testid={testId} className="w-full" />
      ) : (
        <Input fullWidth type={type} inputMode={mode} placeholder={placeholder} maxLength={maxLength} data-testid={testId}
          {...(mode && mode !== "text" ? { autoCapitalize: "none", autoCorrect: "off", spellCheck: false } : {})} />
      )}
      {help ? <p className="text-xs text-[var(--muted)]">{help}</p> : null}
    </TextField>
  );
}

/** A number typed as text: only digits (and one decimal point when decimals is set). */
export function NumberText({ label, value, onChange, help, decimals, testId, suffix }: {
  label: string; value: number; onChange: (v: number) => void; help?: ReactNode; decimals?: boolean; testId?: string; suffix?: string;
}) {
  const [text, setText] = useState(String(value));
  // Follows the value when it changes from outside (a reset, another plan picked).
  useEffect(() => {
    setText((cur) => (Number.parseFloat(cur || "0") === value ? cur : String(value)));
  }, [value]);
  const set = (s: string) => {
    const clean = decimals ? s.replace(/[^\d.]/g, "").replace(/(\..*)\./g, "$1") : s.replace(/\D/g, "");
    setText(clean);
    onChange(Number.parseFloat(clean || "0") || 0);
  };
  return <Text label={label} value={text} onChange={set} help={help} mode={decimals ? "decimal" : "numeric"} testId={testId} placeholder={suffix ? `0 ${suffix}` : "0"} />;
}

export function IconSelect({ value, onChange, label = T.content.icon }: { value: string; onChange: (v: string) => void; label?: string }) {
  return (
    <Select selectedKey={ICONS[value] ? value : null} onSelectionChange={(k) => k != null && onChange(String(k))} aria-label={label} className="min-w-0">
      <Label>{label}</Label>
      <Select.Trigger>
        <Select.Value className="min-w-0 truncate" />
        <Select.Indicator />
      </Select.Trigger>
      <Select.Popover>
        <ListBox>
          {ICON_KEYS.map((k) => {
            const I = ICONS[k] ?? Star;
            return (
              <ListBox.Item key={k} id={k} textValue={T.icons[k]}>
                <span className="flex items-center gap-2"><I size={16} aria-hidden />{T.icons[k]}</span>
                <ListBox.ItemIndicator />
              </ListBox.Item>
            );
          })}
        </ListBox>
      </Select.Popover>
    </Select>
  );
}

/** The up, down and remove buttons of one item of a list. */
export function ItemButtons({ index, count, onMove, onRemove, label }: {
  index: number; count: number; onMove: (delta: number) => void; onRemove: () => void; label: string;
}) {
  return (
    <span className="flex shrink-0 items-center">
      <Button isIconOnly size="sm" variant="ghost" aria-label={`${T.list.up}: ${label}`} isDisabled={index === 0} onPress={() => onMove(-1)}><ArrowUp size={15} aria-hidden /></Button>
      <Button isIconOnly size="sm" variant="ghost" aria-label={`${T.list.down}: ${label}`} isDisabled={index === count - 1} onPress={() => onMove(1)}><ArrowDown size={15} aria-hidden /></Button>
      <Button isIconOnly size="sm" variant="ghost" aria-label={`${T.list.remove}: ${label}`} onPress={onRemove} className="text-[var(--danger)]"><X size={15} aria-hidden /></Button>
    </span>
  );
}

/** A list of short texts (points, sectors, features): one line each, reordered and removed in place. */
export function StringList({ label, items, onChange, addLabel, itemLabel, placeholder, testId }: {
  label: string; items: string[]; onChange: (v: string[]) => void; addLabel: string; itemLabel: string; placeholder?: string; testId?: string;
}) {
  return (
    <fieldset className="flex min-w-0 flex-col gap-2" data-testid={testId}>
      <legend className="mb-1 text-sm font-medium">{label}</legend>
      {items.map((v, i) => (
        <div key={i} className="flex min-w-0 items-center gap-1">
          <TextField value={v} onChange={(s) => onChange(items.map((x, j) => (j === i ? s : x)))} aria-label={`${itemLabel} ${i + 1}`} className="min-w-0 flex-1">
            <Input fullWidth placeholder={placeholder} />
          </TextField>
          <ItemButtons index={i} count={items.length} label={v || `${itemLabel} ${i + 1}`}
            onMove={(d) => onChange(move(items, i, d))} onRemove={() => onChange(items.filter((_, j) => j !== i))} />
        </div>
      ))}
      <div>
        <Button size="sm" variant="secondary" onPress={() => onChange([...items, ""])}><Plus size={15} aria-hidden /> {addLabel}</Button>
      </div>
    </fieldset>
  );
}

/** A list of bigger items (cards, questions, links): each in its own box with a title row and its buttons. */
export function BoxList<V>({ items, onChange, render, make, addLabel, title, testId }: {
  items: V[]; onChange: (v: V[]) => void; render: (item: V, set: (v: V) => void) => ReactNode; make: () => V; addLabel: string;
  title: (item: V, i: number) => string; testId?: string;
}) {
  return (
    <div className="flex min-w-0 flex-col gap-3" data-testid={testId}>
      {items.length === 0 ? <p className="text-sm text-[var(--muted)]">{T.list.empty}</p> : null}
      {items.map((item, i) => (
        <div key={i} className="flex min-w-0 flex-col gap-3 rounded-xl border border-[var(--border)] p-3">
          <div className="flex min-w-0 items-center gap-2">
            <span className="grid size-6 shrink-0 place-items-center rounded-full bg-[var(--surface-secondary)] text-xs font-semibold tabular-nums">{i + 1}</span>
            <span className="min-w-0 flex-1 truncate text-sm font-semibold">{title(item, i) || fmt(T.list.item, { n: i + 1 })}</span>
            <ItemButtons index={i} count={items.length} label={title(item, i) || fmt(T.list.item, { n: i + 1 })}
              onMove={(d) => onChange(move(items, i, d))} onRemove={() => onChange(items.filter((_, j) => j !== i))} />
          </div>
          {render(item, (v) => onChange(items.map((x, j) => (j === i ? v : x))))}
        </div>
      ))}
      <div>
        <Button size="sm" variant="secondary" onPress={() => onChange([...items, make()])}><Plus size={15} aria-hidden /> {addLabel}</Button>
      </div>
    </div>
  );
}

/** A section of a long form that folds: its title and hint stay in sight, a chip says when it is hidden on the site. */
export function Fold({ title, hint, hidden, children, defaultOpen, testId }: {
  title: string; hint?: string; hidden?: boolean; children: ReactNode; defaultOpen?: boolean; testId?: string;
}) {
  const [open, setOpen] = useState(Boolean(defaultOpen));
  const id = useId();
  return (
    <section className="min-w-0 rounded-2xl border border-[var(--border)] bg-[var(--surface)]" data-testid={testId}>
      <Button aria-expanded={open} aria-controls={id} onPress={() => setOpen(!open)}
        className="plain flex w-full min-w-0 items-center gap-3 rounded-2xl px-4 py-3 text-left hover:bg-[var(--surface-secondary)]">
        <span className="flex min-w-0 flex-1 flex-col">
          <span className="flex flex-wrap items-center gap-2 font-semibold">
            {title}
            {hidden ? <Chip size="sm" variant="soft" color="warning">{T.content.hidden}</Chip> : null}
          </span>
          {hint ? <span className="text-xs font-normal text-[var(--muted)]">{hint}</span> : null}
        </span>
        <ChevronDown size={18} aria-hidden className={`shrink-0 transition-transform ${open ? "" : "-rotate-90"}`} />
      </Button>
      {open ? <div id={id} className="flex min-w-0 flex-col gap-4 border-t border-[var(--border)] p-4">{children}</div> : null}
    </section>
  );
}

/** The two fields most list sections share. */
export function TitleFields({ value, onChange }: { value: { title: string; subtitle: string }; onChange: (v: { title: string; subtitle: string }) => void }) {
  return (
    <div className="grid min-w-0 gap-4 md:grid-cols-2">
      <Text label={T.content.sectionTitle} value={value.title} onChange={(title) => onChange({ ...value, title })} />
      <Text label={T.content.sectionSubtitle} value={value.subtitle} onChange={(subtitle) => onChange({ ...value, subtitle })} rows={2} />
    </div>
  );
}
