import { create } from "zustand";

export type HelpFilter = "all" | "input" | "output";

interface HelpState {
  open: boolean;
  /** True once the drawer was opened: the help code is only downloaded then. */
  loaded: boolean;
  filter: HelpFilter;
  query: string;
  show: (filter?: HelpFilter, query?: string) => void;
  close: () => void;
  setFilter: (filter: HelpFilter) => void;
  setQuery: (query: string) => void;
}

export const useHelp = create<HelpState>((set) => ({
  open: false,
  loaded: false,
  filter: "all",
  query: "",
  show: (filter = "all", query = "") => set({ open: true, loaded: true, filter, query }),
  close: () => set({ open: false }),
  setFilter: (filter) => set({ filter }),
  setQuery: (query) => set({ query }),
}));
