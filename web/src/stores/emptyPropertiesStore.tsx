import { create } from "zustand";
import { persist } from "zustand/middleware";

export type EmptyPropertiesStore = {
  // Keyed by user id, so two people sharing a browser each keep their own; a missing one is folded.
  open: Record<string, boolean>;
  setOpen: (userId: string, open: boolean) => void;
};

// Whether a ticket's properties without a value stand open, on every ticket.
export const useEmptyPropertiesStore = create<EmptyPropertiesStore>()(
  persist(
    (set) => ({
      open: {},
      setOpen: (userId, open) => set((s) => ({ open: { ...s.open, [userId]: open } })),
    }),
    { name: "empty-properties", partialize: (s) => ({ open: s.open }) },
  ),
);
