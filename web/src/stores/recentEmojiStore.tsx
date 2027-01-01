import { create } from "zustand";
import { persist } from "zustand/middleware";

import { followOtherTabs } from "@/lib/otherTabs";

// One row of the picker.
const kept = 9;

export type RecentEmojiStore = {
  // Newest first.
  recent: string[];
  remember: (emoji: string) => void;
};

export const useRecentEmojiStore = create<RecentEmojiStore>()(
  persist(
    (set) => ({
      recent: [],
      remember: (emoji) => set((s) => ({ recent: [emoji, ...s.recent.filter((e) => e !== emoji)].slice(0, kept) })),
    }),
    { name: "recent-emoji", partialize: (s) => ({ recent: s.recent }) },
  ),
);

followOtherTabs(useRecentEmojiStore);
