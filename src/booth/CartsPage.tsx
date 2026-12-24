import { useEffect, useState } from "react";
import { Button, Card, Input, Label, TextField, ToggleButton, toast } from "@heroui/react";
import { FolderOpen, Pencil, Plus, Square, Trash2 } from "lucide-react";
import { api, type CartKey, type CartPage, type CartsView } from "./api";
import { B, errorText, fmt, usePoll } from "./common";
import { Choice } from "../components/Choice";
import { SwitchField } from "../components/SwitchField";
import { boothAuto } from "../i18n/es/boothAuto";

const C = boothAuto.carts;

/** The cart wall: keys that sound over the music, a page at a time, also from F1 to F12. */
export function CartsPage() {
  const carts = usePoll(api.carts, 400);
  const [page, setPage] = useState(0);
  const [editing, setEditing] = useState(false);
  const v = carts.data;
  const pages = v?.pages ?? [];
  const at = Math.min(page, Math.max(0, pages.length - 1));
  const press = async (key: number) => {
    try {
      await api.playCart(at, key);
      carts.reload();
    } catch (e) {
      toast.danger(B.failed, { description: errorText(e) });
    }
  };
  // F1–F12 play the page on screen, unless the keyboard is typing in a field.
  useEffect(() => {
    if (editing) return;
    const onKey = (e: KeyboardEvent) => {
      const m = /^F(\d{1,2})$/.exec(e.key);
      const t = e.target as HTMLElement | null;
      if (!m || t?.closest("input, textarea, [contenteditable=true]")) return;
      const k = Number(m[1]) - 1;
      if (k < 0 || k > 11 || !pages[at]?.keys[k]?.path) return;
      e.preventDefault();
      void press(k);
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  });
  return (
    <div className="flex flex-col gap-4">
      <header>
        <h1 className="text-2xl font-black">{C.title}</h1>
        <p className="text-sm text-[var(--muted)]">{C.help}</p>
      </header>
      {!v ? null : editing ? (
        <CartEditor pages={pages} onDone={() => { setEditing(false); carts.reload(); }} />
      ) : (
        <Card>
          <Card.Content className="flex flex-col gap-4">
            <div className="flex flex-wrap items-center gap-2">
              {pages.length > 1 ? (
                <Choice value={String(at)} onChange={(k) => setPage(Number(k))} aria-label={C.title} className="flex min-w-0 flex-1 flex-wrap gap-2">
                  {pages.map((p, i) => <ToggleButton key={i} id={String(i)}>{p.name || fmt(C.page, { n: i + 1 })}</ToggleButton>)}
                </Choice>
              ) : <span className="flex-1 whitespace-nowrap font-semibold">{pages[0]?.name || fmt(C.page, { n: 1 })}</span>}
              <Button variant="danger" isDisabled={!v.sounding.length} onPress={() => void api.stopCarts().then(carts.reload)} data-testid="booth-carts-stop">
                <Square size={14} aria-hidden />{C.stopAll}
              </Button>
              <Button variant="ghost" onPress={() => setEditing(true)} data-testid="booth-carts-edit"><Pencil size={14} aria-hidden />{C.edit}</Button>
            </div>
            <Wall view={v} page={at} onPress={(k) => void press(k)} />
          </Card.Content>
        </Card>
      )}
    </div>
  );
}

function Wall({ view, page, onPress }: { view: CartsView; page: number; onPress: (key: number) => void }) {
  const keys = view.pages[page]?.keys ?? [];
  return (
    <ul className="grid grid-cols-2 gap-2 sm:grid-cols-3 lg:grid-cols-4" data-testid="booth-carts-wall">
      {keys.map((k, i) => {
        const on = view.sounding.find((s) => s.page === page && s.key === i);
        return (
          <li key={i}>
            <Button
              variant={on ? "primary" : k.path ? "secondary" : "ghost"}
              isDisabled={!k.path}
              onPress={() => onPress(i)}
              className="flex h-20 w-full flex-col items-start justify-between whitespace-normal p-3 text-left"
              data-testid={`booth-cart-${i}`}
            >
              <span className="flex w-full justify-between gap-2 text-xs opacity-70">
                <span>F{i + 1}</span>
                {on ? <span className="tabular-nums">{k.loop ? C.looping : fmt(C.left, { s: Math.ceil(on.left) })}</span> : null}
              </span>
              <span className="line-clamp-2 w-full break-words text-sm font-semibold">{k.path ? k.label || fileName(k.path) : C.empty}</span>
            </Button>
          </li>
        );
      })}
    </ul>
  );
}

function fileName(path: string): string {
  return (path.split(/[\\/]/).pop() ?? path).replace(/\.[^.]+$/, "");
}

/** Editing the wall: page names, and each key's file, name and ducking. */
function CartEditor({ pages: initial, onDone }: { pages: CartPage[]; onDone: () => void }) {
  const [pages, setPages] = useState<CartPage[]>(() => initial.map((p) => ({ ...p, keys: p.keys.map((k) => ({ ...k })) })));
  const [page, setPage] = useState(0);
  const [busy, setBusy] = useState(false);
  const cur = pages[page] ?? pages[0];
  const setKey = (i: number, k: CartKey) => setPages((ps) => ps.map((p, j) => j !== page ? p : { ...p, keys: p.keys.map((x, n) => n === i ? k : x) }));
  const save = async () => {
    setBusy(true);
    try {
      await api.saveCarts(pages);
      toast.success(B.saved);
      onDone();
    } catch (e) {
      toast.danger(B.failed, { description: errorText(e) });
    } finally {
      setBusy(false);
    }
  };
  if (!cur) return null;
  return (
    <Card>
      <Card.Content className="flex flex-col gap-4">
        <div className="flex flex-wrap items-end gap-2">
          {pages.length > 1 ? (
            <Choice value={String(page)} onChange={(k) => setPage(Number(k))} aria-label={C.title} className="flex flex-wrap gap-2">
              {pages.map((p, i) => <ToggleButton key={i} id={String(i)}>{p.name || fmt(C.page, { n: i + 1 })}</ToggleButton>)}
            </Choice>
          ) : null}
          {pages.length < 8 ? (
            <Button variant="ghost" onPress={() => { setPages((ps) => [...ps, { name: fmt(C.page, { n: ps.length + 1 }), keys: Array.from({ length: 12 }, () => ({})) }]); setPage(pages.length); }}>
              <Plus size={14} aria-hidden />{C.newPage}
            </Button>
          ) : null}
        </div>
        <div className="flex flex-wrap items-end gap-2">
          <TextField value={cur.name} onChange={(v) => setPages((ps) => ps.map((p, j) => j === page ? { ...p, name: v } : p))} className="min-w-0 flex-1 basis-56">
            <Label className="text-xs">{C.pageName}</Label>
            <Input />
          </TextField>
          {pages.length > 1 ? (
            <Button variant="ghost" onPress={() => { setPages((ps) => ps.filter((_, j) => j !== page)); setPage(0); }}>
              <Trash2 size={14} aria-hidden />{C.removePage}
            </Button>
          ) : null}
        </div>
        <ul className="grid gap-3 lg:grid-cols-2">
          {cur.keys.map((k, i) => <KeyEditor key={`${page}-${i}`} n={i} k={k} onChange={(v) => setKey(i, v)} />)}
        </ul>
        <div className="flex flex-wrap gap-2">
          <Button variant="primary" isPending={busy} onPress={() => void save()} data-testid="booth-carts-save">{C.save}</Button>
          <Button variant="ghost" onPress={onDone}>{boothAuto.events.cancel}</Button>
        </div>
      </Card.Content>
    </Card>
  );
}

function KeyEditor({ n, k, onChange }: { n: number; k: CartKey; onChange: (k: CartKey) => void }) {
  const browse = async () => {
    const chosen = await window.cabinaPickAudio?.(k.path ?? "");
    if (chosen) onChange({ ...k, path: chosen });
  };
  return (
    <li className="flex flex-col gap-2 rounded-xl bg-[var(--surface-secondary)] p-3">
      <span className="text-xs font-semibold text-[var(--muted)]">F{n + 1}</span>
      <TextField value={k.label ?? ""} onChange={(v) => onChange({ ...k, label: v })}>
        <Label className="text-xs">{C.label}</Label>
        <Input />
      </TextField>
      <div className="flex flex-wrap items-end gap-2">
        <TextField value={k.path ?? ""} onChange={(v) => onChange({ ...k, path: v })} className="min-w-0 flex-1 basis-48">
          <Label className="text-xs">{C.file}</Label>
          <Input spellCheck={false} data-testid={`booth-cart-path-${n}`} />
        </TextField>
        {window.cabinaPickAudio ? <Button variant="secondary" onPress={() => void browse()}><FolderOpen size={14} aria-hidden />{C.browse}</Button> : null}
        {k.path ? <Button variant="ghost" onPress={() => onChange({})}>{C.clear}</Button> : null}
      </div>
      <SwitchField label={C.duck} isSelected={!!k.duck} onChange={(v) => onChange({ ...k, duck: v })} />
      <SwitchField label={C.loop} isSelected={!!k.loop} onChange={(v) => onChange({ ...k, loop: v })} />
    </li>
  );
}
