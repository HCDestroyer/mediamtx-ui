import { useCallback, useEffect, useState } from "react";
import { Button, Card, Input, Label, SearchField, Spinner, TextField, ToggleButton, toast } from "@heroui/react";
import { Choice } from "../components/Choice";
import { AudioWaveform, FolderOpen, ListEnd, ListStart, Plus, RefreshCw, X } from "lucide-react";
import { api, minutes, trackName, type LibraryStatus, type Track } from "./api";
import { CategoriesCard } from "./Categories";
import { MarksEditor } from "./MarksEditor";
import { B, errorText, fmt, num, useOnPhone } from "./common";
import { boothAuto } from "../i18n/es/boothAuto";
import { PageTabs, usePageTab } from "./PageTabs";

const L = boothAuto.library;
const T = boothAuto.tabs.library;
const PAGE = 100;

/** The automation's library: its folders, and its tracks to queue. */
export function LibraryPage() {
  const [tab, setTab] = usePageTab<keyof typeof T>("library");
  const [q, setQ] = useState("");
  const [cat, setCat] = useState("");
  const [limit, setLimit] = useState(PAGE);
  const phone = useOnPhone();
  const [marking, setMarking] = useState<Track | null>(null);
  const [lib, setLib] = useState<LibraryStatus | null>(null);
  const load = useCallback(() => api.library(q, limit, cat).then(setLib, () => undefined), [q, limit, cat]);
  useEffect(() => {
    void load();
    // While it reads the folders, show the count growing.
    const t = setInterval(() => void load(), lib?.scanning ? 1000 : 5000);
    return () => clearInterval(t);
  }, [load, lib?.scanning]);
  const run = async (f: () => Promise<unknown>, done?: string) => {
    try {
      await f();
      if (done) toast.success(done);
      void load();
    } catch (e) {
      toast.danger(B.failed, { description: errorText(e) });
    }
  };
  const folders = lib?.folders ?? [];
  const tracks = (
    <Card>
      <Card.Content className="flex flex-col gap-3">
        <SearchField value={q} onChange={(v) => { setQ(v); setLimit(PAGE); }} aria-label={L.search} className="w-full min-w-0">
          <SearchField.Group>
            <SearchField.SearchIcon />
            <SearchField.Input placeholder={L.searchPlaceholder} data-testid="booth-library-search" />
            <SearchField.ClearButton />
          </SearchField.Group>
        </SearchField>
        {(lib?.categories ?? []).length > 1 ? (
          <Choice value={cat || "*"} onChange={(k) => { setCat(k === "*" ? "" : k); setLimit(PAGE); }} aria-label={L.categories} className="flex flex-wrap gap-2" data-testid="booth-library-categories">
            <ToggleButton id="*">{L.allCategories}</ToggleButton>
            {(lib?.categories ?? []).map((c) => <ToggleButton key={c.name} id={c.name}>{fmt(L.category, { name: c.name, n: c.count })}</ToggleButton>)}
          </Choice>
        ) : null}
        {!lib ? <Spinner aria-label={B.loading} /> : (lib.tracks ?? []).length === 0 ? (
          <div className="flex flex-col items-start gap-3">
            <p className="text-sm text-[var(--muted)]">{lib.total ? L.empty : lib.scanning ? fmt(L.scanning, { n: lib.scanned }) : phone ? boothAuto.categories.noSongsPhone : L.noMusic}</p>
            {lib.total || lib.scanning || phone ? null : <Button variant="primary" onPress={() => setTab("folders")}><FolderOpen size={14} aria-hidden />{boothAuto.categories.addFolder}</Button>}
          </div>
        ) : (
          <ul className="flex flex-col divide-y divide-[var(--border)]" data-testid="booth-library-tracks">
            {(lib.tracks ?? []).map((t) => (
              <li key={t.path} className="flex flex-wrap items-center gap-x-3 gap-y-1 py-2">
                <span className="flex min-w-0 flex-1 basis-56 flex-col">
                  <span className="break-words text-sm font-semibold">{trackName(t)}</span>
                  <span className="break-all text-xs text-[var(--muted)]">
                    {minutes(t.duration)}{t.category ? ` · ${t.category}` : ""}{t.album ? ` · ${t.album}` : ""}
                    {t.analyzed && t.lufs !== undefined ? ` · ${fmt(L.measured, { lufs: num(t.lufs, 1) })}` : ""}
                    {t.marks ? ` · ${L.byHand}` : ""}
                  </span>
                </span>
                <span className="flex flex-wrap gap-1">
                  <Button size="sm" variant="ghost" onPress={() => setMarking(t)} data-testid="booth-library-marks">
                    <AudioWaveform size={14} aria-hidden />{L.marks}
                  </Button>
                  <Button size="sm" variant="ghost" onPress={() => void run(() => api.queueAdd(t.path, 0), L.queued)}>
                    <ListStart size={14} aria-hidden />{L.playNext}
                  </Button>
                  <Button size="sm" variant="secondary" onPress={() => void run(() => api.queueAdd(t.path), L.queued)} data-testid="booth-library-queue">
                    <ListEnd size={14} aria-hidden />{L.queue}
                  </Button>
                </span>
              </li>
            ))}
          </ul>
        )}
        {lib && lib.matches > (lib.tracks ?? []).length ? (
          <div className="flex flex-wrap items-center gap-3">
            <span className="text-xs text-[var(--muted)]">{fmt(L.shown, { n: (lib.tracks ?? []).length, total: lib.matches })}</span>
            <Button size="sm" variant="ghost" onPress={() => setLimit((n) => n + PAGE)}>{L.more}</Button>
          </div>
        ) : null}
      </Card.Content>
    </Card>
  );
  return (
    <div className="flex flex-col gap-4">
      <header>
        <h1 className="text-2xl font-black">{L.title}</h1>
        <p className="text-sm text-[var(--muted)]">{L.help}</p>
      </header>
      <PageTabs page="library" label={L.title} tab={tab || (lib && !folders.length ? "folders" : "tracks")} onTab={setTab} tabs={[
        { id: "tracks", label: T.tracks, content: tracks },
        { id: "categories", label: T.categories, content: <CategoriesCard categories={lib?.categories ?? []} onChanged={() => void load()} /> },
        { id: "folders", label: T.folders, content: <Folders folders={folders} lib={lib} run={run} /> },
      ]} />
      {marking ? <MarksEditor key={marking.path} track={marking} onClose={() => { setMarking(null); void load(); }} /> : null}
    </div>
  );
}

