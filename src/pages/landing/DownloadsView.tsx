import { useCallback, useRef, useState } from "react";
import { Alert, Button, Chip, Input, Label, ListBox, Modal, Select, TextField, buttonVariants, toast, useOverlayState } from "@heroui/react";
import { ArrowDown, ArrowUp, ChevronDown, Copy, Download as DownloadIcon, ExternalLink, FileUp, Pencil, Plus, Trash2 } from "lucide-react";
import {
  INSTALLER_KINDS, MAX_INSTALLER, blankDownload, fileSize, move, same, versionInName, withReleases, type LandingApi,
} from "../../core/agent/landing";
import type { Download, DownloadProduct, Release } from "../../core/landing/types";
import { copyText } from "../../core/clipboard";
import { RowMenu } from "../../components/RowMenu";
import { EmptyView, ErrorView, LoadingView, problemOf } from "../../components/StateViews";
import { SwitchField, WhyDisabled } from "../../components/SwitchField";
import { fmt } from "../../i18n/es";
import { Confirm, IconSelect, ICONS, StringList, T, Text, dateTime, errorText, useLeaveGuard, useLoad } from "./common";
import { SaveBar } from "./ContentView";

const D = T.downloads;
const PRODUCTS: DownloadProduct[] = ["play", "radio", "enlace", "estudio"];
const VERSION = /^[0-9][0-9A-Za-z.+-]{0,30}$/;

function DownloadForm({ item, set }: { item: Download; set: (d: Download) => void }) {
  return (
    <div className="flex min-w-0 flex-col gap-4">
      <div className="grid min-w-0 gap-4 md:grid-cols-3">
        <Text label={D.name} value={item.name} onChange={(name) => set({ ...item, name })} invalid={!item.name.trim()} testId="landing-download-name" />
        <Select selectedKey={item.product} onSelectionChange={(k) => k != null && set({ ...item, product: String(k) as DownloadProduct })} aria-label={D.product} className="min-w-0">
          <Label>{D.product}</Label>
          <Select.Trigger><Select.Value /><Select.Indicator /></Select.Trigger>
          <Select.Popover>
            <ListBox>
              {PRODUCTS.map((p) => <ListBox.Item key={p} id={p} textValue={D.products[p]}>{D.products[p]}<ListBox.ItemIndicator /></ListBox.Item>)}
            </ListBox>
          </Select.Popover>
        </Select>
        <IconSelect value={item.icon} onChange={(icon) => set({ ...item, icon })} />
      </div>
      <Text label={D.text} value={item.text} onChange={(text) => set({ ...item, text })} rows={2} />
      <StringList label={D.steps} items={item.steps} onChange={(steps) => set({ ...item, steps })} addLabel={D.addStep} itemLabel={D.step} />
      <Text label={D.note} value={item.note} onChange={(note) => set({ ...item, note })} help={D.noteHelp} rows={2} />
      <SwitchField label={D.active} help={D.activeHelp} isSelected={item.active} onChange={(active) => set({ ...item, active })} />
    </div>
  );
}

