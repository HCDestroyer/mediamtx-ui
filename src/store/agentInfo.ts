import { useEffect } from "react";
import { create } from "zustand";
import type { AgentClient } from "../core/agent/api";
import { PRODUCT_NAME, productOf, type Product } from "../core/product";
import { useActiveAgent } from "../hooks/useAgentClient";

interface AgentInfoState {
  /** The server these modules belong to, so a stale list is never used for another server. */
  serverId: string | null;
  /** Edition of the agent ("full", "site"...); null while unknown. */
  edition: string | null;
  /** Optional modules of the agent; null while unknown or for an agent older than editions (it has them all). */
  modules: string[] | null;
  /** Modules that are there but turned off: only the page that turns them on is shown. */
  off: string[];
  /** Whether the agent reaches a MediaMTX; null while unknown. */
  mediamtx: boolean | null;
  /** The node's own name, set on the agent; null while unknown or when none was set. */
  name: string | null;
  set: (s: Partial<AgentInfoState>) => void;
}

export const useAgentInfo = create<AgentInfoState>()((set) => ({ serverId: null, edition: null, modules: null, off: [], mediamtx: null, name: null, set }));

/** Marks a module of the server in use as turned on or off, right after its switch is saved. */
export function setModuleOff(name: string, isOff: boolean): void {
  const { off, set } = useAgentInfo.getState();
  const rest = off.filter((m) => m !== name);
  set({ off: isOff ? [...rest, name] : rest });
}

/** Loads the edition and modules of the active server. Mounted once; the rest reads `useAgentInfo`. */
export function useAgentInfoLoader(): void {
  const { server, client } = useActiveAgent();
  useEffect(() => {
    const load = (c: AgentClient | undefined, serverId: string | undefined, again = false) => {
      const { set } = useAgentInfo.getState();
      if (!c || !serverId) return set({ serverId: null, edition: null, modules: null, off: [], mediamtx: null, name: null });
      if (!again) set({ serverId, edition: null, modules: null, off: [], mediamtx: null, name: null });
      c.info()
        .then((info) => {
          if (useAgentInfo.getState().serverId !== serverId) return;
          set({
            edition: info.edition ?? null,
            modules: Array.isArray(info.modules) ? info.modules : null,
            off: Array.isArray(info.off) ? info.off : [],
            mediamtx: typeof info.mediamtx === "boolean" ? info.mediamtx : null,
            name: typeof info.name === "string" && info.name.trim() ? info.name.trim() : null,
          });
        })
        .catch(() => undefined); // unknown: every page stays visible, as with an older agent
    };
    load(client, server?.id);
    // Somebody may have turned a module on, or updated the server, while this tab was behind: it looks again on return.
    const back = () => { if (document.visibilityState === "visible") load(client, server?.id, true); };
    document.addEventListener("visibilitychange", back);
    window.addEventListener("focus", back);
    return () => {
      document.removeEventListener("visibilitychange", back);
      window.removeEventListener("focus", back);
    };
  }, [client, server?.id]);
}

/** The name to show for a server: the node's own name when it is the active one and has one, else the panel's. */
export function useServerLabel(): (server: { id: string; name: string }) => string {
  const serverId = useAgentInfo((s) => s.serverId);
  const name = useAgentInfo((s) => s.name);
  return (server) => (name && server.id === serverId ? name : server.name);
}

/** The product to show: Nodo, or Nodo Radio on its edition. */
export function useProduct(): Product {
  return productOf(useAgentInfo((s) => s.edition), document.documentElement.dataset.product);
}

/** Keeps the browser tab titled after the node in use ("Hotel Centro · Nodo"), so tabs on two Nodos tell apart. */
export function useNodeTitle(server: { id: string; name: string } | null | undefined, fallback: string): void {
  const label = useServerLabel();
  const title = server ? label(server) : "";
  const product = PRODUCT_NAME[useProduct()];
  useEffect(() => {
    document.title = title && title !== fallback ? `${title} · ${product}` : product;
  }, [title, fallback, product]);
}

/**
 * Whether the agent has a module. While the list is unknown (loading, an older agent, or no agent at all) the answer
 * is yes: hiding a page the agent does have would be worse than showing one that answers "not available".
 */
export function hasModule(modules: string[] | null, name: string | undefined): boolean {
  return !name || modules === null || modules.includes(name);
}

/** Whether the agent has a module and it is turned on. Unlike `hasModule`, an unknown list is a no. */
export function moduleOn(modules: string[] | null, off: readonly string[], name: string): boolean {
  return Boolean(modules?.includes(name)) && !off.includes(name);
}

/** Shortcut for components: does the active agent have this module? */
export function useHasModule(name: string): boolean {
  return useAgentInfo((s) => hasModule(s.modules, name));
}
