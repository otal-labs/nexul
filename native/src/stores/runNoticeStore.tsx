import { create } from "zustand";

type RunNoticeStore = {
  // By trail id: what the server told the starter as the run started, such as a tripped loop breaker.
  notices: Record<string, string>;
  note: (trailId: string, notice: string) => void;
};

// The server answers the start with the notice and never stores it, so a refetch of the run would lose it; it lives here for this session.
export const useRunNoticeStore = create<RunNoticeStore>()((set) => ({
  notices: {},
  note: (trailId, notice) => set((s) => ({ notices: { ...s.notices, [trailId]: notice } })),
}));
