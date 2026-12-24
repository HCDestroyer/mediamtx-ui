import { useEffect, useState } from "react";
import { Button, Card, Chip, Input, Label, SearchField, Spinner, TextField, toast, useOverlayState } from "@heroui/react";
import { ArrowDown, ArrowUp, Download, FileInput, ListEnd, ListStart, Pencil, Plus, Trash2, X } from "lucide-react";
import { api, listUrl, minutes, trackName, type ListTrack, type SavedList, type Track } from "./api";
import { ResponsiveOverlay } from "../components/ResponsiveOverlay";
import { ConfirmRemove } from "./ConfirmRemove";
import { PathField } from "./PathField";
import { B, errorText, fmt, useCanSave, usePoll } from "./common";
import { moved } from "./lists";
import { boothLists } from "../i18n/es/boothLists";

const L = boothLists.lists;

/** The saved lists: programmes to queue whole, by hand or from an event. */
export function ListsPage() {
  const canSave = useCanSave();
  const lists = usePoll(api.lists, 15000);
  const [editing, setEditing] = useState<SavedList | null>(null);
  const [importing, setImporting] = useState(false);
  const [removing, setRemoving] = useState<SavedList | null>(null);
  const run = async (f: () => Promise<unknown>, done?: string) => {
    try {
      await f();
      if (done) toast.success(done);
      lists.reload();
      return true;
    } catch (e) {
      toast.danger(B.failed, { description: errorText(e) });
      return false;
    }
  };
  const all = lists.data?.lists ?? [];
  if (editing) {
    return <ListEditor list={editing} onCancel={() => setEditing(null)}
      onSave={async (id, name, paths) => { if (await run(() => api.saveList(id, name, paths), L.saved)) setEditing(null); }} />;
  }
  return (
    <div className="flex flex-col gap-4">
      <header>
        <h1 className="text-2xl font-black">{L.title}</h1>
        <p className="text-sm text-[var(--muted)]">{L.help}</p>
      </header>
      <div className="flex flex-wrap gap-2">
        <Button variant="primary" onPress={() => setEditing({ id: "", name: "", length: 0, tracks: [] })} data-testid="booth-lists-add">
          <Plus size={14} aria-hidden />{L.add}
        </Button>
        <Button variant="secondary" onPress={() => setImporting(true)} data-testid="booth-lists-import"><FileInput size={14} aria-hidden />{L.import}</Button>
      </div>
      <Card>
        <Card.Content>
          {!lists.data ? <Spinner aria-label={B.loading} /> : all.length === 0 ? <p className="text-sm text-[var(--muted)]">{L.none}</p> : (
            <ul className="flex flex-col divide-y divide-[var(--border)]" data-testid="booth-lists">
              {all.map((l) => {
                const missing = l.tracks.filter((t) => t.missing).length;
                return (
                  <li key={l.id} className="flex flex-wrap items-center gap-x-3 gap-y-2 py-3">
                    <span className="flex min-w-0 flex-1 basis-56 flex-col">
                      <span className="break-words text-sm font-semibold">{l.name}</span>
                      <span className="flex flex-wrap items-center gap-2 text-xs text-[var(--muted)]">
                        {countText(l.tracks.length, l.length)}
                        {missing ? <Chip size="sm" color="warning">{missing === 1 ? L.missingOne : fmt(L.missing, { n: missing })}</Chip> : null}
                      </span>
                    </span>
                    <span className="flex flex-wrap items-center gap-1">
                      <Button size="sm" variant="ghost" isDisabled={!l.tracks.length} onPress={() => void run(() => api.queueList(l.id, true), L.queued)}>
                        <ListStart size={14} aria-hidden />{L.next}
                      </Button>
                      <Button size="sm" variant="secondary" isDisabled={!l.tracks.length} onPress={() => void run(() => api.queueList(l.id, false), L.queued)} data-testid="booth-lists-queue">
                        <ListEnd size={14} aria-hidden />{L.queue}
                      </Button>
                      <Button isIconOnly size="sm" variant="ghost" aria-label={L.edit} onPress={() => setEditing(l)}><Pencil size={14} aria-hidden /></Button>
                      {!canSave ? null : <Button isIconOnly size="sm" variant="ghost" aria-label={L.download} onPress={() => { window.location.href = listUrl(l.id); }}><Download size={14} aria-hidden /></Button>}
                      <Button isIconOnly size="sm" variant="ghost" aria-label={L.remove} onPress={() => setRemoving(l)}><Trash2 size={14} aria-hidden /></Button>
                    </span>
                  </li>
                );
              })}
            </ul>
          )}
        </Card.Content>
      </Card>
      {importing ? <ImportDialog onClose={() => setImporting(false)} onImport={(path) => run(() => api.importList(path), L.imported)} /> : null}
      {removing ? (
        <ConfirmRemove title={L.removeTitle} text={fmt(L.removeText, { name: removing.name })} action={L.remove}
          onConfirm={() => void run(() => api.deleteList(removing.id))} onClose={() => setRemoving(null)} />
      ) : null}
    </div>
  );
}