/** Asks for the version of a picked file and sends it. */
function UploadDialog({ item, file, onClose, onSend }: { item: Download; file: File; onClose: () => void; onSend: (version: string) => Promise<void> }) {
  const [version, setVersion] = useState(() => versionInName(file.name));
  const [busy, setBusy] = useState(false);
  const good = VERSION.test(version.trim());
  const replaces = item.releases.some((r) => r.version === version.trim());
  const send = async () => {
    setBusy(true);
    try {
      await onSend(version.trim());
    } finally {
      setBusy(false);
    }
  };
  return (
    <Modal.Backdrop isOpen onOpenChange={(open) => { if (!open && !busy) onClose(); }}>
      <Modal.Container size="md">
        <Modal.Dialog data-testid="landing-upload-dialog">
          <Modal.CloseTrigger aria-label={T.close} />
          <Modal.Header><Modal.Heading>{fmt(D.uploadTitle, { name: item.name })}</Modal.Heading></Modal.Header>
          <Modal.Body className="flex flex-col gap-4">
            <p className="break-all text-sm"><span className="font-medium">{file.name}</span> <span className="text-[var(--muted)]">· {fileSize(file.size)}</span></p>
            <TextField value={version} onChange={setVersion} isInvalid={!good} className="min-w-0">
              <Label>{D.version}</Label>
              <Input fullWidth autoCapitalize="none" autoCorrect="off" spellCheck={false} placeholder="1.2.3" data-testid="landing-upload-version" />
              <p className="text-xs text-[var(--muted)]">{D.versionHelp}</p>
            </TextField>
            {replaces ? <Alert status="warning"><Alert.Indicator /><Alert.Content><Alert.Description>{fmt(D.replaces, { version: version.trim() })}</Alert.Description></Alert.Content></Alert> : null}
            {busy ? <p role="status" className="text-sm text-[var(--muted)]">{D.sending}</p> : null}
          </Modal.Body>
          <Modal.Footer>
            <Button variant="ghost" onPress={onClose} isDisabled={busy}>{D.cancel}</Button>
            <Button variant="primary" isPending={busy} isDisabled={!good} onPress={() => void send()} data-testid="landing-upload-send"><FileUp size={16} aria-hidden /> {D.publish}</Button>
          </Modal.Footer>
        </Modal.Dialog>
      </Modal.Container>
    </Modal.Backdrop>
  );
}

function Versions({ api, item, saved, onPick, onRemove }: { api: LandingApi; item: Download; saved: boolean; onPick: (f: File) => void; onRemove: (r: Release) => void }) {
  const file = useRef<HTMLInputElement>(null);
  const link = api.downloadUrl(item.id);
  return (
    <section className="flex min-w-0 flex-col gap-3 rounded-xl bg-[var(--surface-secondary)] p-4" data-testid="landing-releases">
      <div className="flex flex-wrap items-center gap-2">
        <h3 className="mr-auto font-semibold">{D.versions}</h3>
        {/* native: hidden file picker opened from a HeroUI Button; HeroUI has no file trigger */}
        <input ref={file} type="file" accept={INSTALLER_KINDS.map((k) => `.${k}`).join(",")} className="hidden"
          onChange={(e) => { const f = e.target.files?.[0]; if (f) onPick(f); e.target.value = ""; }} data-testid="landing-release-file" />
        <Button size="sm" variant="primary" isDisabled={!saved} onPress={() => file.current?.click()}><FileUp size={15} aria-hidden /> {D.upload}</Button>
      </div>
      {!saved ? <WhyDisabled reason={D.saveFirst} /> : null}
      {item.releases.length === 0 ? <p className="text-sm text-[var(--muted)]">{D.noVersions}</p> : (
        <ul className="flex min-w-0 flex-col divide-y divide-[var(--border)]">
          {item.releases.map((r, i) => (
            <li key={r.version} className="flex min-w-0 items-center gap-2 py-2">
              <div className="flex min-w-0 flex-1 flex-col">
                <span className="flex flex-wrap items-center gap-2 font-medium tabular-nums">{r.version}{i === 0 ? <Chip size="sm" variant="soft" color="success">{D.latest}</Chip> : null}</span>
                <span className="break-all text-xs text-[var(--muted)]">{r.file} · {fileSize(r.size)} · {dateTime(r.at)}</span>
              </div>
              <RowMenu label={fmt(D.versionMenu, { version: r.version })} actions={[
                { id: "get", label: D.get, icon: DownloadIcon, onAction: () => window.open(api.downloadUrl(r.file), "_blank", "noreferrer") },
                { id: "remove", label: D.removeVersion, icon: Trash2, danger: true, onAction: () => onRemove(r) },
              ]} />
            </li>
          ))}
        </ul>
      )}
      {item.releases.length > 0 ? (
        <div className="flex min-w-0 items-center gap-2 border-t border-[var(--border)] pt-3">
          <span className="flex min-w-0 flex-1 flex-col">
            <span className="text-xs text-[var(--muted)]">{D.link}</span>
            <span className="break-all text-sm">{link}</span>
          </span>
          <Button isIconOnly size="sm" variant="ghost" aria-label={D.copyLink}
            onPress={() => void copyText(link).then((ok) => (ok ? toast.success(D.copied) : toast.danger(T.failed)))}><Copy size={15} aria-hidden /></Button>
        </div>
      ) : null}
    </section>
  );
}

