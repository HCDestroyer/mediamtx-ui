import { useContext, useEffect, useState } from "react";
import { Button, Card, Checkbox, Chip, Input, Label, SearchField, Spinner, TextField, ToggleButton, toast, useOverlayState } from "@heroui/react";
import { ListChecks, Plus, Trash2 } from "lucide-react";
import { Choice } from "../components/Choice";
import { ResponsiveOverlay } from "../components/ResponsiveOverlay";
import { api, minutes, trackName, type Category, type LibraryStatus, type Track } from "./api";
import { B, errorText, fmt, GoTo, useOnPhone } from "./common";
import { ConfirmRemove } from "./ConfirmRemove";
import { categoryChanges, isCategory } from "./lists";
import { boothAuto } from "../i18n/es/boothAuto";

const C = boothAuto.categories;
const PAGE = 200;

export const songsText = (n: number) => fmt(n === 1 ? C.oneSong : C.songs, { n });

/** Makes a category right where one is needed; `onMade` gets its name. */
export function NewCategory({ onMade, primary }: { onMade: (name: string) => void; primary?: boolean }) {
  const [open, setOpen] = useState(false);
  const [name, setName] = useState("");
  const [busy, setBusy] = useState(false);
  const make = async () => {
    const clean = name.trim().replace(/\s+/g, " ");
    if (!clean) return;
    setBusy(true);
    try {
      await api.addCategory(clean);
      setName("");
      setOpen(false);
      onMade(clean);
    } catch (e) {
      toast.danger(B.failed, { description: errorText(e) });
    } finally {
      setBusy(false);
    }
  };
  if (!open) {
    return (
      <Button variant={primary ? "primary" : "secondary"} className="w-fit" onPress={() => setOpen(true)} data-testid="booth-category-new">
        <Plus size={14} aria-hidden />{C.new}
      </Button>
    );
  }
  return (
    <form className="flex w-full flex-wrap items-end gap-2" onSubmit={(e) => { e.preventDefault(); void make(); }}>
      <TextField value={name} onChange={setName} autoFocus maxLength={60} className="min-w-0 flex-1 basis-48">
        <Label className="text-xs">{C.name}</Label>
        <Input placeholder={C.namePlaceholder} data-testid="booth-category-name" />
      </TextField>
      <Button type="submit" variant="primary" isPending={busy} isDisabled={!name.trim()} data-testid="booth-category-create">{C.create}</Button>
      <Button variant="ghost" onPress={() => { setOpen(false); setName(""); }}>{B.cancel}</Button>
    </form>
  );
}

