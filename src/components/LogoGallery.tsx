import { useCallback, useEffect, useMemo, useRef, useState, type DragEvent, type ReactNode } from "react";
import { Button, Checkbox, Chip, Input, Label, SearchField, Spinner, TextField, ToggleButton, toast, useOverlayState } from "@heroui/react";
import { Check, Copy, ImageOff, ImagePlus, Moon, Pencil, Sparkles, Sun, Trash2, Upload, Wand2 } from "lucide-react";
import type { AutoLogoReport, IptvApi, IptvChannel, IptvLogo } from "../core/agent/iptv";
import { logoSrc } from "../core/agent/iptv";
import { copyText } from "../core/clipboard";
import { mostAlike } from "../core/agent/similar";
import { fmt, t } from "../i18n/es";
import { Choice } from "./Choice";
import { ResponsiveOverlay } from "./ResponsiveOverlay";
import { RowMenu } from "./RowMenu";
import { StickyBar } from "./StickyBar";
import { SwitchField } from "./SwitchField";

const L = t.iptv.logos;
const ACCEPT = "image/png,image/jpeg,image/webp";
const MAX_BYTES = 512 * 1024;
const TEMPLATE_KEY = "nodo.logoGallery.template";

/** Reads picked or dropped files as data: URLs, leaving out what the gallery would refuse anyway. */
async function readPictures(files: FileList | File[]): Promise<{ ok: Array<{ name: string; data: string }>; skipped: string[] }> {
  const ok: Array<{ name: string; data: string }> = [];
  const skipped: string[] = [];
  for (const f of Array.from(files).slice(0, 40)) {
    if (!ACCEPT.split(",").includes(f.type) || f.size > MAX_BYTES) {
      skipped.push(f.name);
      continue;
    }
    const data = await new Promise<string>((resolve, reject) => {
      const r = new FileReader();
      r.onload = () => resolve(String(r.result));
      r.onerror = () => reject(r.error);
      r.readAsDataURL(f);
    });
    ok.push({ name: f.name, data });
  }
  return { ok, skipped };
}

/** Uploads pictures and says how it went; returns the logos stored. */
async function uploadPictures(api: IptvApi, files: FileList | File[]): Promise<IptvLogo[]> {
  const { ok, skipped } = await readPictures(files);
  if (skipped.length) toast.warning(fmt(L.skipped, { n: skipped.length }), { description: skipped.slice(0, 4).join(", ") });
  if (!ok.length) return [];
  const res = await api.uploadLogos(ok);
  const stored = res.flatMap((x) => (x.logo ? [x.logo] : []));
  const bad = res.filter((x) => x.error);
  if (stored.length) toast.success(fmt(L.uploaded, { n: stored.length }));
  if (bad.length) toast.danger(fmt(L.refused, { n: bad.length }), { description: bad.slice(0, 3).map((b) => b.name).join(", ") });
  return stored;
}

/** The picture of a logo on the chosen background, so a white logo is checked on dark and a dark one on light. */
function LogoTile({ logo, dark, size = 64 }: { logo: string; dark: boolean; size?: number }) {
  return (
    <span className={`grid shrink-0 place-items-center overflow-hidden rounded-xl border border-[var(--border)] p-2 ${dark ? "bg-[#141821]" : "bg-white"}`}
      style={{ width: size, height: size }}>
      <img src={logoSrc(logo)} alt="" loading="lazy" className="size-full object-contain" />
    </span>
  );
}

function BgSwitch({ dark, onChange }: { dark: boolean; onChange: (v: boolean) => void }) {
  return (
    <Choice aria-label={L.background} value={dark ? "dark" : "light"} onChange={(v) => onChange(v === "dark")} isDetached
      className="flex gap-1 rounded-xl bg-[var(--surface-secondary)] p-1">
      {[false, true].map((d) => (
        <ToggleButton key={String(d)} id={d ? "dark" : "light"}
          className={`plain flex items-center gap-1.5 rounded-lg px-2.5 py-1.5 text-xs font-semibold ${dark === d
            ? "bg-[var(--surface)] text-[var(--foreground)] shadow-sm" : "text-[var(--muted)]"}`}>
          {d ? <Moon size={13} aria-hidden /> : <Sun size={13} aria-hidden />}{d ? L.dark : L.light}
        </ToggleButton>
      ))}
    </Choice>
  );
}

