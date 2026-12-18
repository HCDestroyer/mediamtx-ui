import { useCallback, useEffect, useMemo, useRef, useState, type DragEvent, type ReactNode } from "react";
import { Button, Chip, Input, Label, SearchField, TextField, toast, useOverlayState } from "@heroui/react";
import { Check, Copy, ImageOff, ImagePlus, Moon, Pencil, Sparkles, Sun, Trash2, Upload, Wand2 } from "lucide-react";
import type { AutoLogoReport, IptvApi, IptvChannel, IptvLogo } from "../core/agent/iptv";
import { logoSrc } from "../core/agent/iptv";
import { copyText } from "../core/clipboard";
import { fmt, t } from "../i18n/es";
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
    <div role="radiogroup" aria-label={L.background} className="flex gap-1 rounded-xl bg-[var(--surface-secondary)] p-1">
      {[false, true].map((d) => (
        <button key={String(d)} type="button" role="radio" aria-checked={dark === d} onClick={() => onChange(d)}
          className={`flex items-center gap-1.5 rounded-lg px-2.5 py-1.5 text-xs font-semibold outline-none focus-visible:ring-2 focus-visible:ring-[var(--focus)] ${dark === d
            ? "bg-[var(--surface)] text-[var(--foreground)] shadow-sm" : "text-[var(--muted)]"}`}>
          {d ? <Moon size={13} aria-hidden /> : <Sun size={13} aria-hidden />}{d ? L.dark : L.light}
        </button>
      ))}
    </div>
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
  const autoState = useOverlayState();

  const load = useCallback(async () => {
    try {
      setLogos(await api.logos());
    } catch {
      setLogos([]);
    }
  }, [api]);
  useEffect(() => { void load(); }, [load]);

  const upload = async (files: FileList) => {
    try {
      if ((await uploadPictures(api, files)).length) await load();
    } catch {
      toast.danger(L.failed);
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
        <Stat label={L.inGallery} value={logos?.length ?? "…"} />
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

      <DropZone onFiles={(f) => void upload(f)} compact={(logos?.length ?? 0) > 0}>
        {(logos?.length ?? 0) === 0 ? (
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
          <ul className="flex flex-wrap gap-1.5">{missing.slice(0, 60).map((c) => <li key={c.serviceId}><Chip size="sm" variant="soft">{c.name}</Chip></li>)}</ul>
        </section>
      ) : null}

      {renaming ? <RenameLogo key={renaming.id} logo={renaming} onClose={() => setRenaming(null)} onSave={async (name) => {
        try { await api.renameLogo(renaming.id, name); setRenaming(null); await load(); } catch { toast.danger(L.failed); }
      }} /> : null}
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
  const run = async (dryRun: boolean) => {
    setPending(true);
    try {
      localStorage.setItem(TEMPLATE_KEY, template.trim());
      const rep = await api.autoLogos({ template: template.trim() || undefined, overwrite, dryRun });
      setReport(rep);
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
        <Button variant="primary" isPending={pending && !!report} isDisabled={!report || report.matched.length === 0} onPress={() => void run(false)}><Check size={14} aria-hidden /> {L.apply}</Button>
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
        {report ? (
          <section className="flex min-w-0 flex-col gap-2 rounded-2xl border border-[var(--border)] bg-[var(--surface)] p-4" data-testid="logo-auto-report">
            <h3 className="font-semibold">{fmt(L.found, { n: report.matched.length, kept: report.kept, missing: report.missing.length })}</h3>
            <ul className="flex max-h-72 flex-col gap-1 overflow-y-auto text-sm">
              {report.matched.map((m) => (
                <li key={m.serviceId} className="flex min-w-0 items-center gap-2 rounded-lg px-2 py-1 odd:bg-[var(--surface-secondary)]">
                  {m.logo ? <LogoTile logo={m.logo} dark={false} size={32} /> : <span className="grid size-8 shrink-0 place-items-center rounded-lg bg-[var(--surface-secondary)]"><ImagePlus size={14} aria-hidden /></span>}
                  <span className="min-w-0 flex-1 truncate font-medium">{m.channel}</span>
                  <span className="truncate text-xs text-[var(--muted)]">{m.source ? L.fromOutside : m.logoName}</span>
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
  const [query, setQuery] = useState("");
  const [dark, setDark] = useState(false);
  const input = useRef<HTMLInputElement>(null);
  const load = useCallback(async () => setLogos(await api.logos().catch(() => [])), [api]);
  const open = () => { state.open(); if (!logos) void load(); };
  const outside = value && !value.startsWith("/");
  const suggested = useMemo(() => {
    const key = (s: string) => s.toLowerCase().normalize("NFD").replace(/[̀-ͯ]/g, "").replace(/\b(hd|fhd|uhd|sd|4k|tv|canal)\b/g, "").replace(/[^a-z0-9]/g, "");
    const k = key(name);
    return (logos ?? []).filter((l) => k && (key(l.name).includes(k) || k.includes(key(l.name))));
  }, [logos, name]);
  const list = (logos ?? []).filter((l) => l.name.toLowerCase().includes(query.trim().toLowerCase()));
  const pick = (l: IptvLogo) => { onChange(l.path); state.close(); };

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
      {state.isOpen ? (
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
              <input ref={input} type="file" accept={ACCEPT} multiple hidden onChange={async (e) => {
                const files = e.target.files;
                e.target.value = "";
                if (!files?.length) return;
                const stored = await uploadPictures(api, files).catch(() => []);
                await load();
                if (stored.length === 1) pick(stored[0]!);
              }} />
              <Button size="sm" variant="secondary" className="ml-auto" onPress={() => input.current?.click()}><Upload size={14} aria-hidden /> {L.pick}</Button>
            </div>
            {!query && suggested.length ? (
              <section className="flex flex-col gap-2">
                <h3 className="text-xs font-semibold uppercase tracking-wide text-[var(--muted)]">{L.suggested}</h3>
                <LogoChoices logos={suggested} dark={dark} value={value} onPick={pick} />
              </section>
            ) : null}
            {logos === null ? <p className="text-sm text-[var(--muted)]">…</p> : list.length ? (
              <LogoChoices logos={list} dark={dark} value={value} onPick={pick} />
            ) : <p className="text-sm text-[var(--muted)]">{logos.length ? L.noMatch : L.emptyPicker}</p>}
          </div>
        </ResponsiveOverlay>
      ) : null}
    </div>
  );
}

function LogoChoices({ logos, dark, value, onPick }: { logos: IptvLogo[]; dark: boolean; value: string; onPick: (l: IptvLogo) => void }) {
  return (
    <ul className="grid gap-2 [grid-template-columns:repeat(auto-fill,minmax(6.5rem,1fr))]">
      {logos.map((l) => {
        const on = l.path === value;
        return (
          <li key={l.id}>
            <button type="button" onClick={() => onPick(l)} aria-pressed={on} title={l.name}
              className={`flex w-full flex-col items-center gap-1.5 rounded-xl border p-2 text-xs outline-none transition-colors focus-visible:ring-2 focus-visible:ring-[var(--focus)] ${on
                ? "border-[var(--accent)] bg-[color-mix(in_oklab,var(--accent)_10%,var(--surface))]" : "border-[var(--border)] bg-[var(--surface)] hover:border-[var(--accent)]"}`}>
              <LogoTile logo={l.path} dark={dark} size={64} />
              <span className="w-full truncate text-center font-medium">{l.name}</span>
            </button>
          </li>
        );
      })}
    </ul>
  );
}
