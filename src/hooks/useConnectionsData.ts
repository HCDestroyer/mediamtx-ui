import { useEffect, useRef, useState } from "react";
import { collectRejections, collectServiceConnections, type ServiceConn, type ServiceRejection } from "../core/agent/serviceConnections";
import type { AgentClient } from "../core/agent/api";
import { ApiError, type ApiClient } from "../core/mediamtx/api";
import { BitrateTracker, type Rate } from "../core/mediamtx/bitrate";
import { listConnections, type Connection, type Proto } from "../core/mediamtx/connections";

export interface MediaMtxData {
  /** Null until the first answer. */
  list: Connection[] | null;
  rates: Map<string, Rate | null>;
  unavailable: Proto[];
  problem: "unauthorized" | "unreachable" | null;
  now: number;
  remove: (key: string) => void;
}

/** Polls the MediaMTX connections of the active server; does nothing while there is no client. */
export function useMediaMtxConnections(client: ApiClient | null, pollMs: number): MediaMtxData {
  const [list, setList] = useState<Connection[] | null>(null);
  const [rates, setRates] = useState<Map<string, Rate | null>>(new Map());
  const [unavailable, setUnavailable] = useState<Proto[]>([]);
  const [problem, setProblem] = useState<MediaMtxData["problem"]>(null);
  const [now, setNow] = useState(() => Date.now());
  const tracker = useRef(new BitrateTracker());

  useEffect(() => {
    setList(null);
    setProblem(null);
    if (!client) return;
    let alive = true;
    tracker.current.reset();
    const load = async () => {
      try {
        const result = await listConnections(client);
        if (!alive) return;
        const at = Date.now();
        const samples = new Map(result.connections.map((c) => [c.key, { bytesIn: c.inBytes, bytesOut: c.outBytes }]));
        setRates(tracker.current.update(samples, at));
        setList(result.connections);
        setUnavailable(result.unavailable);
        setProblem(null);
        setNow(at);
      } catch (error) {
        if (!alive) return;
        setProblem(error instanceof ApiError && (error.status === 401 || error.status === 403) ? "unauthorized" : "unreachable");
      }
    };
    void load();
    const id = setInterval(() => void load(), pollMs);
    return () => {
      alive = false;
      clearInterval(id);
    };
  }, [client, pollMs]);

  return { list, rates, unavailable, problem, now, remove: (key) => setList((cur) => cur?.filter((c) => c.key !== key) ?? null) };
}

export interface NodoData {
  list: ServiceConn[] | null;
  rejected: ServiceRejection[];
  failed: boolean;
  now: number;
}

/** Polls the SRT peers, Play viewers and refused attempts of the agent's own channels. */
export function useNodoConnections(client: AgentClient | undefined, pollMs: number): NodoData {
  const [list, setList] = useState<ServiceConn[] | null>(null);
  const [rejected, setRejected] = useState<ServiceRejection[]>([]);
  const [failed, setFailed] = useState(false);
  const [now, setNow] = useState(() => Date.now());

  useEffect(() => {
    setList(null);
    setRejected([]);
    setFailed(false);
    if (!client) return;
    let alive = true;
    const load = async () => {
      try {
        const [views, viewers] = await Promise.all([client.list(), client.playClients().catch(() => [])]);
        if (!alive) return;
        setList(collectServiceConnections(views, viewers));
        setRejected(collectRejections(views));
        setFailed(false);
        setNow(Date.now());
      } catch {
        if (alive) setFailed(true);
      }
    };
    void load();
    const id = setInterval(() => void load(), Math.max(pollMs, 2000));
    return () => {
      alive = false;
      clearInterval(id);
    };
  }, [client, pollMs]);

  return { list, rejected, failed, now };
}
