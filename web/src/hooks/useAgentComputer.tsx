import { agentComputerPick } from "@nexul/client-core/computerOrder";

import { useListOrderComputers } from "@/hooks/PairingHooks";
import { useChatDraftStore } from "@/stores/chatDraftStore";

// The computer picked for @Agent turns in a conversation, "" for the run order.
export const useAgentComputer = (conversationId: string) => {
  const { data: computers } = useListOrderComputers();
  const picked = useChatDraftStore((s) => s.agentComputers[conversationId]);
  const setAgentComputer = useChatDraftStore((s) => s.setAgentComputer);
  return { computers: computers ?? [], computerId: agentComputerPick(computers, picked), pick: (id: string) => setAgentComputer(conversationId, id) };
};
