import { useMutation, useQueryClient } from "@tanstack/react-query";
import { toast } from "sonner";

import { requires } from "@nexul/client-core/requires";

import { api, errorMessage } from "@/api/client";
import { upsertCachedMessage } from "@/hooks/ChatHooks";
import type { Message } from "@/models/Chat";

// Agreeing to another member's agent's question starts your own Agent on it; declining ends it (ADR 0302).
export const useDecideAsk = () => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: requires("none", async ({ messageId, accept }: { messageId: string; accept: boolean }) =>
      (await api.put<Message>(`/api/chat/messages/${messageId}/ask`, { accept })).data),
    onSuccess: (message) => upsertCachedMessage(client, message),
    onError: (error) => toast.error(errorMessage(error)),
  });
};
