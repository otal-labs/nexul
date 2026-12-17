import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useMemo } from "react";
import { toast } from "sonner";

import type { Conversation } from "@nexul/client-core/chat";
import { requires } from "@nexul/client-core/requires";

import { api, errorMessage } from "@/api/client";
import { getActiveTrailsKey } from "@/hooks/TrailHooks";
import { conversationPlayTarget } from "@/models/Chat";
import type { PlayType } from "@/models/Play";
import type { PlayBreaker, PlayQueue, PlayQueueItem } from "@/models/PlayQueue";
import { hasPlayQueue, threadQueueEvents, type ThreadQueueEvent } from "@/utils/PlayQueueUtility";
import { followEach, type LiveFollower } from "@/lib/live";

export const getPlayQueueKey = "getPlayQueue";
export const getWorkspaceQueuedKey = "getWorkspaceQueued";

// A ticket's or doc's auto runs; the queue frames keep it live.
export const useFetchPlayQueue = (targetType: PlayType, targetId: string) =>
  useQuery({
    queryKey: [getPlayQueueKey, targetType, targetId],
    queryFn: async () =>
      (await api.get<PlayQueue>("/api/plays/queue", { params: { target_type: targetType, target_id: targetId } })).data,
    enabled: targetId !== "" && hasPlayQueue(targetType),
  });

// What waits for one play, picked from its workspace's queue: a list of plays reads every play's in one request.
export const useFetchWorkspaceQueued = (workspaceId: string, playId: string) =>
  useQuery({
    queryKey: [getWorkspaceQueuedKey, workspaceId],
    queryFn: async () => (await api.get<PlayQueueItem[]>("/api/plays/queued", { params: { workspace_id: workspaceId } })).data,
    select: (items) => items.filter((item) => item.play_id === playId),
    enabled: workspaceId !== "",
  });

export const useQueueEvents = (targetType: PlayType, targetId: string): ThreadQueueEvent[] => {
  const { data } = useFetchPlayQueue(targetType, targetId);
  return useMemo(() => threadQueueEvents(data), [data]);
};

export const useThreadQueueEvents = (conversation: Conversation): ThreadQueueEvent[] => {
  const target = conversationPlayTarget(conversation);
  return useQueueEvents(target?.type ?? "ticket", target?.id ?? "");
};

const refreshQueues = (client: ReturnType<typeof useQueryClient>, item: PlayQueueItem) =>
  Promise.all([
    client.invalidateQueries({ queryKey: [getPlayQueueKey, item.target_type, item.target_id], exact: true }),
    client.invalidateQueries({ queryKey: [getWorkspaceQueuedKey, item.workspace_id], exact: true }),
  ]);

export const useCancelQueuedRun = () => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: requires("autoplays:write", async (itemId: string) => (await api.post<PlayQueueItem>(`/api/plays/queue/${itemId}/cancel`)).data),
    onSuccess: async (item) => {
      await refreshQueues(client, item);
      toast.success(`${item.play_label} cancelled`);
    },
    onError: (error) => toast.error(errorMessage(error)),
  });
};

// Queues the play on the ticket as the caller; the queue frame then names it on the card.
export const useAssignPlay = () => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: requires("plays:run", async ({ playId, ticketId }: { playId: string; ticketId: string }) =>
      (await api.post<PlayQueueItem>(`/api/plays/${playId}/assign`, { ticket_id: ticketId })).data),
    onSuccess: async (item) => {
      await Promise.all([refreshQueues(client, item), client.invalidateQueries({ queryKey: [getActiveTrailsKey, item.target_type, item.project_id], exact: true })]);
      toast.success(`${item.play_label} queued on your computer`);
    },
    onError: (error) => toast.error(errorMessage(error)),
  });
};

// The ticket's developer may reset too, so the server holds the check.
export const useResetBreaker = () => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: requires("autoplays:write", async (breakerId: string) => (await api.post<PlayBreaker>(`/api/plays/breakers/${breakerId}/reset`)).data),
    onSuccess: async (b) => {
      await client.invalidateQueries({ queryKey: [getPlayQueueKey, b.target_type, b.target_id], exact: true });
      toast.success(`${b.play_label} may start by itself here again`);
    },
    onError: (error) => toast.error(errorMessage(error)),
  });
};

// play.queued and play.queue_updated carry the item.
// The board's batch answer names the queued targets, so a queue frame refreshes it too.
export const playQueueFollower: LiveFollower = {
  ...followEach(["play.queued", "play.queue_updated"], (item: PlayQueueItem, { client }) =>
    Promise.all([
      refreshQueues(client, item),
      client.invalidateQueries({ queryKey: [getActiveTrailsKey, item.target_type, item.project_id], exact: true }),
    ])),
  ...followEach(["auto_play.breaker_tripped", "auto_play.breaker_reset"], (b: PlayBreaker, { client }) =>
    client.invalidateQueries({ queryKey: [getPlayQueueKey, b.target_type, b.target_id], exact: true })),
  // Switching the breaker off un-trips every breaker in the workspace at once.
  ...followEach(["auto_play.caps_updated"], (_caps: unknown, { client }) => client.invalidateQueries({ queryKey: [getPlayQueueKey] })),
};
