import { useEffect, useState } from "react";
import { Button, Spinner, ToastProvider } from "@heroui/react";
import { NodoRadioMark } from "../components/NodoRadioMark";
import { AudioLines, Network, Radio, SlidersHorizontal, LogOut } from "lucide-react";
import { api, type Session } from "./api";
import { B, usePoll } from "./common";
import { LoginPage } from "./LoginPage";
import { OnAirPage } from "./OnAirPage";
import { AudioPage } from "./AudioPage";
import { OutputsPage } from "./OutputsPage";
import { NetworkPage } from "./NetworkPage";

type Page = "onAir" | "audio" | "outputs" | "network";

const PAGES: { id: Page; icon: typeof Radio }[] = [
  { id: "onAir", icon: Radio },
  { id: "audio", icon: AudioLines },
  { id: "outputs", icon: SlidersHorizontal },
  { id: "network", icon: Network },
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
  return <div className="flex min-h-dvh items-center justify-center p-6 text-center text-[var(--muted)]">{children}</div>;
}

function Booth({ cloud, onOut }: { cloud: boolean; onOut: () => void }) {
  const [page, setPage] = useState<Page>("onAir");
  const state = usePoll(api.state, 250);
  const settings = usePoll(api.settings, 0);
  const st = state.data;
  const onAir = !!st?.onAir;
  return (
    <div className="flex min-h-dvh flex-col bg-[var(--background)] md:flex-row">
      <nav aria-label={B.app} className="flex shrink-0 flex-col gap-1 border-[var(--border)] bg-[var(--surface)] p-3 md:w-56 md:border-r">
        <div className="mb-2 flex items-center gap-2 px-2 py-1">
          <NodoRadioMark size={32} />
          <span aria-hidden title={onAir ? "ON AIR" : undefined} className={`size-2.5 shrink-0 rounded-full ${onAir ? "bg-[var(--danger)]" : "bg-[var(--muted)]"}`} />
          <span className="flex min-w-0 flex-col">
            <span className="truncate text-sm font-bold">{cloud ? B.appCloud : B.app}</span>
            <span className="text-xs text-[var(--muted)]">{st ? `v${st.version}` : ""}</span>
          </span>
        </div>
        <div className="flex flex-wrap gap-1 md:flex-col">
          {PAGES.map(({ id, icon: Icon }) => (
            <Button
              key={id}
              variant={page === id ? "secondary" : "ghost"}
              className="justify-start"
              aria-current={page === id ? "page" : undefined}
              onPress={() => setPage(id)}
              data-testid={`booth-nav-${id}`}
            >
              <Icon size={16} aria-hidden />
              {B.nav[id]}
            </Button>
          ))}
        </div>
        {cloud ? (
          <Button variant="ghost" className="justify-start md:mt-auto" onPress={onOut}>
            <LogOut size={16} aria-hidden />
            {B.logout}
          </Button>
        ) : null}
      </nav>
      <main className="flex min-w-0 flex-1 flex-col gap-4 p-4 md:p-6">
        {state.error && !st ? <p className="text-[var(--danger)]">{B.lost}</p> : null}
        {!st || !settings.data ? <Spinner aria-label={B.loading} /> : (
          <>
            {page === "onAir" ? <OnAirPage state={st} settings={settings.data} onSaved={settings.reload} /> : null}
            {page === "audio" ? <AudioPage state={st} settings={settings.data} onSaved={settings.reload} /> : null}
            {page === "outputs" ? <OutputsPage state={st} settings={settings.data} onSaved={settings.reload} /> : null}
            {page === "network" ? <NetworkPage state={st} settings={settings.data} /> : null}
          </>
        )}
      </main>
    </div>
  );
}