function countText(n: number, secs: number): string {
  return fmt(n === 1 ? L.countOne : L.count, { n, time: minutes(secs) });
}

function ImportDialog({ onImport, onClose }: { onImport: (path: string) => Promise<boolean>; onClose: () => void }) {
  const [path, setPath] = useState("");
  const state = useOverlayState({ defaultOpen: true, onOpenChange: (open) => { if (!open) onClose(); } });
  return (
    <ResponsiveOverlay state={state} title={L.importTitle} footer={
      <>
        <Button variant="ghost" onPress={() => state.close()}>{B.cancel}</Button>
        <Button variant="primary" isDisabled={!path.trim()} onPress={() => void onImport(path).then((ok) => { if (ok) state.close(); })}>{L.import}</Button>
      </>
    }>
      <div className="flex flex-col gap-2">
        <PathField label={L.importFile} value={path} onChange={setPath} testId="booth-lists-import-path" />
        <p className="text-xs text-[var(--muted)]">{L.importHelp}</p>
      </div>
    </ResponsiveOverlay>
  );
}

type EditorProps = { list: SavedList; onSave: (id: string, name: string, paths: string[]) => Promise<void>; onCancel: () => void };

function ListEditor({ list, onSave, onCancel }: EditorProps) {
  const [name, setName] = useState(list.name);
  const [tracks, setTracks] = useState<ListTrack[]>(list.tracks);
  const [file, setFile] = useState("");
  const [busy, setBusy] = useState(false);
  const add = (t: ListTrack) => setTracks((l) => [...l, t]);
  const length = tracks.reduce((n, t) => n + t.duration, 0);
  return (
    <div className="flex flex-col gap-4">
      <h1 className="text-2xl font-black">{list.id ? list.name : L.add}</h1>
      <Card>
        <Card.Content className="flex flex-col gap-4">
          <TextField value={name} onChange={setName} className="max-w-xl">
            <Label className="text-xs">{L.name}</Label>
            <Input placeholder={L.namePlaceholder} data-testid="booth-list-name" />
          </TextField>
          <div className="flex flex-col gap-1">
            <span className="flex flex-wrap items-baseline gap-2 text-xs font-semibold">
              {L.tracks}<span className="font-normal text-[var(--muted)]">{countText(tracks.length, length)}</span>
            </span>
            {tracks.length === 0 ? <p className="text-sm text-[var(--muted)]">{L.empty}</p> : (
              <ol className="flex flex-col divide-y divide-[var(--border)]" data-testid="booth-list-tracks">
                {tracks.map((t, i) => (
                  <li key={`${i}-${t.path}`} className="flex items-center gap-2 py-1.5">
                    <span className="w-6 shrink-0 text-right text-xs tabular-nums text-[var(--muted)]">{i + 1}</span>
                    <span className="flex min-w-0 flex-1 flex-col">
                      <span className="break-words text-sm">{trackName(t)}</span>
                      <span className={`text-xs ${t.missing ? "text-[var(--warning)]" : "text-[var(--muted)]"}`}>{t.missing ? L.gone : t.duration ? minutes(t.duration) : ""}</span>
                    </span>
                    <span className="flex shrink-0 gap-1">
                      <Button isIconOnly size="sm" variant="ghost" aria-label={L.up} isDisabled={i === 0} onPress={() => setTracks((l) => moved(l, i, i - 1))}><ArrowUp size={14} aria-hidden /></Button>
                      <Button isIconOnly size="sm" variant="ghost" aria-label={L.down} isDisabled={i === tracks.length - 1} onPress={() => setTracks((l) => moved(l, i, i + 1))}><ArrowDown size={14} aria-hidden /></Button>
                      <Button isIconOnly size="sm" variant="ghost" aria-label={fmt(L.removeTrack, { name: trackName(t) })} onPress={() => setTracks((l) => l.filter((_, j) => j !== i))}><X size={14} aria-hidden /></Button>
                    </span>
                  </li>
                ))}
              </ol>
            )}
          </div>
          <LibraryPicker onPick={add} />
          <div className="flex flex-wrap items-end gap-2">
            <div className="min-w-0 flex-1 basis-56"><PathField label={L.file} value={file} onChange={setFile} testId="booth-list-file" /></div>
            <Button variant="ghost" isDisabled={!file.trim()} onPress={() => { add({ path: file.trim(), duration: 0 }); setFile(""); }}><Plus size={14} aria-hidden />{L.addFile}</Button>
          </div>
          <div className="flex flex-wrap gap-2">
            <Button variant="primary" isPending={busy} isDisabled={!name.trim()} data-testid="booth-list-save"
              onPress={() => { setBusy(true); void onSave(list.id, name, tracks.map((t) => t.path)).finally(() => setBusy(false)); }}>{L.save}</Button>
            <Button variant="ghost" onPress={onCancel}>{B.cancel}</Button>
          </div>
        </Card.Content>
      </Card>
    </div>
  );
}