/** A dashed area that takes dropped pictures, or opens the file picker on click. */
function DropZone({ onFiles, compact, children }: { onFiles: (f: FileList) => void; compact?: boolean; children?: ReactNode }) {
  const input = useRef<HTMLInputElement>(null);
  const [over, setOver] = useState(false);
  const drop = (e: DragEvent) => {
    e.preventDefault();
    setOver(false);
    if (e.dataTransfer.files.length) onFiles(e.dataTransfer.files);
  };
  return (
    <div onDragOver={(e) => { e.preventDefault(); setOver(true); }} onDragLeave={() => setOver(false)} onDrop={drop}
      className={`flex flex-col items-center justify-center gap-2 rounded-2xl border-2 border-dashed text-center transition-colors ${over
        ? "border-[var(--accent)] bg-[color-mix(in_oklab,var(--accent)_8%,var(--surface))]" : "border-[var(--border)] bg-[var(--surface)]"} ${compact ? "px-4 py-4" : "px-6 py-10"}`}
      data-testid="logo-drop">
      {/* native: hidden file picker opened from a HeroUI Button; HeroUI has no file trigger */}
      <input ref={input} type="file" accept={ACCEPT} multiple hidden onChange={(e) => { if (e.target.files?.length) onFiles(e.target.files); e.target.value = ""; }} />
      {children}
      <Button size="sm" variant="secondary" onPress={() => input.current?.click()}><Upload size={14} aria-hidden /> {L.pick}</Button>
      <p className="text-xs text-[var(--muted)]">{L.dropHelp}</p>
    </div>
  );
}

/**
 * The gallery: upload (one or many, by drop or picker), search, rename, delete, check on light and dark, and give the
 * channels their logos automatically, from the gallery's names or from an outside gallery brought in once.
 */
