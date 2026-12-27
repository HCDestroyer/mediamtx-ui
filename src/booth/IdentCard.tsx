import { useState } from "react";
import { Card, Label, ListBox, Select, toast } from "@heroui/react";
import { api, type Ident } from "./api";
import { CategorySongs, NewCategory } from "./Categories";
import { B, errorText, fmt, usePoll } from "./common";
import { boothAuto } from "../i18n/es/boothAuto";

const I = boothAuto.ident;
const EVERY = [0, 1, 2, 3, 4, 5, 6, 8, 10];
const AFTER = [0, 3, 5, 8, 10, 15, 20];

const everyName = (n: number) => (n === 0 ? I.never : n === 1 ? I.everySong : fmt(I.every, { n }));
const afterName = (n: number) => (n === 0 ? I.atStart : fmt(I.seconds, { n }));
/** The options with the saved value among them, whatever it is. */
const withValue = (list: number[], v: number) => (list.includes(v) ? list : [...list, v].sort((a, b) => a - b));

/** The identification over the songs: how often, which category and when. Each change is saved at once. */
export function IdentCard({ categories, onCategories }: { categories: string[]; onCategories: () => void }) {
  const [songs, setSongs] = useState("");
  const saved = usePoll(api.ident, 0);
  const [draft, setDraft] = useState<Ident | null>(null);
  const v = draft ?? saved.data;
  if (!v) return null;
  const set = async (p: Partial<Ident>) => {
    const next = { ...v, ...p };
    // Turned on for the first time: the category that sounds like it.
    if (next.every > 0 && !next.category) next.category = categories.find((c) => /identif|cortin|jingle|pisad|sweep|^id/i.test(c)) ?? "";
    setDraft(next);
    if (next.every > 0 && !next.category) return; // it is asked for below
    try {
      setDraft(await api.saveIdent(next));
    } catch (e) {
      setDraft(null);
      saved.reload();
      toast.danger(B.failed, { description: errorText(e) });
    }
  };
  const cats = v.category && !categories.includes(v.category) ? [...categories, v.category] : categories;
  return (
    <Card data-testid="booth-ident">
      <Card.Header><Card.Title>{I.title}</Card.Title></Card.Header>
      <Card.Content className="flex flex-col gap-3">
        <p className="text-sm text-[var(--muted)]">{I.help}</p>
        <div className="flex flex-wrap gap-3">
          <Pick label={I.often} value={v.every} options={withValue(EVERY, v.every)} name={everyName} onChange={(every) => void set({ every, after: v.every ? v.after : v.after || 5 })} testId="booth-ident-every" />
          {v.every > 0 ? (
            <>
              <Select selectedKey={v.category || null} onSelectionChange={(k) => k !== null && void set({ category: String(k) })} placeholder={I.choose}
                className="flex min-w-0 flex-1 basis-48 flex-col gap-1.5" data-testid="booth-ident-category">
                <Label className="text-xs">{I.category}</Label>
                <Select.Trigger><Select.Value /><Select.Indicator /></Select.Trigger>
                <Select.Popover>
                  <ListBox>{cats.map((n) => <ListBox.Item key={n} id={n} textValue={n}>{n}</ListBox.Item>)}</ListBox>
                </Select.Popover>
              </Select>
              <Pick label={I.when} value={v.after} options={withValue(AFTER, v.after)} name={afterName} onChange={(after) => void set({ after })} testId="booth-ident-after" />
            </>
          ) : null}
        </div>
        {v.every > 0 && !v.category ? <p className="text-sm text-[var(--warning)]">{categories.length ? I.needsCategory : I.noCategories}</p> : null}
        {v.every > 0 ? <NewCategory primary={!categories.length} onMade={(name) => { onCategories(); void set({ category: name }); setSongs(name); }} /> : null}
        {songs ? <CategorySongs key={songs} name={songs} onClose={() => { setSongs(""); onCategories(); }} /> : null}
      </Card.Content>
    </Card>
  );
}

type PickProps = { label: string; value: number; options: number[]; name: (n: number) => string; onChange: (n: number) => void; testId: string };

function Pick({ label, value, options, name, onChange, testId }: PickProps) {
  return (
    <Select selectedKey={String(value)} onSelectionChange={(k) => k !== null && onChange(Number(k))} className="flex min-w-0 flex-1 basis-48 flex-col gap-1.5" data-testid={testId}>
      <Label className="text-xs">{label}</Label>
      <Select.Trigger><Select.Value /><Select.Indicator /></Select.Trigger>
      <Select.Popover>
        <ListBox>{options.map((n) => <ListBox.Item key={n} id={String(n)} textValue={name(n)}>{name(n)}</ListBox.Item>)}</ListBox>
      </Select.Popover>
    </Select>
  );
}
