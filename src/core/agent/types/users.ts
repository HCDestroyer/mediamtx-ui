// Accounts and roles of the agent. Part of the nodo-agent API types (src/core/agent/types.ts).

export type AgentRole = "admin" | "operator" | "support" | "tech" | "viewer" | "reseller";

/** An account of the agent, as the panel may see it (no secrets). */
/** A role the administrator made: "custom:<id>". */
export type CustomRoleId = `custom:${string}`;
export type AgentRoleId = AgentRole | CustomRoleId;
export type AreaAccess = "none" | "read" | "write";

/** A custom role: its name and what each area (a menu entry) allows. */
export interface CustomRole {
  id: CustomRoleId;
  name: string;
  areas: Record<string, AreaAccess>;
}

export interface AgentUser {
  name: string;
  role: AgentRoleId;
  /** For a custom role (only in /auth/me): its name and areas. */
  roleName?: string;
  areas?: Record<string, AreaAccess>;
  disabled: boolean;
  twoFactor: boolean;
  recoveryLeft: number;
  created?: number;
  lastLogin?: number;
}