type Run = (f: () => Promise<unknown>, done?: string) => Promise<void>;

/** The folders the library comes from: add one (typed, or chosen in the window's dialog) or take one out. */
function Folders({ folders, lib, run }: { folders: string[]; lib: LibraryStatus | null; run: Run }) {
  const [path, setPath] = useState("");
  const canBrowse = !!window.cabinaPickFolder;
  const phone = useOnPhone();
  const add = async (p: string) => {
    if (!p.trim()) return;
    await run(() => api.setFolders([...folders, p.trim()]), B.saved);
    setPath("");
  };
  const browse = async () => {
    const chosen = await window.cabinaPickFolder?.();
    if (chosen) await add(chosen);
  };
  return (
    <Card>
      <Card.Header className="flex flex-row flex-wrap items-center gap-2">
        <Card.Title className="min-w-0 flex-1">{L.folders}</Card.Title>
        {lib ? (
          <span className="text-xs text-[var(--muted)]" data-testid="booth-library-counts">
            {lib.scanning ? fmt(L.scanning, { n: lib.scanned }) : fmt(L.counts, { total: lib.total, analyzed: lib.analyzed })}
          </span>
        ) : null}
        <Button size="sm" variant="ghost" isDisabled={!folders.length || lib?.scanning} onPress={() => void run(api.rescan)}>
          <RefreshCw size={14} aria-hidden />{L.rescan}
        </Button>
      </Card.Header>
      <Card.Content className="flex flex-col gap-3">
        {folders.length === 0 ? <p className="text-sm text-[var(--muted)]">{L.noFolders}</p> : (
          <ul className="flex flex-col gap-1" data-testid="booth-library-folders">
            {folders.map((f) => (
              <li key={f} className="flex items-center gap-2 rounded-lg bg-[var(--surface-secondary)] px-3 py-1.5">
                <FolderOpen size={14} aria-hidden className="shrink-0 text-[var(--muted)]" />
                <span className="min-w-0 flex-1 break-all text-sm">{f}</span>
                {phone ? null : <Button isIconOnly size="sm" variant="ghost" aria-label={L.removeFolder}
                  onPress={() => void run(() => api.setFolders(folders.filter((x) => x !== f)), B.saved)}>
                  <X size={14} aria-hidden />
                </Button>}
              </li>
            ))}
          </ul>
        )}
        {phone ? null : <form className="flex flex-wrap items-end gap-2" onSubmit={(e) => { e.preventDefault(); void add(path); }}>
          <TextField value={path} onChange={setPath} className="min-w-0 flex-1 basis-56">
            <Label className="text-xs">{L.folder}</Label>
            <Input placeholder={L.folderPlaceholder} spellCheck={false} data-testid="booth-library-folder" />
          </TextField>
          {canBrowse ? (
            <Button variant="secondary" onPress={() => void browse()}><FolderOpen size={14} aria-hidden />{L.browse}</Button>
          ) : null}
          <Button type="submit" variant="ghost" isDisabled={!path.trim()} data-testid="booth-library-add"><Plus size={14} aria-hidden />{L.add}</Button>
        </form>}
        {lib?.error ? <p className="break-words text-sm text-[var(--warning)]">{lib.error}</p> : null}
      </Card.Content>
    </Card>
  );
}
