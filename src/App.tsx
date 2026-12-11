import { lazy, Suspense, type ReactNode } from "react";
import { Spinner, ToastProvider } from "@heroui/react";
import { AppShell } from "./components/AppShell";
import { useAutoLock } from "./hooks/useAutoLock";
import { useConnectionManager } from "./hooks/useActiveConnection";
import { useRoute } from "./router";
import { useAuth } from "./store/auth";

// Every screen is split out to keep the initial bundle small.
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
import { TwoFactorPrompt } from "./components/TwoFactorPrompt";
import { useAccountLoader } from "./store/account";
const AuditPage = lazy(() => import("./pages/AuditPage"));
const SatellitePage = lazy(() => import("./pages/SatellitePage"));
const SoftcamPage = lazy(() => import("./pages/SoftcamPage"));
const UsersPage = lazy(() => import("./pages/UsersPage"));
const ProfilePage = lazy(() => import("./pages/ProfilePage"));
const NotFoundPage = lazy(() => import("./pages/NotFoundPage"));
const SetupScreen = lazy(() => import("./components/auth/SetupScreen"));
const LockScreen = lazy(() => import("./components/auth/LockScreen"));

const Loading = () => (
  <div className="grid place-items-center py-24">
    <Spinner />
  </div>
);

function Page() {
  const route = useRoute();
  switch (route.name) {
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
      return <SoftcamPage />;
    case "satellite":
      return <SatellitePage />;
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

/** Nothing behind the gate runs (no connections, no polling) until the panel is open. */
function Gate({ children }: { children: ReactNode }) {
  const status = useAuth((s) => s.status);
  const restoring = useAuth((s) => s.restoring);
  if (restoring) return <Loading />;
  if (status === "setup") return <Suspense fallback={<Loading />}><SetupScreen /></Suspense>;
  if (status === "locked") return <Suspense fallback={<Loading />}><LockScreen /></Suspense>;
  return <>{children}</>;
}

function Panel() {
  useConnectionManager();
  useAccountLoader();
  useAutoLock();
  return (
    <AppShell>
      <Suspense fallback={<Loading />}>
        <Page />
      </Suspense>
    </AppShell>
  );
}

export default function App() {
  return (
    <>
      <Gate>
        <Panel />
      </Gate>
      <TwoFactorPrompt />
      <ToastProvider placement="bottom end" />
    </>
  );
}