export function LogosSection({ api, channels, onChange }: { api: IptvApi; channels: IptvChannel[]; onChange: () => void }) {
  const [logos, setLogos] = useState<IptvLogo[] | null>(null);
  const [query, setQuery] = useState("");
  const [onlyUnused, setOnlyUnused] = useState(false);
  const [dark, setDark] = useState(false);
  const [renaming, setRenaming] = useState<IptvLogo | null>(null);
  const [uploading, setUploading] = useState(false);
  const [giving, setGiving] = useState<IptvChannel | null>(null);
  const [saving, setSaving] = useState<string | null>(null);
  const [missingShown, setMissingShown] = useState(60);
  const autoState = useOverlayState();
  const chooserState = useOverlayState();

  const load = useCallback(async () => {
    try {
      setLogos(await api.logos());
    } catch {
      setLogos([]);
    }
  }, [api]);
  useEffect(() => { void load(); }, [load]);

  const upload = async (files: FileList) => {
    setUploading(true);
    try {
      if ((await uploadPictures(api, files)).length) await load();
    } catch {
      toast.danger(L.failed);
    } finally {
      setUploading(false);
    }
  };
  const give = async (ch: IptvChannel, l: IptvLogo) => {
    chooserState.close();
    setSaving(ch.serviceId);
    try {
      await api.saveChannel({ serviceId: ch.serviceId, streamId: ch.streamId, categoryId: ch.categoryId, epgId: ch.epgId, logo: l.path });
      toast.success(fmt(L.given, { channel: ch.name }));
      await load();
      onChange();
    } catch {
      toast.danger(L.failed);
    } finally {
      setSaving(null);
    }
  };
  const remove = async (l: IptvLogo) => {
    try {
      await api.deleteLogo(l.id);
      toast.success(l.used ? fmt(L.removedUsed, { n: l.used }) : L.removed);
      await load();
      if (l.used) onChange();
    } catch {
      toast.danger(L.failed);
    }
  };

  const withLogo = channels.filter((c) => c.logo).length;
  const shown = (logos ?? []).filter((l) => (!onlyUnused || l.used === 0) && l.name.toLowerCase().includes(query.trim().toLowerCase()));
  const missing = channels.filter((c) => !c.logo && !c.hidden);

  return (
    <div className="flex flex-col gap-4" data-testid="iptv-logos">
      <div className="grid gap-3 [grid-template-columns:repeat(auto-fill,minmax(11rem,1fr))]">
        <Stat label={L.inGallery} value={logos?.length ?? <Spinner size="sm" />} />
        <Stat label={L.coverage} value={channels.length ? `${withLogo}/${channels.length}` : "0"} tone={missing.length ? "warning" : "success"} />
        <Stat label={L.unused} value={(logos ?? []).filter((l) => l.used === 0).length} />
      </div>

      <StickyBar label={L.search}>
        <div className="flex flex-wrap items-center gap-2">
          <SearchField value={query} onChange={setQuery} aria-label={L.search} className="w-full min-w-0 sm:w-64">
            <SearchField.Group>
              <SearchField.SearchIcon />
              <SearchField.Input placeholder={L.search} />
              <SearchField.ClearButton />
            </SearchField.Group>
          </SearchField>
          <SwitchField label={L.onlyUnused} isSelected={onlyUnused} onChange={setOnlyUnused} />
          <span className="ml-auto flex flex-wrap items-center gap-2">
            <BgSwitch dark={dark} onChange={setDark} />
            <Button size="sm" variant="primary" onPress={autoState.open}><Wand2 size={14} aria-hidden /> {L.auto}</Button>
          </span>
        </div>
      </StickyBar>

      {uploading ? <p className="flex items-center gap-2 text-sm" role="status"><Spinner size="sm" /> {L.uploading}</p> : null}
      {logos === null ? <p className="flex items-center gap-2 text-sm text-[var(--muted)]" role="status"><Spinner size="sm" /> {L.loading}</p> : null}
      <DropZone onFiles={(f) => void upload(f)} compact={(logos?.length ?? 0) > 0}>
        {logos !== null && logos.length === 0 ? (
          <>
            <ImagePlus size={28} aria-hidden className="text-[var(--muted)]" />
            <p className="font-semibold">{L.empty}</p>
            <p className="max-w-md text-sm text-[var(--muted)]">{L.emptyHelp}</p>
          </>
        ) : null}
      </DropZone>

      {shown.length ? (
        <ul className="grid gap-3 [grid-template-columns:repeat(auto-fill,minmax(9.5rem,1fr))]" data-testid="logo-grid">
          {shown.map((l) => (
            <li key={l.id} className="flex flex-col gap-2 rounded-2xl border border-[var(--border)] bg-[var(--surface)] p-3" data-testid={`logo-${l.id}`}>
              <div className="flex items-start justify-between gap-1">
                <LogoTile logo={l.path} dark={dark} size={72} />
                <RowMenu label={fmt(L.more, { name: l.name })} actions={[
                  { id: "rename", label: L.rename, icon: Pencil, onAction: () => setRenaming(l) },
                  { id: "copy", label: L.copy, icon: Copy, onAction: () => void copyText(logoSrc(l.path)).then((ok) => ok && toast.success(L.copied)) },
                  { id: "remove", label: L.remove, icon: Trash2, danger: true, onAction: () => void remove(l) },
                ]} />
              </div>
              <p className="truncate text-sm font-semibold" title={l.name}>{l.name}</p>
              <div className="flex flex-wrap items-center gap-1.5 text-xs text-[var(--muted)]">
                <span>{Math.max(1, Math.round(l.size / 1024))} KB</span>
                {l.used ? <Chip size="sm" variant="soft" color="success">{fmt(L.usedBy, { n: l.used })}</Chip> : <Chip size="sm" variant="soft">{L.notUsed}</Chip>}
              </div>
            </li>
          ))}
        </ul>
      ) : logos && logos.length ? <p className="text-sm text-[var(--muted)]">{L.noMatch}</p> : null}

      {missing.length ? (
        <section className="flex flex-col gap-2 rounded-2xl border border-[var(--border)] bg-[var(--surface)] p-4">
          <div className="flex flex-wrap items-center gap-2">
            <ImageOff size={16} aria-hidden className="text-[var(--warning)]" />
            <h3 className="font-semibold">{fmt(L.missingTitle, { n: missing.length })}</h3>
          </div>
          <p className="text-xs text-[var(--muted)]">{L.missingHelp}</p>
          <ul className="flex flex-wrap gap-1.5" data-testid="logo-missing">
            {missing.slice(0, missingShown).map((c) => (
              <li key={c.serviceId}>
                <Button size="sm" variant="secondary" isPending={saving === c.serviceId} isDisabled={saving !== null || !logos?.length}
                  aria-label={fmt(L.giveTo, { name: c.name })} onPress={() => { setGiving(c); chooserState.open(); }}>
                  <ImagePlus size={12} aria-hidden /> <span className="break-words">{c.name}</span>
                </Button>
              </li>
            ))}
          </ul>
          {missing.length > missingShown ? (
            <Button size="sm" variant="ghost" className="self-start" onPress={() => setMissingShown(missingShown + 60)}>{fmt(L.moreMissing, { n: missing.length - missingShown })}</Button>
          ) : null}
        </section>
      ) : null}

      {renaming ? <RenameLogo key={renaming.id} logo={renaming} onClose={() => setRenaming(null)} onSave={async (name) => {
        try { await api.renameLogo(renaming.id, name); setRenaming(null); await load(); } catch { toast.danger(L.failed); }
      }} /> : null}
      {chooserState.isOpen && giving ? (
        <LogoChooser state={chooserState} api={api} name={giving.name} value="" logos={logos} reload={load} onPick={(l) => void give(giving, l)} />
      ) : null}
      {autoState.isOpen ? <AutoLogos state={autoState} api={api} onDone={() => { void load(); onChange(); }} /> : null}
    </div>
  );
}

