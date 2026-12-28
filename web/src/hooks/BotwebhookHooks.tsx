import { useQuery, type QueryClient } from "@tanstack/react-query";

import { requires } from "@nexul/client-core/requires";

import { api } from "@/api/client";
import { useChange } from "@/hooks/useChange";
import { useWorkspaceStore } from "@/stores/workspaceStore";
import type { BotKind, Botwebhook } from "@nexul/client-core/botwebhook";
import { followEach, type LiveFollower } from "@/lib/live";

export const getBotwebhooksKey = "getBotwebhooks";

// The deleted list is for botwebhook:write only, so it is asked for only when the viewer holds it.
export const useFetchBotwebhooks = (conversationId: string, deleted = false) => {
  const workspaceId = useWorkspaceStore((s) => s.selectedWorkspaceId);
  return useQuery({
    queryKey: [getBotwebhooksKey, conversationId, deleted],
    queryFn: async () =>
      (await api.get<Botwebhook[]>(`/api/conversations/${conversationId}/botwebhooks`, { params: deleted ? { deleted: true } : {} }))
        .data,
    enabled: conversationId !== "",
    meta: { workspaceId },
  });
};

// The caller shows a refusal (a taken name, a full conversation) inline as well.
export const useCreateBotwebhook = (conversationId: string) =>
  useChange({
    mutationFn: requires("botwebhook:write", async (input: { name: string; avatar: string; kind: BotKind; senders: string[] }) =>
      (await api.post<Botwebhook>(`/api/conversations/${conversationId}/botwebhooks`, input)).data),
    refresh: [[getBotwebhooksKey, conversationId]],
    done: "Bot created",
  });

export type BotwebhookChange = { name?: string; senders?: string[] } | { avatar: string } | { regenerate: true } | { deleted: false };

const changeToast = (change: BotwebhookChange): string => {
  if ("name" in change && change.name !== undefined) return "Bot renamed";
  if ("senders" in change) return "Senders saved";
  if ("avatar" in change) return "Avatar changed";
  if ("regenerate" in change) return "Regenerated";
  return "Bot restored";
};

export const useUpdateBotwebhook = () =>
  useChange({
    mutationFn: requires("botwebhook:write", async ({ bot, change }: { bot: Botwebhook; change: BotwebhookChange }) =>
      (await api.patch<Botwebhook>(`/api/botwebhooks/${bot.id}`, change)).data),
    refresh: (_, { bot }) => [[getBotwebhooksKey, bot.conversation_id]],
    done: (_, { change }) => changeToast(change),
  });

export const useDeleteBotwebhook = () =>
  useChange({
    mutationFn: requires("botwebhook:delete", async (bot: Botwebhook) => api.delete(`/api/botwebhooks/${bot.id}`)),
    refresh: (_, bot) => [[getBotwebhooksKey, bot.conversation_id]],
    done: "Bot deleted",
  });

const refreshCreatorsBots = (client: QueryClient, userId: string, workspaceId?: string) =>
  client.invalidateQueries({
    queryKey: [getBotwebhooksKey],
    predicate: (query) => {
      if (query.queryKey[2] !== false || (workspaceId && query.meta?.workspaceId !== workspaceId)) return false;
      const bots = query.state.data as Botwebhook[] | undefined;
      return !!bots?.some((bot) => bot.created_by === userId);
    },
  });

// An open Bots section follows a bot made, changed, deleted, or restored anywhere, its URL included.
export const botwebhookFollower: LiveFollower = {
  "role.updated": ({ workspace_id }: { workspace_id: string }, { client }) =>
    client.invalidateQueries({ queryKey: [getBotwebhooksKey], predicate: (query) => query.meta?.workspaceId === workspace_id && query.queryKey[2] === false }),
  ...followEach(
    ["workspace.member.added", "workspace.member.updated", "workspace.member.removed"],
    ({ user_id, workspace_id }: { user_id: string; workspace_id: string }, { client }) => refreshCreatorsBots(client, user_id, workspace_id),
  ),
  ...followEach(
    ["account.disabled", "account.reactivated", "account.removed", "account.restored"],
    ({ account_id }: { account_id: string }, { client }) => refreshCreatorsBots(client, account_id),
  ),
  ...followEach(
    ["botwebhook.created", "botwebhook.updated", "botwebhook.deleted", "botwebhook.restored"],
    ({ conversation_id }: { conversation_id: string }, { client }) => client.invalidateQueries({ queryKey: [getBotwebhooksKey, conversation_id] }),
  ),
  // A channel rule, or the Access page's save, can stop or start a bot by what its creator may post.
  "access.grant.changed": ({ resource_type, resource_id }: { resource_type: string; resource_id: string }, { client }) => {
    if (resource_type === "channel") return client.invalidateQueries({ queryKey: [getBotwebhooksKey, resource_id] });
    if (resource_type === "workspace") return client.invalidateQueries({ queryKey: [getBotwebhooksKey] });
    return undefined;
  },
};
