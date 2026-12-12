import { normalizeApiUrl } from "../core/http";
import { useAuth } from "../store/auth";
import { useServers } from "../store/servers";
import { useActiveAgent } from "./useAgentClient";
import { useEmbeddedAgent } from "./useEmbeddedAgent";

/**
 * Ends the session on the agent and forgets the stored password, so the next request cannot sign in again on its
 * own. A panel served by that agent drops the server and shows the agent's sign-in; elsewhere the server stays with
 * its username and asks for the password again.
 */
export function useSignOut(): ((all: boolean) => Promise<void>) | undefined {
  const { server, client } = useActiveAgent();
  const embedded = useEmbeddedAgent();
  const lock = useAuth((s) => s.lock);
  if (!server || !client) return undefined;

  return async (all) => {
    if (all) await client.logoutAll();
    else await client.logout();
    const { id, ...draft } = server;
    const servers = useServers.getState();
    if (embedded.agent && server.agent && normalizeApiUrl(server.agent.url) === normalizeApiUrl(embedded.agent.url)) {
      servers.removeServer(id);
      window.location.hash = "#/";
    } else {
      servers.updateServer(id, { ...draft, password: "", ...(draft.agent ? { agent: { ...draft.agent, password: "" } } : {}) });
      window.location.hash = "#/servers";
    }
    lock(); // with panel protection on, the panel asks for its password again
  };
}
