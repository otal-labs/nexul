import { agentComputerPick } from "@nexul/client-core/computerOrder";

import { useListOrderComputers } from "@/hooks/ComputerHooks";
import { useAgentComputerStore } from "@/stores/agentComputerStore";

// The computer picked for @Agent turns in a conversation, "" for the run order.
export const useAgentComputer = (conversationId: string) => {
  const { data: computers, error, isPending } = useListOrderComputers();
  const picked = useAgentComputerStore((s) => s.picks[conversationId]);
  const pick = useAgentComputerStore((s) => s.pick);
  return { computers: computers ?? [], error, isPending, computerId: agentComputerPick(computers, picked), pick: (id: string) => pick(conversationId, id) };
};