/** The apps people download from the site: their texts are saved together; each version is published when it is uploaded. */
export function DownloadsView({ api }: { api: LandingApi }) {
  const { data, error, reload } = useLoad(useCallback(() => api.downloads(), [api]));
  const [saved, setSaved] = useState<Download[] | null>(null);
  const [draft, setDraft] = useState<Download[] | null>(null);
  const [open, setOpen] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  const [picked, setPicked] = useState<{ id: string; file: File } | null>(null);
  const [target, setTarget] = useState<{ id: string; release?: Release } | null>(null);
  const del = useOverlayState();
  const delVersion = useOverlayState();
  const base = saved ?? data;
  const list = draft ?? base;
  const dirty = Boolean(draft && base && !same(draft, base));
  useLeaveGuard(dirty);
  if (error && !data) return <ErrorView title={T.failed} problem={problemOf(error)} onRetry={reload} />;
  if (!list || !base) return <LoadingView label={T.loading} rows={4} />;

  const unnamed = list.some((d) => !d.name.trim());
  const set = (d: Download) => setDraft(list.map((x) => (x.id === d.id ? d : x)));
  const add = () => {
    const d = blankDownload(list);
    setDraft([...list, d]);
    setOpen(d.id);
  };
  // The versions change on the server at once: they go into both copies without touching what is being written.
  const released = (d: Download) => {
    setSaved(withReleases(base, d));
    if (draft) setDraft(withReleases(draft, d));
  };
  const save = async () => {
    setBusy(true);
    try {
      setSaved(await api.saveDownloads(list));
      setDraft(null);
      toast.success(T.saved);
    } catch (e) {
      toast.danger(T.failed, { description: errorText(e) });
    } finally {
      setBusy(false);
    }
  };
  const pick = (id: string, file: File) => {
    if (file.size > MAX_INSTALLER) toast.danger(D.tooBig, { description: file.name });
    else setPicked({ id, file });
  };
  const publish = async (version: string) => {
    if (!picked) return;
    try {
      released(await api.uploadRelease(picked.id, version, picked.file));
      toast.success(D.uploaded);
      setPicked(null);
    } catch (e) {
      toast.danger(T.failed, { description: errorText(e) });
    }
  };
  const removeVersion = async () => {
    if (!target?.release) return;
    try {
      released(await api.removeRelease(target.id, target.release.version));
      toast.success(D.versionRemoved);
    } catch (e) {
      toast.danger(T.failed, { description: errorText(e) });
    }
  };
  const nameOf = (id?: string) => list.find((d) => d.id === id)?.name || D.untitled;
  const pickedItem = picked ? base.find((d) => d.id === picked.id) : undefined;

  return (
    <section className="flex min-w-0 flex-col gap-4">
      <SaveBar dirty={dirty} busy={busy} canSave={!unnamed} onSave={() => void save()} onDiscard={() => setDraft(null)}>
        <a href={`${api.siteUrl}#descargas`} target="_blank" rel="noreferrer" className={`${buttonVariants({ variant: "ghost", size: "sm" })} inline-flex items-center gap-1.5`}>
          <ExternalLink size={15} aria-hidden /> {T.viewSite}
        </a>
        <Button size="sm" variant="secondary" onPress={add} data-testid="landing-download-add"><Plus size={15} aria-hidden /> {D.add}</Button>
      </SaveBar>
      {unnamed ? <WhyDisabled reason={D.noName} /> : null}
      {list.length === 0 ? <EmptyView icon={DownloadIcon} title={D.empty} text={D.emptyHint} /> : null}
      <ul className="flex min-w-0 flex-col gap-3" data-testid="landing-downloads">
        {list.map((d, i) => {
          const isOpen = open === d.id;
          const label = d.name || D.untitled;
          const last = d.releases[0];
          const I = ICONS[d.icon] ?? DownloadIcon;
          return (
            <li key={d.id} className="min-w-0 rounded-2xl border border-[var(--border)] bg-[var(--surface)]" data-testid={`landing-download-${d.id}`}>
              <div className="flex min-w-0 flex-wrap items-center gap-x-2 gap-y-1 px-3 py-2.5">
                <Button aria-expanded={isOpen} onPress={() => setOpen(isOpen ? null : d.id)}
                  className="plain flex min-w-0 flex-1 basis-48 items-center gap-2 rounded-xl px-1 py-1 text-left hover:bg-[var(--surface-secondary)]">
                  <ChevronDown size={16} aria-hidden className={`shrink-0 transition-transform ${isOpen ? "" : "-rotate-90"}`} />
                  <I size={18} aria-hidden className="shrink-0 text-[var(--muted)]" />
                  <span className="flex min-w-0 flex-col">
                    <span className="truncate font-semibold">{label}</span>
                    <span className="truncate text-xs text-[var(--muted)]">{D.products[d.product]} · {last ? fmt(D.versionOf, { version: last.version, size: fileSize(last.size) }) : D.onRequest}</span>
                  </span>
                </Button>
                {!d.active ? <Chip size="sm" variant="soft" color="warning">{D.hidden}</Chip> : null}
                <span className="ml-auto flex items-center">
                  <Button isIconOnly size="sm" variant="ghost" aria-label={`${T.list.up}: ${label}`} isDisabled={i === 0} onPress={() => setDraft(move(list, i, -1))}><ArrowUp size={15} aria-hidden /></Button>
                  <Button isIconOnly size="sm" variant="ghost" aria-label={`${T.list.down}: ${label}`} isDisabled={i === list.length - 1} onPress={() => setDraft(move(list, i, 1))}><ArrowDown size={15} aria-hidden /></Button>
                  <RowMenu label={fmt(D.menu, { name: label })} actions={[
                    { id: "edit", label: D.edit, icon: Pencil, onAction: () => setOpen(d.id) },
                    { id: "remove", label: D.remove, icon: Trash2, danger: true, onAction: () => { setTarget({ id: d.id }); del.open(); } },
                  ]} />
                </span>
              </div>
              {isOpen ? (
                <div className="grid min-w-0 gap-5 border-t border-[var(--border)] p-4 xl:grid-cols-2 xl:items-start">
                  <DownloadForm item={d} set={set} />
                  <Versions api={api} item={d} saved={base.some((x) => x.id === d.id)} onPick={(f) => pick(d.id, f)}
                    onRemove={(release) => { setTarget({ id: d.id, release }); delVersion.open(); }} />
                </div>
              ) : null}
            </li>
          );
        })}
      </ul>
      {picked && pickedItem ? <UploadDialog key={picked.file.name} item={pickedItem} file={picked.file} onClose={() => setPicked(null)} onSend={publish} /> : null}
      <Confirm state={del} danger title={fmt(D.removeTitle, { name: nameOf(target?.id) })} body={D.removeText} action={D.remove}
        onConfirm={() => target && setDraft(list.filter((d) => d.id !== target.id))} />
      <Confirm state={delVersion} danger title={fmt(D.removeVersionTitle, { name: nameOf(target?.id), version: target?.release?.version ?? "" })} body={D.removeVersionText} action={D.removeVersion}
        onConfirm={() => void removeVersion()} />
    </section>
  );
}
