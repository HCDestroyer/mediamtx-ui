import { useEffect, useState } from "react";
import { detectLocalAgent } from "../core/agent/connect";
import { isNative } from "../core/native";
import { useServers } from "../store/servers";

/**
 * Address of the agent that served this panel, when there is one and no saved server uses it yet.
 * Null while looking, in the Android app, and for a panel hosted somewhere else.
 */
export function useLocalAgent(): string | null {
  const [found, setFound] = useState<string | null>(null);
  const servers = useServers((s) => s.servers);
  useEffect(() => {
    if (isNative()) return;
    let alive = true;
    void detectLocalAgent().then((url) => alive && setFound(url));
    return () => {
      alive = false;
    };
  }, []);
  return found && !servers.some((s) => s.agent?.url === found) ? found : null;
}
