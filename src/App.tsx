import { lazy, Suspense, useEffect, useState, type ReactNode } from "react";
import { ToastProvider } from "@heroui/react";
import { t } from "./i18n/es";
import { ErrorBoundary, Loading } from "./components/ErrorBoundary";
import { AppShell } from "./components/AppShell";
import { useAutoLock } from "./hooks/useAutoLock";
import { useConnectionManager } from "./hooks/useActiveConnection";
import { useRoute } from "./router";
import { normalizeApiUrl } from "./core/http";
import { EmbeddedEntry } from "./components/EmbeddedEntry";
import { useEmbeddedAgent } from "./hooks/useEmbeddedAgent";
import { useAuth } from "./store/auth";
import { selectActiveServer, useServers } from "./store/servers";
import { pageOfHash } from "./store/subnav";

// Every screen is split out to keep the initial bundle small.
const HomePage = lazy(() => import("./pages/HomePage"));
const ChannelsPage = lazy(() => import("./pages/ChannelsPage"));
const ChannelDetailPage = lazy(() => import("./pages/ChannelDetailPage"));
const ServersPage = lazy(() => import("./pages/ServersPage"));
const SettingsPage = lazy(() => import("./pages/SettingsPage"));
const ConnectionsPage = lazy(() => import("./pages/ConnectionsPage"));
const ServicesPage = lazy(() => import("./pages/ServicesPage"));
const ConfigPage = lazy(() => import("./pages/ConfigPage"));
const BinariesPage = lazy(() => import("./pages/BinariesPage"));
const SystemPage = lazy(() => import("./pages/SystemPage"));
const PlayPage = lazy(() => import("./pages/PlayPage"));
import { ConfirmPasswordPrompt } from "./components/ConfirmPasswordPrompt";
import { TwoFactorPrompt } from "./components/TwoFactorPrompt";
import { useAccount, useAccountLoader } from "./store/account";
import { useAgentInfoLoader, useHasModule, useNodeTitle } from "./store/agentInfo";
const AuditPage = lazy(() => import("./pages/AuditPage"));
const SatellitePage = lazy(() => import("./pages/SatellitePage"));
const IptvPage = lazy(() => import("./pages/IptvPage"));
const ServicePage = lazy(() => import("./pages/ServicePage"));
const RestreamPage = lazy(() => import("./pages/RestreamPage"));
const RadioPage = lazy(() => import("./pages/RadioPage"));
const LandingPage = lazy(() => import("./pages/LandingPage"));
const MulticastPage = lazy(() => import("./pages/MulticastPage"));
const SoftcamPage = lazy(() => import("./pages/SoftcamPage"));
const LicensesPage = lazy(() => import("./pages/LicensesPage"));
const UsersPage = lazy(() => import("./pages/UsersPage"));
const ProfilePage = lazy(() => import("./pages/ProfilePage"));
const NotFoundPage = lazy(() => import("./pages/NotFoundPage"));
const ResellerHome = lazy(() => import("./pages/resellers/ResellerHome"));
const SetupScreen = lazy(() => import("./components/auth/SetupScreen"));
const LockScreen = lazy(() => import("./components/auth/LockScreen"));


/** A page of an optional module: an agent whose edition lacks the module answers "not found" for it. */
function ModulePage({ module, children }: { module: string; children: ReactNode }) {
  return useHasModule(module) ? <>{children}</> : <NotFoundPage />;
}

