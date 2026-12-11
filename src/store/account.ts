import { useEffect } from "react";
import { create } from "zustand";
import { AgentError, type AgentClient } from "../core/agent/api";
import type { AgentUser } from "../core/agent/types";
import { useActiveAgent } from "../hooks/useAgentClient";

type Status = "idle" | "loading" | "ready" | "none" | "error";

interface AccountState {
  /** The server this account belongs to, so a stale one is never shown for another server. */
  serverId: string | null;
  status: Status;
  user: AgentUser | null;
  set: (s: Partial<AccountState>) => void;
}

export const useAccount = create<AccountState>()((set) => ({ serverId: null, status: "idle", user: null, set }));

/** Loads the signed-in account of the active server. Mounted once; the rest reads `useAccount`. */
export function useAccountLoader(): { reload: () => void } {
  const { server, client } = useActiveAgent();
  const load = (c: AgentClient | undefined, serverId: string | undefined) => {
    const { set } = useAccount.getState();
    if (!c || !serverId) return set({ serverId: null, status: "idle", user: null });
    set({ serverId, status: "loading", user: null });
    c.me()
      .then((user) => useAccount.getState().serverId === serverId && set({ status: "ready", user }))
      .catch((error) => {
        if (useAccount.getState().serverId !== serverId) return;
        // 404: the client uses the API token (no account) or the agent has no accounts. 401/403 count the same.
        const none = error instanceof AgentError && [401, 403, 404].includes(error.status);
        set({ status: none ? "none" : "error", user: null });
      });
  };
  useEffect(() => {
    load(client, server?.id);
  }, [client, server?.id]);
  return { reload: () => load(client, server?.id) };
}

export function isAdmin(user: AgentUser | null): boolean {
  return user?.role === "admin";
}
