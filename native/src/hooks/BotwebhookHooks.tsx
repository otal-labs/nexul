import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";

import type { BotKind, Botwebhook } from "@nexul/client-core/botwebhook";
import { requires } from "@nexul/client-core/requires";

import { api } from "@/api/client";
import { defineQuery } from "@/lib/liveQuery";

export const getBotwebhooksKey = "getBotwebhooks";

// Not cached until pushed: a post or a dropped mail moves a bot's counts with no frame, so opening the screen reads them again.
const botwebhooksQuery = defineQuery({
  key: getBotwebhooksKey,
  fetch: (conversationId: string, deleted: boolean) =>
    api.get<Botwebhook[]>(`/api/conversations/${encodeURIComponent(conversationId)}/botwebhooks${deleted ? "?deleted=true" : ""}`),
  refreshes: {
    "botwebhook.created": { key: (p) => p.conversation_id },
    "botwebhook.updated": { key: (p) => p.conversation_id },
    "botwebhook.deleted": { key: (p) => p.conversation_id },
    "botwebhook.restored": { key: (p) => p.conversation_id },
    "access.grant.changed": { key: (p) => p.resource_id },
  },
  kept: false,
});

// The deleted list is for botwebhook:write only, so it is asked for only when the viewer holds it.
export const useFetchBotwebhooks = (conversationId: string, deleted = false, enabled = true) =>
  useQuery({ ...botwebhooksQuery.options(conversationId, deleted), enabled: enabled && conversationId !== "" });

const useRefetchBots = () => {
  const client = useQueryClient();
  return (conversationId: string) => client.invalidateQueries({ queryKey: [getBotwebhooksKey, conversationId] });
};

export const useCreateBotwebhook = (conversationId: string) => {
  const refetch = useRefetchBots();
  return useMutation({
    mutationFn: requires("botwebhook:write", (input: { name: string; kind: BotKind; senders: string[] }) =>
      api.post<Botwebhook>(`/api/conversations/${encodeURIComponent(conversationId)}/botwebhooks`, { ...input, avatar: "" })),
    onSuccess: () => refetch(conversationId),
  });
};

export type BotwebhookChange = { name?: string; senders?: string[] } | { regenerate: true } | { deleted: false };

export const useUpdateBotwebhook = () => {
  const refetch = useRefetchBots();
  return useMutation({
    mutationFn: requires("botwebhook:write", ({ bot, change }: { bot: Botwebhook; change: BotwebhookChange }) =>
      api.patch<Botwebhook>(`/api/botwebhooks/${bot.id}`, change)),
    onSuccess: (_saved, { bot }) => refetch(bot.conversation_id),
  });
};

export const useDeleteBotwebhook = () => {
  const refetch = useRefetchBots();
  return useMutation({
    mutationFn: requires("botwebhook:delete", (bot: Botwebhook) => api.delete<null>(`/api/botwebhooks/${bot.id}`)),
    onSuccess: (_result, bot) => refetch(bot.conversation_id),
  });
};
