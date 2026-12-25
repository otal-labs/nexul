import { create } from "zustand";

export type ChatDraftStore = {
  // Unsent composer text per conversation id, so leaving a thread or editing a message in it keeps what was typed.
  drafts: Record<string, string>;
  setDraft: (conversationId: string, text: string) => void;
};

// Not persisted, so a relaunch opens on a plain composer; the next account to sign in starts with none.
export const useChatDraftStore = create<ChatDraftStore>((set) => ({
  drafts: {},
  setDraft: (conversationId, text) => set((s) => ({ drafts: { ...s.drafts, [conversationId]: text } })),
}));
