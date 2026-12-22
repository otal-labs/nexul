import { create } from "zustand";

import type { HeldList } from "@/utils/HeldListUtility";

export interface HeldProject {
  roleIds: HeldList;
  userIds: HeldList;
}

// The Access page's held ticks until a save: only the rows touched, each with what it held when it was.
export type AccessDraftStore = {
  projects: Record<string, HeldProject>;
  channels: Record<string, HeldList>;
  setProjects: (rows: Record<string, HeldProject>) => void;
  setChannels: (rows: Record<string, HeldList>) => void;
  clearProjects: () => void;
  clearChannels: () => void;
  clear: () => void;
};

export const useAccessDraftStore = create<AccessDraftStore>((set) => ({
  projects: {},
  channels: {},
  setProjects: (rows) => set((s) => ({ projects: { ...s.projects, ...rows } })),
  setChannels: (rows) => set((s) => ({ channels: { ...s.channels, ...rows } })),
  clearProjects: () => set({ projects: {} }),
  clearChannels: () => set({ channels: {} }),
  clear: () => set({ projects: {}, channels: {} }),
}));
