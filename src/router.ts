import { useSyncExternalStore } from "react";

export type Route =
  | { name: "home" }
  | { name: "channels" }
  | { name: "channel"; channel: string }
  | { name: "connections" }
  | { name: "services" }
  | { name: "config" }
  | { name: "binaries" }
  | { name: "system" }
  | { name: "audit" }
  | { name: "users" }
  | { name: "licenses" }
  | { name: "satellite" }
  | { name: "iptv"; tab?: string }
  | { name: "service"; tab?: string }
  | { name: "landing"; tab?: string }
  | { name: "radio"; tab?: string }
  | { name: "restream"; tab?: string; id?: string }
  | { name: "multicast" }
  | { name: "softcam" }
  | { name: "profile" }
  | { name: "play" }
  | { name: "servers" }
  | { name: "settings" }
  | { name: "not-found" };

/** Parses a hash such as `#/channels/canal63`. Minimal on purpose. */
export function parseHash(hash: string): Route {
  const path = hash.replace(/^#/, "").split("?")[0] ?? "";
  const parts = path.split("/").filter(Boolean).map(decodeURIComponent);
  const [first, second] = parts;
  if (parts.length === 0 || (parts.length === 1 && first === "home")) return { name: "home" };
  if (first === "channels" && second && parts.length === 2) return { name: "channel", channel: second };
  if (parts.length === 1 && first === "channels") return { name: "channels" };
  if (parts.length === 1 && first === "connections") return { name: "connections" };
  if (parts.length === 1 && first === "play") return { name: "play" };
  if (parts.length === 1 && first === "system") return { name: "system" };
  if (parts.length === 1 && first === "audit") return { name: "audit" };
  if (parts.length === 1 && first === "softcam") return { name: "softcam" };
  if (parts.length === 1 && first === "satellite") return { name: "satellite" };
  if (parts.length === 1 && first === "iptv") return { name: "iptv" };
  if (parts.length === 2 && first === "iptv" && /^[a-z]+$/.test(second ?? "")) return { name: "iptv", tab: second };
  if (parts.length === 1 && first === "service") return { name: "service" };
  if (parts.length === 2 && first === "service" && /^[a-z]+$/.test(second ?? "")) return { name: "service", tab: second };
  if (parts.length === 1 && first === "landing") return { name: "landing" };
  if (parts.length === 2 && first === "landing" && /^[a-z]+$/.test(second ?? "")) return { name: "landing", tab: second };
  if (parts.length === 1 && first === "radio") return { name: "radio" };
  if (parts.length === 2 && first === "radio" && /^[a-z]+$/.test(second ?? "")) return { name: "radio", tab: second };
  if (parts.length === 1 && first === "restream") return { name: "restream" };
  if (parts.length === 2 && first === "restream" && /^[a-z]+$/.test(second ?? "")) return { name: "restream", tab: second };
  if (parts.length === 3 && first === "restream" && second === "live") return { name: "restream", tab: "live", id: parts[2] };
  if (parts.length === 1 && first === "multicast") return { name: "multicast" };
  if (parts.length === 1 && first === "users") return { name: "users" };
  if (parts.length === 1 && first === "licenses") return { name: "licenses" };
  if (parts.length === 1 && first === "profile") return { name: "profile" };
  if (parts.length === 1 && first === "binaries") return { name: "binaries" };
  if (parts.length === 1 && first === "config") return { name: "config" };
  if (parts.length === 1 && first === "services") return { name: "services" };
  if (parts.length === 1 && first === "servers") return { name: "servers" };
  if (parts.length === 1 && first === "settings") return { name: "settings" };
  return { name: "not-found" };
}

export function hrefFor(route: Exclude<Route, { name: "not-found" }>): string {
  switch (route.name) {
    case "home":
      return "#/";
    case "channels":
      return "#/channels";
    case "channel":
      return `#/channels/${encodeURIComponent(route.channel)}`;
    case "connections":
      return "#/connections";
    case "play":
      return "#/play";
    case "system":
      return "#/system";
    case "audit":
      return "#/audit";
    case "satellite":
      return "#/satellite";
    case "iptv":
      return route.tab ? `#/iptv/${route.tab}` : "#/iptv";
    case "service":
      return route.tab ? `#/service/${route.tab}` : "#/service";
    case "radio":
      return route.tab ? `#/radio/${route.tab}` : "#/radio";
    case "restream":
      return route.id ? `#/restream/live/${encodeURIComponent(route.id)}` : route.tab ? `#/restream/${route.tab}` : "#/restream";
    case "landing":
      return route.tab ? `#/landing/${route.tab}` : "#/landing";
    case "multicast":
      return "#/multicast";
    case "softcam":
      return "#/softcam";
    case "users":
      return "#/users";
    case "licenses":
      return "#/licenses";
    case "profile":
      return "#/profile";
    case "binaries":
      return "#/binaries";
    case "config":
      return "#/config";
    case "services":
      return "#/services";
    case "servers":
      return "#/servers";
    case "settings":
      return "#/settings";
  }
}

function subscribe(callback: () => void): () => void {
  window.addEventListener("hashchange", callback);
  return () => window.removeEventListener("hashchange", callback);
}

export function useRoute(): Route {
  const hash = useSyncExternalStore(subscribe, () => window.location.hash);
  return parseHash(hash);
}