function Stat({ label, value, tone }: { label: string; value: ReactNode; tone?: "warning" | "success" }) {
  return (
    <div className="flex flex-col rounded-2xl border border-[var(--border)] bg-[var(--surface)] px-4 py-3">
      <span className={`text-2xl font-bold tabular-nums ${tone === "warning" ? "text-[var(--warning)]" : tone === "success" ? "text-[var(--success)]" : ""}`}>{value}</span>
      <span className="text-xs text-[var(--muted)]">{label}</span>
    </div>
  );
}

function RenameLogo({ logo, onClose, onSave }: { logo: IptvLogo; onClose: () => void; onSave: (name: string) => Promise<void> }) {
  const state = useOverlayState({ defaultOpen: true, onOpenChange: (open) => { if (!open) onClose(); } });
  const [name, setName] = useState(logo.name);
  return (
    <ResponsiveOverlay state={state} title={L.rename} footer={<Button variant="primary" isDisabled={!name.trim()} onPress={() => void onSave(name.trim())}>{t.iptv.save}</Button>}>
      <div className="flex items-center gap-3">
        <LogoTile logo={logo.path} dark={false} size={56} />
        <TextField value={name} onChange={setName} className="min-w-0 flex-1" autoFocus>
          <Label>{L.name}</Label>
          <Input fullWidth maxLength={80} />
          <p className="text-xs text-[var(--muted)]">{L.nameHelp}</p>
        </TextField>
      </div>
    </ResponsiveOverlay>
  );
}

