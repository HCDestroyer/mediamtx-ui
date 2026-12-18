import { Alert, Button, useOverlayState } from "@heroui/react";
import { KeyRound } from "lucide-react";
import { useActiveServer } from "../hooks/useActiveConnection";
import { fmt, t } from "../i18n/es";
import { useAccount } from "../store/account";
import { useServers } from "../store/servers";
import { ServerFormOverlay } from "./ServerFormOverlay";

/**
 * The server refused the saved user and password (changed elsewhere, or the demo restarted with a new one). Instead of
 * every page saying "no permission", one notice says what happened and opens the server's form to type them again.
 */
export function SignInBanner() {
  const { server } = useActiveServer();
  const rejected = useAccount((s) => s.status === "rejected" && s.serverId === server?.id);
  const form = useOverlayState();
  if (!server || !rejected) return null;
  return (
    <>
      <Alert status="danger" className="mb-4" data-testid="signin-banner">
        <Alert.Indicator />
        <Alert.Content>
          <Alert.Title>{t.signIn.title}</Alert.Title>
          <Alert.Description>{fmt(t.signIn.message, { server: server.name })}</Alert.Description>
        </Alert.Content>
        <Button size="sm" variant="primary" className="shrink-0 self-center" onPress={form.open}>
          <KeyRound size={14} aria-hidden /> {t.signIn.action}
        </Button>
      </Alert>
      <ServerFormOverlay state={form} server={server} initialTab="agent" onSave={(draft) => useServers.getState().updateServer(server.id, draft)} />
    </>
  );
}
