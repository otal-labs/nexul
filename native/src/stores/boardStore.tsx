import { create } from "zustand";
import { createJSONStorage, persist } from "zustand/middleware";

import { kvStateStorage } from "@/lib/storage";

export type BoardStore = {
  selectedProjectId: string | null;
  // Per project, the statuses the viewer folded (true) or opened (false); one not listed keeps its default.
  folds: Record<string, Record<string, boolean>>;
  // Per project, the saved view the board shows; a view deleted on the web reads as none.
  views: Record<string, string>;
  selectProject: (id: string) => void;
  setFolded: (projectId: string, statusId: string, folded: boolean) => void;
  openView: (projectId: string, viewId: string | null) => void;
};

// Remembers the last project the Board tab showed and which of its sections are folded; the project picker is how the project changes.
export const useBoardStore = create<BoardStore>()(
  persist(
    (set) => ({
      selectedProjectId: null,
      folds: {},
      views: {},
      selectProject: (id) => set({ selectedProjectId: id }),
      setFolded: (projectId, statusId, folded) =>
        set(({ folds }) => ({ folds: { ...folds, [projectId]: { ...folds[projectId], [statusId]: folded } } })),
      openView: (projectId, viewId) =>
        set(({ views }) => {
          const { [projectId]: _, ...rest } = views;
          return { views: viewId ? { ...rest, [projectId]: viewId } : rest };
        }),
    }),
    { name: "board", storage: createJSONStorage(() => kvStateStorage) },
  ),
);