/** Automatic assignment: try first (nothing changes), then apply. */
function AutoLogos({ state, api, onDone }: { state: ReturnType<typeof useOverlayState>; api: IptvApi; onDone: () => void }) {
  const [template, setTemplate] = useState(() => localStorage.getItem(TEMPLATE_KEY) ?? "");
  const [overwrite, setOverwrite] = useState(false);
  const [report, setReport] = useState<AutoLogoReport | null>(null);
  const [pending, setPending] = useState(false);
  const [declined, setDeclined] = useState<Set<string>>(new Set());
  const run = async (dryRun: boolean) => {
    setPending(true);
    try {
      localStorage.setItem(TEMPLATE_KEY, template.trim());
      const rep = await api.autoLogos({ template: template.trim() || undefined, overwrite, dryRun, exclude: [...declined] });
      setReport(rep);
      if (dryRun) setDeclined(new Set());
      if (!dryRun) {
        toast.success(fmt(L.applied, { n: rep.matched.length }));
        onDone();
        state.close();
      }
    } catch (e) {
      toast.danger(L.failed, { description: e instanceof Error ? e.message : undefined });
    } finally {
      setPending(false);
    }
  };
  return (
    <ResponsiveOverlay state={state} size="xl" title={L.autoTitle}
      footer={<>
        <Button variant="secondary" isPending={pending && !report} onPress={() => void run(true)}><Sparkles size={14} aria-hidden /> {L.try}</Button>
        <Button variant="primary" isPending={pending && !!report} isDisabled={!report || report.matched.length === declined.size || pending} onPress={() => void run(false)}><Check size={14} aria-hidden /> {L.apply}</Button>
      </>}>
      <div className="flex min-w-0 flex-col gap-4">
        <p className="text-sm text-[var(--muted)]">{L.autoIntro}</p>
        <section className="flex min-w-0 flex-col gap-3 rounded-2xl border border-[var(--border)] bg-[var(--surface-secondary)] p-4">
          <TextField value={template} onChange={(v) => { setTemplate(v); setReport(null); }}>
            <Label>{L.template}</Label>
            <Input fullWidth placeholder="https://logos.example/{slug}.png" className="font-mono" />
            <p className="text-xs text-[var(--muted)]">{L.templateHelp}</p>
          </TextField>
          <SwitchField label={L.overwrite} isSelected={overwrite} onChange={(v) => { setOverwrite(v); setReport(null); }} />
        </section>
        {pending ? (
          <p className="flex items-center gap-2 text-sm" role="status"><Spinner size="sm" /> {template.trim() ? L.searchingOutside : L.searching}</p>
        ) : null}
        {report ? (
          <section className="flex min-w-0 flex-col gap-2 rounded-2xl border border-[var(--border)] bg-[var(--surface)] p-4" data-testid="logo-auto-report">
            <h3 className="font-semibold">{fmt(L.found, { n: report.matched.length, kept: report.kept, missing: report.missing.length })}</h3>
            {report.matched.some((m) => m.score) ? <p className="text-xs text-[var(--muted)]">{L.similarHelp}</p> : null}
            <ul className="flex max-h-72 flex-col gap-1 overflow-y-auto text-sm">
              {report.matched.map((m) => (
                <li key={m.serviceId} className="flex min-w-0 flex-wrap items-center gap-2 rounded-lg px-2 py-1 odd:bg-[var(--surface-secondary)]">
                  <Checkbox isSelected={!declined.has(m.serviceId)} aria-label={fmt(L.keepMatch, { name: m.channel })} isDisabled={pending}
                    onChange={(on) => setDeclined((d) => { const n = new Set(d); if (on) n.delete(m.serviceId); else n.add(m.serviceId); return n; })}>
                    <Checkbox.Content><Checkbox.Control><Checkbox.Indicator /></Checkbox.Control></Checkbox.Content>
                  </Checkbox>
                  {m.logo ? <LogoTile logo={m.logo} dark={false} size={32} /> : <span className="grid size-8 shrink-0 place-items-center rounded-lg bg-[var(--surface-secondary)]"><ImagePlus size={14} aria-hidden /></span>}
                  <span className={`min-w-0 flex-1 basis-32 break-words font-medium ${declined.has(m.serviceId) ? "text-[var(--muted)] line-through" : ""}`}>{m.channel}</span>
                  <span className="min-w-0 break-words text-xs text-[var(--muted)]">{m.source ? L.fromOutside : m.logoName}</span>
                  {m.score ? <Chip size="sm" variant="soft" color="accent">{fmt(L.similar, { n: m.score })}</Chip> : null}
                </li>
              ))}
            </ul>
            {report.missing.length ? <p className="text-xs text-[var(--muted)]">{L.stillMissing}: {report.missing.slice(0, 20).join(", ")}{report.missing.length > 20 ? "…" : ""}</p> : null}
          </section>
        ) : null}
      </div>
    </ResponsiveOverlay>
  );
}

/**
 * The channel form's logo field: the current picture, choose from the gallery (with search, and upload right there),
 * an outside address, or none.
 */
export function LogoPicker({ api, name, value, onChange }: { api: IptvApi; name: string; value: string; onChange: (v: string) => void }) {
  const state = useOverlayState();
  const [logos, setLogos] = useState<IptvLogo[] | null>(null);
  const load = useCallback(async () => setLogos(await api.logos().catch(() => [])), [api]);
  const open = () => { state.open(); if (!logos) void load(); };
  const outside = value && !value.startsWith("/");

  return (
    <div className="flex min-w-0 flex-col gap-2">
      <span className="text-sm font-medium">{t.iptv.ch.logo}</span>
      <div className="flex min-w-0 flex-wrap items-center gap-3">
        {value ? <LogoTile logo={value} dark={false} size={56} /> : (
          <span className="grid size-14 shrink-0 place-items-center rounded-xl border border-dashed border-[var(--border)] text-[var(--muted)]"><ImageOff size={18} aria-hidden /></span>
        )}
        <div className="flex flex-wrap gap-2">
          <Button size="sm" variant="secondary" onPress={open}><ImagePlus size={14} aria-hidden /> {L.choose}</Button>
          {value ? <Button size="sm" variant="ghost" onPress={() => onChange("")}>{L.clear}</Button> : null}
        </div>
      </div>
      <TextField value={outside ? value : ""} onChange={onChange}>
        <Label className="text-xs text-[var(--muted)]">{L.outsideUrl}</Label>
        <Input fullWidth placeholder="https://" className="font-mono text-xs" />
      </TextField>
      {state.isOpen ? <LogoChooser state={state} api={api} name={name} value={value} logos={logos} reload={load} onPick={(l) => { onChange(l.path); state.close(); }} /> : null}
    </div>
  );
}

