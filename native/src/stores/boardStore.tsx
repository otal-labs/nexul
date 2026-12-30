import { create } from "zustand";
import { createJSONStorage, persist } from "zustand/middleware";

import { kvStateStorage } from "@/lib/storage";

// One way to look at a project's tickets: all, the viewer's, the running cycle's, or the open saved view's.
export type BoardLook = "all" | "mine" | "cycle" | "view";

export type BoardStore = {
  selectedProjectId: string | null;
  // Per project, the statuses the viewer folded (true) or opened (false); one not listed keeps its default.
  folds: Record<string, Record<string, boolean>>;
  // Per project, the saved view the board shows; a view deleted on the web reads as none.
  views: Record<string, string>;
  // Per project, how the board was last looked at; one not listed shows its open view, else every ticket.
  looks: Record<string, BoardLook>;
  selectProject: (id: string) => void;
  setFolded: (projectId: string, statusId: string, folded: boolean) => void;
  openView: (projectId: string, viewId: string | null) => void;
  setLook: (projectId: string, look: BoardLook) => void;
};

// Remembers the last project the Board tab showed, how it was looked at and which of its sections are folded; the project picker is how the project changes.
export const useBoardStore = create<BoardStore>()(
  persist(
    (set) => ({
      selectedProjectId: null,
      folds: {},
      views: {},
      looks: {},
      selectProject: (id) => set({ selectedProjectId: id }),
      setFolded: (projectId, statusId, folded) =>
        set(({ folds }) => ({ folds: { ...folds, [projectId]: { ...folds[projectId], [statusId]: folded } } })),
      openView: (projectId, viewId) =>
        set(({ views, looks }) => {
          const { [projectId]: _, ...rest } = views;
          return { views: viewId ? { ...rest, [projectId]: viewId } : rest, looks: { ...looks, [projectId]: viewId ? "view" : "all" } };
        }),
      setLook: (projectId, look) => set(({ looks }) => ({ looks: { ...looks, [projectId]: look } })),
    }),
    { name: "board", storage: createJSONStorage(() => kvStateStorage) },
  ),
);
