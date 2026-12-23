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
  // A save landed as `version`: its text is no draft any more, and what was typed since starts from it.
  saved: (memoryId: string, sent: MemoryFields, version: number) => void;
}

const without = (drafts: Record<string, MemoryDraft>, memoryId: string) => Object.fromEntries(Object.entries(drafts).filter(([id]) => id !== memoryId));

const sameFields = (a: MemoryFields, b: MemoryFields) => a.title === b.title && a.when_to_use === b.when_to_use && a.body === b.body;

// Unsaved edits per memory id, in this tab's memory: another memory or page keeps them, and never takes them for its own.
export const useMemoryDraftStore = create<MemoryDraftStore>()((set) => ({
  drafts: {},
  setDraft: (memoryId, draft) => set((s) => ({ drafts: { ...s.drafts, [memoryId]: draft } })),
  drop: (memoryId) => set((s) => ({ drafts: without(s.drafts, memoryId) })),
  saved: (memoryId, sent, version) =>
    set((s) => {
      const draft = s.drafts[memoryId];
      if (!draft) return s;
      if (sameFields(draft.fields, sent)) return { drafts: without(s.drafts, memoryId) };
      return { drafts: { ...s.drafts, [memoryId]: { ...draft, base: version } } };
    }),
}));
