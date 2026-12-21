import { create } from "zustand";
import { persist } from "zustand/middleware";

import type { Lane } from "@nexul/client-core/ticketLane";

export type InboxFilter = "unread" | "all";

export type InboxFilterStore = {
  filter: InboxFilter;
  setFilter: (filter: InboxFilter) => void;
  /** The lane the inbox's Needs you section shows. */
  lane: Lane;
  setLane: (lane: Lane) => void;
};

export const useInboxFilterStore = create<InboxFilterStore>()(
  persist(
    (set) => ({
      filter: "all",
      setFilter: (filter) => set({ filter }),
      lane: "needs_you",
      setLane: (lane) => set({ lane }),
    }),
    { name: "inbox-filter", partialize: (s) => ({ filter: s.filter, lane: s.lane }) },
  ),
);
