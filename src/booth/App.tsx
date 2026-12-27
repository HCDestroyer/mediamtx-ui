import { useCallback, useEffect, useRef, useState } from "react";
import { Button, Spinner, ToastProvider } from "@heroui/react";
import { NodoRadioLogo } from "../components/NodoRadioLogo";
import { AudioLines, CalendarClock, Download, Grid3x3, Library, ListMusic, ListVideo, Megaphone, Network, Radio, Settings2, SlidersHorizontal, LogOut } from "lucide-react";
import { api, BoothError, type Session, type UpdateView } from "./api";
import { airState, type AirState, B, fmt, GoTo, OnPhone, usePoll, useSilence } from "./common";
import { backCloses, type Tried } from "./back";
import { openTab } from "./PageTabs";
import { MobileNav } from "./MobileNav";
import { NodoRadioMark } from "../components/NodoRadioMark";
import { useMediaQuery } from "../hooks/useMediaQuery";
import { boothRemote } from "../i18n/es/boothRemote";
import { LoginPage } from "./LoginPage";
import { OnAirPage } from "./OnAirPage";
import { AudioPage } from "./AudioPage";
import { OutputsPage } from "./OutputsPage";
import { NetworkPage } from "./NetworkPage";
import { AutoPage } from "./AutoPage";
import { LibraryPage } from "./LibraryPage";
import { CartsPage } from "./CartsPage";
import { EventsPage } from "./EventsPage";
import { ListsPage } from "./ListsPage";
import { AdsPage } from "./AdsPage";
import { SettingsPage } from "./SettingsPage";

type Page = "onAir" | "auto" | "carts" | "events" | "ads" | "library" | "lists" | "audio" | "outputs" | "network" | "settings";

const PAGES: { id: Page; icon: typeof Radio }[] = [
  { id: "onAir", icon: Radio },
  { id: "auto", icon: ListMusic },
  { id: "carts", icon: Grid3x3 },
  { id: "events", icon: CalendarClock },
  { id: "ads", icon: Megaphone },
  { id: "library", icon: Library },
  { id: "lists", icon: ListVideo },
  { id: "audio", icon: AudioLines },
  { id: "outputs", icon: SlidersHorizontal },
  { id: "network", icon: Network },
  { id: "settings", icon: Settings2 },
];

/** What only the computer does: a phone of the remote control does not show it. */
const COMPUTER: Page[] = ["audio", "outputs", "network", "settings"];

/** The booth app: the login of the cloud booth, then the menu and its pages. */
export function BoothApp() {
  const [session, setSession] = useState<Session | null>(null);
  const [failed, setFailed] = useState(false);
  const check = useCallback(() => { api.session().then(setSession, () => setFailed(true)); }, []);
  useEffect(check, [check]);
  // The app has its own screen for a phone that was taken out.
  const out = !!session?.remote && !session.in;
  useEffect(() => { if (out) window.cabinaApp?.lost?.(); }, [out]);
  return (
    <>
      <ToastProvider placement="bottom end" />
      {failed ? <Centered>{B.lost}</Centered>
        : !session ? <Centered><Spinner aria-label={B.loading} /></Centered>
        : !session.in && session.remote ? <Centered>{boothRemote.phone.gone}</Centered>
        : !session.in ? <LoginPage session={session} onIn={check} />
        : <Booth cloud={session.cloud} remote={!!session.remote} onGone={check} onOut={() => void api.logout().then(check)} />}
    </>
  );
}

/** A phone does not ask for the program's versions: they are installed on the computer. */
const noUpdate = async (): Promise<UpdateView | null> => null;

function Centered({ children }: { children: React.ReactNode }) {
  return <div className="flex min-h-dvh items-center justify-center p-6 pt-[calc(var(--titlebar,0px)+1.5rem)] text-center text-[var(--muted)]">{children}</div>;
}

