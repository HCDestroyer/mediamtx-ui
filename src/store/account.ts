import { fmt, t } from "../i18n/es";
import { useEffect } from "react";
import { create } from "zustand";
import { AgentError, type AgentClient } from "../core/agent/api";
import type { AgentUser } from "../core/agent/types";
import { useActiveAgent } from "../hooks/useAgentClient";

/** rejected: the server refused the saved user and password (changed elsewhere, or the user was removed). */
type Status = "idle" | "loading" | "ready" | "none" | "rejected" | "error";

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
        // 404: the client uses the API token (no account) or the agent has no accounts. 401: what it signs in with
        // no longer works, so it can see nothing: the panel asks to sign in again instead of showing every page broken.
        if (error instanceof AgentError && error.status === 401) return set({ status: "rejected", user: null });
        const none = error instanceof AgentError && [403, 404].includes(error.status);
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

/** The role's name for people: a fixed role's own, or the custom role's name (from /auth/me or the roles list). */
export function roleLabel(role: string, customName?: string): string {
  if (role.startsWith("custom:")) return customName || role.slice("custom:".length);
  return (t.account.roles as Record<string, string>)[role] ?? role;
}

/** What a fixed role is for; a custom role's help counts its open areas. */
export function roleHelpText(user: { role: string; areas?: Record<string, string> }): string {
  if (user.role.startsWith("custom:")) return fmt(t.users.rolesTab.customHelp, { n: Object.keys(user.areas ?? {}).length });
  return (t.account.roleHelp as Record<string, string>)[user.role] ?? "";
}
