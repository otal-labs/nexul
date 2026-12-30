import { useFocusEffect } from "expo-router";
import { useCallback } from "react";
import { create } from "zustand";

export const BAR_HEIGHT = 58;
// What a list leaves under its last row, above the phone's own bottom inset.
export const BAR_CLEARANCE = BAR_HEIGHT + 28;

interface BarStore {
  // Counted, not a flag: on a push the new screen can take the bar's place before the old one gives it back.
  hiders: number;
  hide: () => () => void;
}

export const useBarStore = create<BarStore>((set) => ({
  hiders: 0,
  hide: () => {
    set((s) => ({ hiders: s.hiders + 1 }));
    return () => set((s) => ({ hiders: s.hiders - 1 }));
  },
}));

// The bar steps aside while a focused screen has a footer of its own.
export const useHideBar = (hidden: boolean) =>
  useFocusEffect(
    useCallback(() => {
      if (!hidden) return;
      return useBarStore.getState().hide();
    }, [hidden]),
  );
