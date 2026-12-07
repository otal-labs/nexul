import { create } from "zustand";
import { persist } from "zustand/middleware";

import type { DocSortField } from "@/models/Doc";

export type DocSortStore = {
  sortBy: DocSortField;
  // Dragged doc ids per project id; only the relative order inside a folder counts, so a folder's new order goes last.
  order: Record<string, string[]>;
  setSortBy: (sortBy: DocSortField) => void;
  setOrder: (projectId: string, ids: string[]) => void;
};

export const useDocSortStore = create<DocSortStore>()(
  persist(
    (set) => ({
      sortBy: "created_at",
      order: {},
      setSortBy: (sortBy) => set({ sortBy }),
      setOrder: (projectId, ids) =>
        set((s) => {
          const moved = new Set(ids);
          const rest = (s.order[projectId] ?? []).filter((id) => !moved.has(id));
          return { order: { ...s.order, [projectId]: [...rest, ...ids] } };
        }),
    }),
    { name: "doc-sort", partialize: (s) => ({ sortBy: s.sortBy, order: s.order }) },
  ),
);
