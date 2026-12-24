import { useEffect, useState } from "react";
import { Button, Spinner, ToastProvider } from "@heroui/react";
import { NodoRadioLogo } from "../components/NodoRadioLogo";
import { AudioLines, CalendarClock, Download, Grid3x3, Library, ListMusic, ListVideo, Megaphone, Network, Radio, Settings2, SlidersHorizontal, LogOut } from "lucide-react";
import { api, type Session } from "./api";
import { B, fmt, usePoll } from "./common";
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

/** The booth app: the login of the cloud booth, then the menu and its pages. */
export function BoothApp() {
  const [session, setSession] = useState<Session | null>(null);
  const [failed, setFailed] = useState(false);
  const check = () => api.session().then(setSession, () => setFailed(true));
  useEffect(() => { void check(); }, []);
  return (
    <>
      <ToastProvider placement="bottom end" />
      {failed ? <Centered>{B.lost}</Centered>
        : !session ? <Centered><Spinner aria-label={B.loading} /></Centered>
        : !session.in ? <LoginPage session={session} onIn={() => void check()} />
        : <Booth cloud={session.cloud} onOut={() => void api.logout().then(check)} />}
    </>
  );
}

function Centered({ children }: { children: React.ReactNode }) {
  return <div className="flex min-h-dvh items-center justify-center p-6 pt-[calc(var(--titlebar,0px)+1.5rem)] text-center text-[var(--muted)]">{children}</div>;
}

function Booth({ cloud, onOut }: { cloud: boolean; onOut: () => void }) {
  const [page, setPage] = useState<Page>("onAir");
  const state = usePoll(api.state, 250);
  const settings = usePoll(api.settings, 0);
  const update = usePoll(api.update, page === "settings" ? 1000 : 60_000);
  const st = state.data;
  const onAir = !!st?.onAir;
  return (
    <div className="flex h-dvh flex-col overflow-hidden bg-[var(--background)] pt-[var(--titlebar,0px)] md:flex-row">
      <nav aria-label={B.app} className="flex shrink-0 flex-col gap-3 border-[var(--border)] p-3 md:w-60 md:overflow-y-auto md:border-r">
        <div className="flex flex-wrap items-center gap-x-3 gap-y-1 px-1 pt-1">
          <NodoRadioLogo className="h-12 w-auto" />
          {cloud ? <span className="text-xs font-semibold text-[var(--muted)]">{B.appCloud}</span> : null}
        </div>
        <OnAirBadge on={onAir} />
        <div className="flex flex-wrap gap-1 md:flex-col">
          {PAGES.map(({ id, icon: Icon }) => {
            const here = page === id;
            return (
              <Button
                key={id}
                variant="ghost"
                className={`h-auto justify-start gap-3 whitespace-normal px-2 py-1 text-left md:w-full ${here ? "bg-[var(--surface)]" : ""}`}
                aria-current={here ? "page" : undefined}
                onPress={() => setPage(id)}
                data-testid={`booth-nav-${id}`}
              >
                <span
                  aria-hidden
                  className={`flex size-8 shrink-0 items-center justify-center rounded-xl ${here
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
          <Button size="sm" variant="secondary" className="h-auto whitespace-normal py-2 md:mt-auto" onPress={() => setPage("settings")} data-testid="booth-update-notice">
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
      </nav>
      <main className="flex min-h-0 min-w-0 flex-1 flex-col gap-4 overflow-y-auto p-4 md:p-6">
        {state.error && !st ? <p className="text-[var(--danger)]">{B.lost}</p> : null}
        {!st || !settings.data ? <Spinner aria-label={B.loading} /> : (
          <>
            {page === "onAir" ? <OnAirPage state={st} settings={settings.data} onSaved={settings.reload} /> : null}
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
    </div>
  );
}

/** OnAirBadge says at a glance whether the booth is on the air. */
function OnAirBadge({ on }: { on: boolean }) {
  return (
    <div
      className={`flex items-center gap-2 rounded-xl px-3 py-2 text-sm font-bold ${on
        ? "bg-[var(--danger)] text-white" : "bg-[var(--surface-secondary)] text-[var(--muted)]"}`}
      data-testid="booth-onair-badge"
    >
      <span aria-hidden className={`size-2.5 shrink-0 rounded-full ${on ? "animate-pulse bg-white" : "bg-[var(--muted)]"}`} />
      {on ? B.status.on : B.status.off}
    </div>
  );
}
