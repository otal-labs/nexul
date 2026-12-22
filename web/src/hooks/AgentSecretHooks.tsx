
import { requires } from "@nexul/client-core/requires";

import { api } from "@/api/client";
import { useChange } from "@/hooks/useChange";

// An empty secret declines the request; the value goes to the agent's harness and is never kept by Nexul.
export const useAnswerAgentSecret = (conversationId: string) =>
  useChange({
    mutationFn: requires("none", async ({ requestId, secret }: { requestId: string; secret: string }) =>
      api.post(`/api/agent/conversations/${conversationId}/secret`, { request_id: requestId, secret })),
  });
