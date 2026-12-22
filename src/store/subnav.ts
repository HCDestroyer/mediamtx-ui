import { useSyncExternalStore } from "react";
import { create } from "zustand";

/** One part of a page, as the sidebar lists it under the page's entry. */
export interface SubnavItem {
  id: string;
  label: string;
  /** A mark beside it: something inside needs attention, or has changes not saved yet. */
  mark?: "danger" | "warning";
}

interface SubnavState {
  items: SubnavItem[];
  selected: string;
  set: (items: SubnavItem[], selected: string) => void;
  clear: () => void;
}

/**
 * The parts of the page on screen. A page split in parts publishes them here and the sidebar shows them under the
 * page's entry, so each part is a view of its own reached from the menu (only one page is on screen at a time).
 */
export const useSubnav = create<SubnavState>((set) => ({
  items: [],
  selected: "",
  set: (items, selected) => set({ items, selected }),
  clear: () => set({ items: [], selected: "" }),
}));

function subscribe(callback: () => void): () => void {
  window.addEventListener("hashchange", callback);
  return () => window.removeEventListener("hashchange", callback);
}

/** The part named in the address (`#/settings?s=security`), or "". */
export function sectionOfHash(hash: string): string {
  const q = hash.split("?")[1] ?? "";
  return new URLSearchParams(q).get("s") ?? "";
}

/**
 * The page an address opens, without its query (`#/play?s=users` → `#/play`). What the panel keys a page by: opening
 * another part of the same page must not mount it again, or its unsaved changes are lost.
 */
export function pageOfHash(hash: string): string {
  return hash.split("?")[0] || "#/";
}

/** The address of a part of the page at `hash`: the same path with `?s=part`. */
export function hashWithSection(hash: string, id: string): string {
  return `${pageOfHash(hash)}?s=${encodeURIComponent(id)}`;
}

export function useHashSection(): string {
  return sectionOfHash(useSyncExternalStore(subscribe, () => window.location.hash));
}
