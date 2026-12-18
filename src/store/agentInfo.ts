import { useEffect } from "react";
import { create } from "zustand";
import type { AgentClient } from "../core/agent/api";
import { useActiveAgent } from "../hooks/useAgentClient";

interface AgentInfoState {
  /** The server these modules belong to, so a stale list is never used for another server. */
  serverId: string | null;
  /** Edition of the agent ("full", "site"...); null while unknown. */
  edition: string | null;
  /** Optional modules of the agent; null while unknown or for an agent older than editions (it has them all). */
  modules: string[] | null;
  /** Whether the agent reaches a MediaMTX; null while unknown. */
  mediamtx: boolean | null;
  set: (s: Partial<AgentInfoState>) => void;
}

export const useAgentInfo = create<AgentInfoState>()((set) => ({ serverId: null, edition: null, modules: null, mediamtx: null, set }));

/** Loads the edition and modules of the active server. Mounted once; the rest reads `useAgentInfo`. */
export function useAgentInfoLoader(): void {
  const { server, client } = useActiveAgent();
  useEffect(() => {
    const load = (c: AgentClient | undefined, serverId: string | undefined) => {
      const { set } = useAgentInfo.getState();
      if (!c || !serverId) return set({ serverId: null, edition: null, modules: null, mediamtx: null });
      set({ serverId, edition: null, modules: null, mediamtx: null });
      c.info()
        .then((info) => {
          if (useAgentInfo.getState().serverId !== serverId) return;
          set({
            edition: info.edition ?? null,
            modules: Array.isArray(info.modules) ? info.modules : null,
            mediamtx: typeof info.mediamtx === "boolean" ? info.mediamtx : null,
          });
        })
        .catch(() => undefined); // unknown: every page stays visible, as with an older agent
    };
    load(client, server?.id);
  }, [client, server?.id]);
}

/**
 * Whether the agent has a module. While the list is unknown (loading, an older agent, or no agent at all) the answer
 * is yes: hiding a page the agent does have would be worse than showing one that answers "not available".
 */
export function hasModule(modules: string[] | null, name: string | undefined): boolean {
  return !name || modules === null || modules.includes(name);
}

/** Shortcut for components: does the active agent have this module? */
export function useHasModule(name: string): boolean {
  return useAgentInfo((s) => hasModule(s.modules, name));
}
