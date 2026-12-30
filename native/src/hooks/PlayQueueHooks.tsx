import { useMutation, useQueries, useQuery, useQueryClient, type QueryClient } from "@tanstack/react-query";

import { requires } from "@nexul/client-core/requires";
import { isTrailActive } from "@nexul/client-core/trail";

import { api } from "@/api/client";
import { ApiError } from "@/api/errors";
import { useActionState } from "@/hooks/useActionState";
import { useCurrentWorkspaceId } from "@/hooks/WorkspaceHooks";
import { defineQuery } from "@/lib/liveQuery";
import { ascending } from "@/lib/order";
import { isQueued, type PlayBreaker, type PlayQueue, type PlayQueueItem, type PlayType, type WorkspacePlay } from "@/models/Play";
import type { RunFrame } from "@/models/Trail";

export const getPlayQueueKey = "getPlayQueue";
export const getPlayQueuedKey = "getPlayQueued";
export const getWorkspaceQueuedKey = "getWorkspaceQueued";
export const getActiveTicketsKey = "getActiveTickets";

// A queue frame names its target, so it refetches that target's queue alone.
const refetchTargetQueue = (client: QueryClient, frame: Pick<PlayQueueItem, "target_type" | "target_id">) =>
  void client.invalidateQueries({ queryKey: [getPlayQueueKey, frame.target_type, frame.target_id], exact: true });

// A ticket's or doc's auto runs.
const playQueueQuery = defineQuery({
  key: getPlayQueueKey,
  fetch: (targetType: PlayType, targetId: string) => api.get<PlayQueue>(`/api/plays/queue?target_type=${targetType}&target_id=${targetId}`),
  refreshes: {
    "play.queued": { patch: refetchTargetQueue },
    "play.queue_updated": { patch: refetchTargetQueue },
    "auto_play.breaker_tripped": { patch: refetchTargetQueue },
    "auto_play.breaker_reset": { patch: refetchTargetQueue },
    // Switching the breaker off un-trips every breaker in the workspace at once.
    "auto_play.caps_updated": "all",
  },
});

// An interview has no queue; a run there starts only when pressed.
export const useFetchPlayQueue = (targetType: PlayType, targetId: string) =>
  useQuery({ ...playQueueQuery.options(targetType, targetId), enabled: targetId !== "" && targetType !== "interview" });

// The frame carries the item, so it is written into its play's list and its workspace's: kept while it waits, dropped once decided.
const upsertQueued = (client: QueryClient, queryKey: string[], item: PlayQueueItem) =>
  void client.setQueriesData<PlayQueueItem[]>({ queryKey, exact: true }, (items) => {
    if (!items) return items;
    const rest = items.filter((queued) => queued.id !== item.id);
    return isQueued(item) ? [...rest, item] : rest;
  });
const intoPlay = (client: QueryClient, item: PlayQueueItem) => upsertQueued(client, [getPlayQueuedKey, item.play_id], item);
const intoWorkspace = (client: QueryClient, item: PlayQueueItem) => upsertQueued(client, [getWorkspaceQueuedKey, item.workspace_id], item);

// What waits in the queue for one play.
const playQueuedQuery = defineQuery({
  key: getPlayQueuedKey,
  fetch: (playId: string) => api.get<PlayQueueItem[]>(`/api/plays/queued?play_id=${playId}`),
  refreshes: {
    "play.queued": { patch: intoPlay },
    "play.queue_updated": { patch: intoPlay },
  },
});

export const useFetchPlayQueued = (playId: string) => useQuery({ ...playQueuedQuery.options(playId), enabled: playId !== "" });

// What waits in the queue across the workspace, runs queued by assigning a play included.
const workspaceQueuedQuery = defineQuery({
  key: getWorkspaceQueuedKey,
  fetch: (workspaceId: string | undefined) => api.get<PlayQueueItem[]>(`/api/plays/queued?workspace_id=${encodeURIComponent(workspaceId ?? "")}`),
  refreshes: {
    "play.queued": { patch: intoWorkspace },
    "play.queue_updated": { patch: intoWorkspace },
  },
});

