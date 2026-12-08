import { create } from "zustand";
import { persist } from "zustand/middleware";

export type ChatDraftStore = {
  // Unsent composer text per conversation id, so leaving a chat keeps what was typed there.
  drafts: Record<string, string>;
  setDraft: (conversationId: string, text: string) => void;
  // The computer @Agent turns run on per conversation id; absent is the run order.
  agentComputers: Record<string, string>;
  setAgentComputer: (conversationId: string, computerId: string) => void;
};

const without = (record: Record<string, string>, key: string) => Object.fromEntries(Object.entries(record).filter(([id]) => id !== key));

export const useChatDraftStore = create<ChatDraftStore>()(
  persist(
    (set) => ({
      drafts: {},
      setDraft: (conversationId, text) =>
        set((s) => {
          const rest = without(s.drafts, conversationId);
          if (text === "") return { drafts: rest };
          return { drafts: { ...rest, [conversationId]: text } };
        }),
      agentComputers: {},
      setAgentComputer: (conversationId, computerId) =>
        set((s) => {
          const rest = without(s.agentComputers, conversationId);
          if (computerId === "") return { agentComputers: rest };
          return { agentComputers: { ...rest, [conversationId]: computerId } };
        }),
    }),
    { name: "chat-drafts", partialize: (s) => ({ drafts: s.drafts, agentComputers: s.agentComputers }) },
  ),
);
