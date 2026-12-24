import { useState } from "react";
import { Button, useOverlayState } from "@heroui/react";
import { LogOut, Menu, type LucideIcon } from "lucide-react";
import { ResponsiveOverlay } from "../components/ResponsiveOverlay";
import { boothRemote } from "../i18n/es/boothRemote";
import { B } from "./common";

const P = boothRemote.phone;

type Item<Id extends string> = { id: Id; icon: LucideIcon };
type Props<Id extends string> = { pages: Item<Id>[]; page: Id; onPage: (id: Id) => void; version: string; onOut?: () => void };

/** The phone's menu: the first pages at the thumb, the rest under «Más». */
export function MobileNav<Id extends keyof typeof B.nav>({ pages, page, onPage, version, onOut }: Props<Id>) {
  const [open, setOpen] = useState(false);
  const first = pages.slice(0, 4);
  const rest = pages.slice(4);
  const go = (id: Id) => { setOpen(false); onPage(id); };
  const tab = (here: boolean) => `h-14 min-w-0 flex-1 flex-col gap-0.5 rounded-xl px-1 text-[0.6875rem] font-semibold ${here ? "text-[var(--accent-soft-foreground)]" : "text-[var(--muted)]"}`;
  return (
    <nav aria-label={B.app} className="flex shrink-0 gap-1 border-t border-[var(--border)] bg-[var(--surface)] px-2 pt-1 pb-[max(0.25rem,env(safe-area-inset-bottom))]">
      {first.map(({ id, icon: Icon }) => (
        <Button key={id} variant="ghost" className={tab(page === id)} aria-current={page === id ? "page" : undefined} onPress={() => go(id)} data-testid={`booth-nav-${id}`}>
          <Icon size={20} aria-hidden /><span className="max-w-full truncate">{B.navShort[id]}</span>
        </Button>
      ))}
      <Button variant="ghost" className={tab(rest.some((p) => p.id === page))} onPress={() => setOpen(true)} data-testid="booth-nav-more">
        <Menu size={20} aria-hidden />{P.more}
      </Button>
      {open ? <More items={rest} page={page} onPage={go} version={version} onOut={onOut} onClose={() => setOpen(false)} /> : null}
    </nav>
  );
}

function More<Id extends keyof typeof B.nav>({ items, page, onPage, version, onOut, onClose }: { items: Item<Id>[]; page: Id; onPage: (id: Id) => void; version: string; onOut?: () => void; onClose: () => void }) {
  const state = useOverlayState({ defaultOpen: true, onOpenChange: (o) => { if (!o) onClose(); } });
  return (
    <ResponsiveOverlay state={state} title={P.menu} cancel={B.close} footer={onOut ? (
      <Button variant="ghost" onPress={onOut}><LogOut size={14} aria-hidden />{B.logout}</Button>
    ) : null}>
      <div className="flex flex-col gap-1">
        {items.map(({ id, icon: Icon }) => (
          <Button key={id} variant="ghost" className={`h-auto w-full justify-start gap-3 whitespace-normal px-3 py-3 text-left ${page === id ? "bg-[var(--surface-secondary)]" : ""}`}
            aria-current={page === id ? "page" : undefined} onPress={() => onPage(id)} data-testid={`booth-nav-${id}`}>
            <Icon size={20} aria-hidden className="shrink-0" />
            <span className="flex min-w-0 flex-col">
              <span className="font-semibold">{B.nav[id]}</span>
              <span className="text-xs font-normal text-[var(--muted)]">{B.navHint[id]}</span>
            </span>
          </Button>
        ))}
        <p className="px-3 pt-3 text-xs text-[var(--muted)]">v{version}</p>
      </div>
    </ResponsiveOverlay>
  );
}
