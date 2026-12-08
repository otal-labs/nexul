import { create } from "zustand";
import { createJSONStorage, persist } from "zustand/middleware";

import { kvStateStorage } from "@/lib/storage";

export type AgentComputerStore = {
  // The computer @Agent turns run on per conversation id; absent is the run order.
  picks: Record<string, string>;
  pick: (conversationId: string, computerId: string) => void;
};

export const useAgentComputerStore = create<AgentComputerStore>()(
  persist(
    (set) => ({
      picks: {},
      pick: (conversationId, computerId) =>
        set((s) => {
          const rest = Object.fromEntries(Object.entries(s.picks).filter(([id]) => id !== conversationId));
          return { picks: computerId === "" ? rest : { ...rest, [conversationId]: computerId } };
        }),
    }),
    { name: "agent-computers", storage: createJSONStorage(() => kvStateStorage) },
  ),
);
