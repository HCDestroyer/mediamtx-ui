import { useEffect, useState } from "react";
import { detectEmbeddedAgent, type EmbeddedAgent } from "../core/agent/connect";
import { isNative } from "../core/native";

/** One probe per page load, shared by everything that asks. */
let probe: Promise<EmbeddedAgent | null> | null = null;
const detect = () => (probe ??= isNative() ? Promise.resolve(null) : detectEmbeddedAgent());

export interface EmbeddedState {
  /** True until the probe answers (a couple of seconds at most). */
  checking: boolean;
  /** The agent that serves this panel, or null for a panel hosted elsewhere and for the phone app. */
  agent: EmbeddedAgent | null;
}

/** Is this panel being served by a Nodo agent? Then it can enter that agent directly. */
export function useEmbeddedAgent(): EmbeddedState {
  const [state, setState] = useState<EmbeddedState>({ checking: true, agent: null });
  useEffect(() => {
    let alive = true;
    void detect().then((agent) => alive && setState({ checking: false, agent }));
    return () => {
      alive = false;
    };
  }, []);
  return state;
}