const oldestFirst = (items: PlayQueueItem[]) => [...items].sort((a, b) => ascending(a.queued_at, b.queued_at));

// An older server refuses the workspace's list, so there the plays with an auto play on are asked one by one.
export const useFetchWorkspaceQueued = (plays: WorkspacePlay[]): PlayQueueItem[] => {
  const workspaceId = useCurrentWorkspaceId();
  const canRead = useActionState({ permission: "autoplays:read" }).state === "live";
  const { data, error } = useQuery({ ...workspaceQueuedQuery.options(workspaceId), enabled: !!workspaceId && canRead });
  const refused = error instanceof ApiError && error.status === 400;
  const asked = refused ? plays.filter((play) => (play.auto_plays_on ?? 0) > 0) : [];
  const perPlay = useQueries({
    queries: asked.map((play) => playQueuedQuery.options(play.id)),
    combine: (results) => results.flatMap((result) => result.data ?? []),
  });
  return oldestFirst(data ?? perPlay);
};

// Mirrors the play_labels of GET /api/plays/runs/active: the play running or queued on each ticket.
export interface ActiveTickets {
  play_labels?: Record<string, string>;
}

const refetchActiveTickets = (client: QueryClient, frame: Pick<RunFrame, "target_type" | "project_id">) => {
  if (frame.target_type === "ticket") void client.invalidateQueries({ queryKey: [getActiveTicketsKey, frame.project_id], exact: true });
};

// A run's frame refetches only when the set is wrong about it: running but unnamed, or ended but still named.
const refetchIfMoved = (client: QueryClient, frame: RunFrame) => {
  const active = client.getQueryData<ActiveTickets>([getActiveTicketsKey, frame.project_id]);
  if (active && (frame.target_id in (active.play_labels ?? {})) !== isTrailActive(frame.state)) refetchActiveTickets(client, frame);
};

// One request per project; a queue frame refetches its own project's, a run's frame only when it moved.
const activeTicketsQuery = defineQuery({
  key: getActiveTicketsKey,
  fetch: (projectId: string) => api.get<ActiveTickets>(`/api/plays/runs/active?target_type=ticket&project_id=${projectId}`),
  refreshes: {
    "play.queued": { patch: refetchActiveTickets },
    "play.queue_updated": { patch: refetchActiveTickets },
    "play.run": { patch: refetchIfMoved },
  },
  kept: false,
});

// The play acting on each of the project's tickets, by ticket id: the agent a row names.
export const useFetchTicketAgents = (projectId: string | undefined) =>
  useQuery({ ...activeTicketsQuery.options(projectId ?? ""), enabled: !!projectId, select: (active) => active.play_labels ?? {} });

// Queues the play on the ticket as the caller, on the caller's own computer; one waiting assignment each, so it replaces theirs.
export const useAssignPlay = () => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: requires("plays:run", ({ playId, ticketId }: { playId: string; ticketId: string }) =>
      api.post<PlayQueueItem>(`/api/plays/${playId}/assign`, { ticket_id: ticketId })),
    onSuccess: (item) => {
      intoPlay(client, item);
      intoWorkspace(client, item);
      refetchTargetQueue(client, item);
      refetchActiveTickets(client, item);
    },
  });
};

export const useCancelQueuedRun = () => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: requires("autoplays:write", (itemId: string) => api.post<PlayQueueItem>(`/api/plays/queue/${itemId}/cancel`)),
    onSuccess: (item) => {
      intoPlay(client, item);
      intoWorkspace(client, item);
      refetchTargetQueue(client, item);
      refetchActiveTickets(client, item);
    },
  });
};

// The ticket's developer may reset as an autoplays:write holder may, so the server holds the check.
export const useResetBreaker = () => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: requires("autoplays:write", (breakerId: string) => api.post<PlayBreaker>(`/api/plays/breakers/${breakerId}/reset`)),
    onSuccess: (breaker) => refetchTargetQueue(client, breaker),
  });
};