function Booth({ cloud, remote, onOut, onGone }: { cloud: boolean; remote: boolean; onOut: () => void; onGone: () => void }) {
  const [page, setPage] = useState<Page>("onAir");
  const state = usePoll(api.state, 250);
  const settings = usePoll(api.settings, 0);
  const update = usePoll<UpdateView | null>(remote ? noUpdate : api.update, remote ? 0 : page === "settings" ? 1000 : 60_000);
  const wide = useMediaQuery("(min-width: 48rem)");
  const pages = remote ? PAGES.filter((p) => !COMPUTER.includes(p.id)) : PAGES;
  const st = state.data;
  const air = airState(st);
  // The computer took this phone out, or the cloud booth's password changed.
  const signedOut = state.error instanceof BoothError && state.error.status === 401;
  useEffect(() => { if (signedOut) onGone(); }, [signedOut, onGone]);
  // The app looks for the booth again: the network changed, or the program closed.
  const silent = useSilence(st, 6);
  useEffect(() => { if (silent) window.cabinaApp?.lost?.(); }, [silent]);
  // The app's back button closes what is open, then goes to the first page, and only then leaves.
  const tried = useRef<Tried<Element> | null>(null);
  useEffect(() => {
    window.cabinaBack = () => {
      tried.current = backCloses([...document.querySelectorAll("[role=dialog], [role=listbox]")], tried.current);
      const open = tried.current?.top;
      if (open) {
        (open.contains(document.activeElement) ? document.activeElement! : open).dispatchEvent(new KeyboardEvent("keydown", { key: "Escape", bubbles: true }));
        return true;
      }
      if (page === "onAir") return false;
      setPage("onAir");
      return true;
    };
    return () => { delete window.cabinaBack; };
  }, [page]);
  const go = useCallback((to: Page, tab?: string) => {
    if (tab) openTab(to, tab);
    setPage(to);
  }, []);
  return (
    <OnPhone value={remote}><GoTo value={go}>
    <div className="flex h-dvh flex-col overflow-hidden bg-[var(--background)] pt-[var(--titlebar,0px)] md:flex-row">
      {wide ? <nav aria-label={B.app} className="flex shrink-0 flex-col gap-3 border-[var(--border)] p-3 md:w-60 md:overflow-y-auto md:border-r">
        <div className="flex flex-wrap items-center gap-x-3 gap-y-1 px-1 pt-1">
          <NodoRadioLogo className="h-12 w-auto" />
          {cloud ? <span className="text-xs font-semibold text-[var(--muted)]">{B.appCloud}</span> : null}
        </div>
        <OnAirBadge air={air} />
        <div className="flex flex-wrap gap-1 md:flex-col">
          {pages.map(({ id, icon: Icon }) => {
            const here = page === id;
            return (
              <Button
                key={id}
                variant="ghost"
                className={`booth-nav h-auto justify-start gap-3 whitespace-normal px-2 py-1 text-left md:w-full ${here ? "bg-[var(--surface-secondary)]" : ""}`}
                aria-current={here ? "page" : undefined}
                onPress={() => setPage(id)}
                data-testid={`booth-nav-${id}`}
              >
                <span
                  aria-hidden
                  className={`booth-nav-icon flex size-8 shrink-0 items-center justify-center rounded-xl ${here
                    ? "bg-[var(--accent)] text-[var(--accent-foreground)]" : "bg-[var(--surface-secondary)] text-[var(--muted)]"}`}
                >
                  <Icon size={16} />
                </span>
                <span className="flex min-w-0 flex-col">
                  <span className="text-sm font-semibold">{B.nav[id]}</span>
                  <span className="hidden text-xs font-normal text-[var(--muted)] md:[@media(min-height:64rem)]:block">{B.navHint[id]}</span>
                </span>
              </Button>
            );
          })}
        </div>
        {update.data?.latest && page !== "settings" ? (
          <Button size="sm" variant="secondary" className="h-auto whitespace-normal py-2 md:mt-auto" onPress={() => go("settings", "update")} data-testid="booth-update-notice">
            <Download size={14} aria-hidden />
            {fmt(B.update.notice, { version: update.data.latest })}
          </Button>
        ) : null}
        <div className={`flex items-center justify-between gap-2 px-2 ${update.data?.latest && page !== "settings" ? "" : "md:mt-auto"}`}>
          <span className="text-xs text-[var(--muted)]">{st ? `v${st.version}` : ""}</span>
          {cloud ? (
            <Button size="sm" variant="ghost" onPress={onOut}>
              <LogOut size={14} aria-hidden />
              {B.logout}
            </Button>
          ) : null}
        </div>
      </nav> : (
        <header className="flex shrink-0 items-center gap-3 border-b border-[var(--border)] px-4 py-2">
          <NodoRadioMark size={32} />
          <span className="min-w-0 flex-1 truncate font-bold">{B.nav[page]}</span>
          <OnAirBadge air={air} />
        </header>
      )}
      <main className="flex min-h-0 min-w-0 flex-1 flex-col gap-4 overflow-y-auto p-4 md:p-6">
        {silent && st ? <p role="alert" className="mb-4 rounded-xl bg-[var(--danger-soft)] p-3 text-sm text-[var(--danger)]">{B.lost}</p> : null}
        {state.error && !st ? <p className="text-[var(--danger)]">{B.lost}</p> : null}
        {!st || !settings.data ? <Spinner aria-label={B.loading} /> : (
          <>
            {page === "onAir" ? <OnAirPage cloud={cloud} state={st} settings={settings.data} onSaved={settings.reload} /> : null}
            {page === "auto" ? <AutoPage settings={settings.data} onSaved={settings.reload} /> : null}
            {page === "carts" ? <CartsPage /> : null}
            {page === "events" ? <EventsPage /> : null}
            {page === "ads" ? <AdsPage /> : null}
            {page === "lists" ? <ListsPage /> : null}
            {page === "library" ? <LibraryPage /> : null}
            {page === "audio" ? <AudioPage state={st} settings={settings.data} onSaved={settings.reload} /> : null}
            {page === "outputs" ? <OutputsPage state={st} settings={settings.data} onSaved={settings.reload} /> : null}
            {page === "network" ? <NetworkPage state={st} settings={settings.data} onSaved={settings.reload} /> : null}
            {page === "settings" ? <SettingsPage cloud={cloud} update={update} onRestored={settings.reload} /> : null}
          </>
        )}
      </main>
      {wide ? null : <MobileNav pages={pages} page={page} onPage={setPage} version={st?.version ?? ""} onOut={cloud ? onOut : undefined} />}
    </div>
    </GoTo></OnPhone>
  );
}

/** OnAirBadge says at a glance whether a server is taking the booth's sound, not just whether the button was pressed. */
function OnAirBadge({ air }: { air: AirState }) {
  const on = air.is === "live";
  const waiting = air.is === "connecting" || air.is === "lost";
  return (
    <div
      className={`flex items-center gap-2 rounded-xl px-3 py-2 text-sm font-bold ${on
        ? "bg-[var(--danger)] text-white" : waiting ? "bg-[var(--warning-soft)] text-[var(--warning-soft-foreground)]" : "bg-[var(--surface-secondary)] text-[var(--muted)]"}`}
      data-testid="booth-onair-badge"
    >
      <span aria-hidden className={`size-2.5 shrink-0 rounded-full ${on ? "animate-pulse bg-white" : waiting ? "animate-pulse bg-[var(--warning)]" : "bg-[var(--muted)]"}`} />
      {on && air.up < air.all ? fmt(B.status.some, { up: air.up, all: air.all }) : B.status[air.is]}
    </div>
  );
}
