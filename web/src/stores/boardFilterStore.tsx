import { create } from "zustand";
import { createJSONStorage, persist } from "zustand/middleware";

import type { BoardFilters } from "@/components/board/BoardFilterBar";

interface PickedFilters {
  // The saved view they were picked over, "" for none; they stand only while that view is the open one.
  view: string;
  filters: BoardFilters;
}

interface BoardFilterStore {
  // Per project id, since columns, categories and types are a project's own.
  picked: Record<string, PickedFilters>;
  pick: (projectId: string, view: string, filters: BoardFilters) => void;
  clear: (projectId: string) => void;
}

// sessionStorage: a board keeps its filters through a ticket and back and through a reload, in this tab alone.
export const useBoardFilterStore = create<BoardFilterStore>()(
  persist(
    (set) => ({
      picked: {},
      pick: (projectId, view, filters) => set((s) => ({ picked: { ...s.picked, [projectId]: { view, filters } } })),
      clear: (projectId) => set((s) => ({ picked: Object.fromEntries(Object.entries(s.picked).filter(([id]) => id !== projectId)) })),
    }),
    { name: "board-filters", storage: createJSONStorage(() => sessionStorage) },
  ),
);