/**
 * Choosing a logo for a channel: the ones whose name is like the channel's first, a search, upload right there. A
 * logo another channel already has is hidden unless asked for.
 */
function LogoChooser({ state, api, name, value, logos, reload, onPick }: {
  state: ReturnType<typeof useOverlayState>; api: IptvApi; name: string; value: string; logos: IptvLogo[] | null;
  reload: () => Promise<void>; onPick: (l: IptvLogo) => void;
}) {
  const [query, setQuery] = useState("");
  const [dark, setDark] = useState(false);
  const [showUsed, setShowUsed] = useState(false);
  const [uploading, setUploading] = useState(false);
  const input = useRef<HTMLInputElement>(null);
  const offered = useMemo(() => (logos ?? []).filter((l) => showUsed || l.used === 0 || l.path === value), [logos, showUsed, value]);
  const suggested = useMemo(() => mostAlike(name, offered, (l) => l.name).slice(0, 8), [offered, name]);
  const list = offered.filter((l) => l.name.toLowerCase().includes(query.trim().toLowerCase()));
  const hidden = (logos ?? []).length - offered.length;
  return (
    <ResponsiveOverlay state={state} size="xl" title={fmt(L.pickFor, { name })} footer={null}>
      <div className="flex min-w-0 flex-col gap-3">
        <div className="flex flex-wrap items-center gap-2">
          <SearchField value={query} onChange={setQuery} aria-label={L.search} className="w-full min-w-0 sm:w-64" autoFocus>
            <SearchField.Group>
              <SearchField.SearchIcon />
              <SearchField.Input placeholder={L.search} />
              <SearchField.ClearButton />
            </SearchField.Group>
          </SearchField>
          <BgSwitch dark={dark} onChange={setDark} />
          {/* native: hidden file picker opened from a HeroUI Button; HeroUI has no file trigger */}
          <input ref={input} type="file" accept={ACCEPT} multiple hidden onChange={async (e) => {
            const files = e.target.files;
            e.target.value = "";
            if (!files?.length) return;
            setUploading(true);
            try {
              const stored = await uploadPictures(api, files).catch(() => []);
              await reload();
              if (stored.length === 1) onPick(stored[0]!);
            } finally {
              setUploading(false);
            }
          }} />
          <Button size="sm" variant="secondary" className="ml-auto" isPending={uploading} onPress={() => input.current?.click()}><Upload size={14} aria-hidden /> {L.pick}</Button>
        </div>
        {hidden > 0 || showUsed ? <SwitchField label={fmt(L.showUsed, { n: (logos ?? []).filter((l) => l.used > 0 && l.path !== value).length })} isSelected={showUsed} onChange={setShowUsed} /> : null}
        {!query && suggested.length ? (
          <section className="flex flex-col gap-2">
            <h3 className="text-xs font-semibold uppercase tracking-wide text-[var(--muted)]">{L.suggested}</h3>
            <LogoChoices logos={suggested} dark={dark} value={value} onPick={onPick} />
          </section>
        ) : null}
        {logos === null ? <p className="flex items-center gap-2 text-sm text-[var(--muted)]" role="status"><Spinner size="sm" /> {L.loading}</p> : list.length ? (
          <LogoChoices logos={list} dark={dark} value={value} onPick={onPick} />
        ) : <p className="text-sm text-[var(--muted)]">{logos.length ? (offered.length ? L.noMatch : L.allUsed) : L.emptyPicker}</p>}
      </div>
    </ResponsiveOverlay>
  );
}

function LogoChoices({ logos, dark, value, onPick }: { logos: IptvLogo[]; dark: boolean; value: string; onPick: (l: IptvLogo) => void }) {
  return (
    <ul className="grid gap-2 [grid-template-columns:repeat(auto-fill,minmax(6.5rem,1fr))]">
      {logos.map((l) => {
        const on = l.path === value;
        return (
          <li key={l.id}>
            <ToggleButton isSelected={on} onChange={() => onPick(l)} aria-label={l.name}
              className={`plain flex w-full flex-col items-center gap-1.5 rounded-xl border p-2 text-xs transition-colors ${on
                ? "border-[var(--accent)] bg-[color-mix(in_oklab,var(--accent)_10%,var(--surface))]" : "border-[var(--border)] bg-[var(--surface)] hover:border-[var(--accent)]"}`}>
              <LogoTile logo={l.path} dark={dark} size={64} />
              <span className="w-full truncate text-center font-medium" title={l.name}>{l.name}</span>
            </ToggleButton>
          </li>
        );
      })}
    </ul>
  );
}