/** Searches the library and adds a track with a press. */
function LibraryPicker({ onPick }: { onPick: (t: Track) => void }) {
  const [q, setQ] = useState("");
  const [found, setFound] = useState<Track[] | null>(null);
  useEffect(() => {
    if (!q.trim()) {
      setFound(null);
      return;
    }
    let stale = false;
    const t = setTimeout(() => void api.library(q, 20).then((l) => { if (!stale) setFound(l.tracks ?? []); }, () => undefined), 200);
    return () => { stale = true; clearTimeout(t); };
  }, [q]);
  return (
    <div className="flex flex-col gap-2">
      <SearchField value={q} onChange={setQ} className="w-full min-w-0">
        <Label className="text-xs">{L.fromLibrary}</Label>
        <SearchField.Group>
          <SearchField.SearchIcon />
          <SearchField.Input placeholder={L.searchPlaceholder} data-testid="booth-list-search" />
          <SearchField.ClearButton />
        </SearchField.Group>
      </SearchField>
      {found && found.length === 0 ? <p className="text-xs text-[var(--muted)]">{L.noMatches}</p> : null}
      {found?.length ? (
        <ul className="flex flex-col rounded-xl bg-[var(--surface-secondary)] p-1" data-testid="booth-list-found">
          {found.map((t) => (
            <li key={t.path} className="flex items-center gap-2 px-2 py-1">
              <span className="min-w-0 flex-1 break-words text-sm">{trackName(t)}</span>
              <span className="shrink-0 text-xs tabular-nums text-[var(--muted)]">{minutes(t.duration)}</span>
              <Button isIconOnly size="sm" variant="ghost" aria-label={fmt(L.addTrack, { name: trackName(t) })} onPress={() => onPick(t)}><Plus size={14} aria-hidden /></Button>
            </li>
          ))}
        </ul>
      ) : null}
    </div>
  );
}
