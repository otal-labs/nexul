import { useFocusEffect } from "expo-router";
import { useCallback } from "react";

import { useBarStore } from "@/components/bar/barSpace";

// The bar steps aside while a focused screen has a footer of its own.
export const useHideBar = (hidden: boolean) =>
  useFocusEffect(
    useCallback(() => {
      if (!hidden) return;
      return useBarStore.getState().hide();
    }, [hidden]),
  );
