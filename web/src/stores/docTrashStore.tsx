import { create } from "zustand";

export type DocTrashStore = {
  /** The project whose trash is open, or null; the row menu, the toast and the list's foot all open it here. */
  projectId: string | null;
  open: (projectId: string) => void;
  close: () => void;
};

export const useDocTrashStore = create<DocTrashStore>()((set) => ({
  projectId: null,
  open: (projectId) => set({ projectId }),
  close: () => set({ projectId: null }),
}));