function Page() {
  const route = useRoute();
  const role = useAccount((s) => (s.status === "ready" ? s.user?.role : undefined));
  // A reseller reaches only its own lines (and its profile, servers and local settings); every other page would
  // only show refusals.
  if (role === "reseller" && !["profile", "servers", "settings"].includes(route.name)) return <ResellerHome />;
  switch (route.name) {
    case "home":
      return <HomePage />;
    case "channels":
      return <ChannelsPage />;
    case "channel":
      return <ChannelDetailPage name={route.channel} />;
    case "connections":
      return <ConnectionsPage />;
    case "services":
      return <ServicesPage />;
    case "config":
      return <ConfigPage />;
    case "binaries":
      return <BinariesPage />;
    case "system":
      return <SystemPage />;
    case "audit":
      return <AuditPage />;
    case "softcam":
      return <ModulePage module="descramble"><SoftcamPage /></ModulePage>;
    case "satellite":
      return <ModulePage module="dvb"><SatellitePage /></ModulePage>;
    case "iptv":
      return <ModulePage module="iptv"><IptvPage /></ModulePage>;
    case "multicast":
      return <ModulePage module="multicast"><MulticastPage /></ModulePage>;
    case "service":
      return <ModulePage module="service"><ServicePage /></ModulePage>;
    case "radio":
      return <ModulePage module="radio"><RadioPage /></ModulePage>;
    case "restream":
      return <ModulePage module="restream"><RestreamPage /></ModulePage>;
    case "landing":
      return <ModulePage module="landing"><LandingPage /></ModulePage>;
    case "licenses":
      return <LicensesPage />;
    case "users":
      return <UsersPage />;
    case "profile":
      return <ProfilePage />;
    case "play":
      return <PlayPage />;
    case "servers":
      return <ServersPage />;
    case "settings":
      return <SettingsPage />;
    default:
      return <NotFoundPage />;
  }
}

/**
 * Nothing behind the gate runs (no connections, no polling) until the panel is open.
 *
 * A panel served by an agent does not ask for a local lock or a server list: it is already at the agent, so the
 * only question is the agent's own sign-in.
 */
function Gate({ children }: { children: ReactNode }) {
  const status = useAuth((s) => s.status);
  const restoring = useAuth((s) => s.restoring);
  const skipSetup = useAuth((s) => s.skipSetup);
  const servers = useServers((s) => s.servers);
  const embedded = useEmbeddedAgent();
  const [other, setOther] = useState(false);

  // The local lock is optional and stays available in Settings; it should not stand in front of the agent's sign-in.
  useEffect(() => {
    if (status === "setup" && embedded.agent) skipSetup();
  }, [status, embedded.agent, skipSetup]);

  if (restoring) return <Loading />;
  if (status === "setup") {
    if (embedded.checking || embedded.agent) return <Loading />;
    return <Suspense fallback={<Loading />}><SetupScreen /></Suspense>;
  }
  if (status === "locked") return <Suspense fallback={<Loading />}><LockScreen /></Suspense>;

  if (embedded.agent && !other) {
    const url = normalizeApiUrl(embedded.agent.url);
    if (!servers.some((s) => s.agent && normalizeApiUrl(s.agent.url) === url)) {
      return <EmbeddedEntry agent={embedded.agent} onOther={() => { setOther(true); window.location.hash = "#/servers"; }} />;
    }
  } else if (embedded.checking && servers.length === 0) {
    return <Loading />; // do not flash an empty panel while finding out whether an agent serves it
  }
  return <>{children}</>;
}

/** useHash is the address after #, kept current. */
function useHash() {
  const [hash, setHash] = useState(window.location.hash);
  useEffect(() => {
    const on = () => setHash(window.location.hash);
    window.addEventListener("hashchange", on);
    return () => window.removeEventListener("hashchange", on);
  }, []);
  return hash;
}

function Panel() {
  useConnectionManager();
  useAccountLoader();
  useAgentInfoLoader();
  // The tab reads the node's name; the default "Este equipo" says nothing, so then it stays "Nodo".
  useNodeTitle(useServers(selectActiveServer), t.entry.serverName);
  useAutoLock();
  const route = useHash();
  return (
    <AppShell>
      {/* Keyed by the page: going to another page clears an error of the last one. Not by the whole address: a part of
          the same page (?s=users) must not mount it again, or what was being edited there is lost. */}
      <ErrorBoundary inline key={pageOfHash(route)}>
        <Suspense fallback={<Loading />}>
          <Page />
        </Suspense>
      </ErrorBoundary>
    </AppShell>
  );
}

export default function App() {
  return (
    <ErrorBoundary>
      <Gate>
        <Panel />
      </Gate>
      <TwoFactorPrompt />
      <ConfirmPasswordPrompt />
      <ToastProvider placement="bottom end" />
    </ErrorBoundary>
  );
}
