import { useAccount } from "../store/account";

/** Whether the person signed in is a reseller: it sees only its lines, nothing technical of Nodo. */
export function useIsReseller(): boolean {
  return useAccount((s) => s.status === "ready" && s.user?.role === "reseller");
}