/** Chooses the songs of a category. It only notes it in the library: the files stay where they are. */
export function CategorySongs({ name, onClose }: { name: string; onClose: () => void }) {
  const state = useOverlayState({ defaultOpen: true, onOpenChange: (open) => { if (!open) onClose(); } });
  const go = useContext(GoTo);
  const phone = useOnPhone();
  const [q, setQ] = useState("");
  const [only, setOnly] = useState(false);
  const [limit, setLimit] = useState(PAGE);
  const [lib, setLib] = useState<LibraryStatus | null>(null);
  const [marked, setMarked] = useState<Map<string, boolean>>(new Map());
  const [busy, setBusy] = useState(false);
  useEffect(() => {
    let gone = false;
    // The answer to what was typed before does not replace the last one's.
    api.library(q, limit, only ? name : "").then((l) => { if (!gone) setLib(l); }, (e: unknown) => { if (!gone) toast.danger(B.failed, { description: errorText(e) }); });
    return () => { gone = true; };
  }, [q, limit, only, name]);
  const tracks = lib?.tracks ?? [];
  const isIn = (t: Track) => marked.get(t.path) ?? isCategory(t.category, name);
  const byFolder = (t: Track) => !t.own && isCategory(t.category, name);
  const mark = (list: Track[], v: boolean) => setMarked((m) => {
    const next = new Map(m);
    for (const t of list) {
      if (byFolder(t)) continue;
      if (isCategory(t.category, name) === v) next.delete(t.path);
      else next.set(t.path, v);
    }
    return next;
  });
  const free = tracks.filter((t) => !byFolder(t));
  const allIn = free.length > 0 && free.every(isIn);
  const { add, remove } = categoryChanges(marked);
  const total = (lib?.categories ?? []).find((c) => isCategory(c.name, name))?.count ?? 0;
  const save = async () => {
    setBusy(true);
    try {
      await api.putInCategory(name, add, remove);
      toast.success(B.saved);
      state.close();
    } catch (e) {
      toast.danger(B.failed, { description: errorText(e) });
    } finally {
      setBusy(false);
    }
  };
  const nothing = lib && lib.total === 0;
  return (
    <ResponsiveOverlay state={state} title={fmt(C.songsOf, { name })} size="xl" footer={nothing ? null : (
      <Button variant="primary" isPending={busy} isDisabled={!add.length && !remove.length} onPress={() => void save()} data-testid="booth-category-save">{B.save}</Button>
    )}>
      {nothing ? (
        <div className="flex flex-col items-start gap-3">
          <p className="text-sm">{lib.scanning ? C.reading : phone ? C.noSongsPhone : C.noSongs}</p>
          {phone || lib.scanning ? null : <Button variant="primary" onPress={() => { state.close(); go("library", "folders"); }}>{C.addFolder}</Button>}
        </div>
      ) : (
        <div className="flex flex-col gap-3" data-testid="booth-category-songs">
          <p className="text-sm text-[var(--muted)]">{C.songsHelp}</p>
          <SearchField value={q} onChange={(v) => { setQ(v); setLimit(PAGE); }} aria-label={boothAuto.library.search} className="w-full min-w-0">
            <SearchField.Group>
              <SearchField.SearchIcon />
              <SearchField.Input placeholder={boothAuto.library.searchPlaceholder} data-testid="booth-category-search" />
              <SearchField.ClearButton />
            </SearchField.Group>
          </SearchField>
          <div className="flex flex-wrap items-center gap-2">
            <Choice value={only ? "in" : "all"} onChange={(k) => { setOnly(k === "in"); setLimit(PAGE); }} aria-label={C.show} className="flex flex-wrap gap-2">
              <ToggleButton id="all">{C.all}</ToggleButton>
              <ToggleButton id="in">{C.inside}</ToggleButton>
            </Choice>
            <span className="min-w-0 flex-1 text-sm font-semibold" role="status">{songsText(total + add.length - remove.length)}</span>
            <Button size="sm" variant="ghost" isDisabled={!free.length} onPress={() => mark(free, !allIn)} data-testid="booth-category-mark-all">
              <ListChecks size={14} aria-hidden />{allIn ? C.unmarkAll : C.markAll}
            </Button>
          </div>
          {!lib ? <Spinner aria-label={B.loading} /> : tracks.length === 0 ? <p className="text-sm text-[var(--muted)]">{only && !q ? C.emptyCategory : boothAuto.library.empty}</p> : (
            <ul className="flex flex-col gap-1">
              {tracks.map((t) => (
                <li key={t.path}>
                  <Checkbox isSelected={isIn(t)} isDisabled={byFolder(t)} onChange={(v) => mark([t], v)} className="w-full">
                    <Checkbox.Content className="flex min-h-11 w-full min-w-0 items-center gap-3 rounded-lg bg-[var(--surface-secondary)] px-3 py-1.5 font-normal">
                      <Checkbox.Control><Checkbox.Indicator /></Checkbox.Control>
                      <span className="flex min-w-0 flex-1 flex-col">
                        <span className="break-words text-sm font-semibold">{trackName(t)}</span>
                        <span className="break-words text-xs text-[var(--muted)]">
                          {minutes(t.duration)}{byFolder(t) ? ` · ${C.byFolder}` : t.category && !isCategory(t.category, name) ? ` · ${fmt(C.nowIn, { name: t.category })}` : ""}
                        </span>
                      </span>
                    </Checkbox.Content>
                  </Checkbox>
                </li>
              ))}
            </ul>
          )}
          {lib && lib.matches > tracks.length ? (
            <div className="flex flex-wrap items-center gap-3">
              <span className="text-xs text-[var(--muted)]">{fmt(boothAuto.library.shown, { n: tracks.length, total: lib.matches })}</span>
              {limit < 500 ? <Button size="sm" variant="ghost" onPress={() => setLimit(500)}>{boothAuto.library.more}</Button> : <span className="text-xs text-[var(--muted)]">{C.searchMore}</span>}
            </div>
          ) : null}
        </div>
      )}
    </ResponsiveOverlay>
  );
}

/** The library's categories: make one, choose its songs, or remove one made here. */
export function CategoriesCard({ categories, onChanged }: { categories: Category[]; onChanged: () => void }) {
  const [songs, setSongs] = useState("");
  const [removing, setRemoving] = useState("");
  const remove = async (name: string) => {
    try {
      await api.removeCategory(name);
      toast.success(C.removed);
      onChanged();
    } catch (e) {
      toast.danger(B.failed, { description: errorText(e) });
    }
  };
  return (
    <Card>
      <Card.Content className="flex flex-col gap-3">
        <p className="text-sm text-[var(--muted)]">{C.help}</p>
        <NewCategory primary onMade={(name) => { onChanged(); setSongs(name); }} />
        {categories.length === 0 ? <p className="text-sm">{C.none}</p> : (
          <ul className="flex flex-col divide-y divide-[var(--border)]" data-testid="booth-categories">
            {categories.map((c) => (
              <li key={c.name} className="flex flex-wrap items-center gap-x-3 gap-y-1 py-2">
                <span className="flex min-w-0 flex-1 basis-48 flex-col">
                  <span className="break-words font-semibold">{c.name}</span>
                  <span className="flex flex-wrap items-center gap-2 text-xs text-[var(--muted)]">
                    {c.count ? songsText(c.count) : <Chip size="sm" color="warning">{C.empty}</Chip>}
                    {c.folder ? <span>{c.folder === c.count ? C.fromFolder : fmt(C.someFromFolder, { n: c.folder })}</span> : null}
                  </span>
                </span>
                <span className="flex flex-wrap gap-1">
                  <Button size="sm" variant="secondary" onPress={() => setSongs(c.name)} data-testid="booth-category-choose"><ListChecks size={14} aria-hidden />{C.choose}</Button>
                  {c.made ? <Button size="sm" variant="ghost" onPress={() => setRemoving(c.name)} data-testid="booth-category-remove"><Trash2 size={14} aria-hidden />{C.remove}</Button> : null}
                </span>
              </li>
            ))}
          </ul>
        )}
      </Card.Content>
      {songs ? <CategorySongs key={songs} name={songs} onClose={() => { setSongs(""); onChanged(); }} /> : null}
      {removing ? <ConfirmRemove title={fmt(C.removeTitle, { name: removing })} text={C.removeText} action={C.remove} onConfirm={() => void remove(removing)} onClose={() => setRemoving("")} /> : null}
    </Card>
  );
}
