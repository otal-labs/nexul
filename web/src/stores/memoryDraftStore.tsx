import { create } from "zustand";

export interface MemoryFields {
  title: string;
  when_to_use: string;
  body: string;
}

export interface MemoryDraft {
  // The version the edit started from, sent as expected_version so a newer save refuses it.
  base: number;
  fields: MemoryFields;
}

interface MemoryDraftStore {
  drafts: Record<string, MemoryDraft>;
  setDraft: (memoryId: string, draft: MemoryDraft) => void;
  drop: (memoryId: string) => void;
}

// Unsaved edits per memory id, in this tab's memory: another memory or page keeps them, and never takes them for its own.
export const useMemoryDraftStore = create<MemoryDraftStore>()((set) => ({
  drafts: {},
  setDraft: (memoryId, draft) => set((s) => ({ drafts: { ...s.drafts, [memoryId]: draft } })),
  drop: (memoryId) => set((s) => ({ drafts: Object.fromEntries(Object.entries(s.drafts).filter(([id]) => id !== memoryId)) })),
}));
