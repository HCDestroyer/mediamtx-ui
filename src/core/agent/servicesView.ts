import type { AgentView } from "./types";

export type Filter = "all" | "running" | "stopped" | "problems";

/** A service that should be delivering but is not, or whose link is unhealthy. */
export function hasProblem(view: AgentView): boolean {
  const { service, status } = view;
  if (status.state !== "running") return service.enabled;
  // An event (live) input with no flow is waiting for its transmission, not failing: only the other inputs count.
  if (status.activeInput < 0 || !status.inputs.some((i) => i.up)) return true;
  if (status.outputs.some((o) => !o.up)) return true;
  return [...status.inputs, ...status.outputs].some((x) => (x.link?.lossPct ?? 0) >= 1);
}

export function matches(view: AgentView, filter: Filter, query: string): boolean {
  const running = view.status.state === "running";
  if (filter === "running" && !running) return false;
  if (filter === "stopped" && running) return false;
  if (filter === "problems" && !hasProblem(view)) return false;
  const q = query.trim().toLowerCase();
  if (!q) return true;
  const { service } = view;
  return `${service.number ?? ""} ${service.name} ${service.id} ${service.inputs.map((i) => i.url).join(" ")}`.toLowerCase().includes(q);
}
