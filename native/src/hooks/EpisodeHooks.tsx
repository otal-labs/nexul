import { useInfiniteQuery, useMutation, useQueryClient, type InfiniteData, type QueryClient } from "@tanstack/react-query";

import { deployMovesEpisode, type EpisodeRetrospective, type EpisodeTimelineOf } from "@nexul/client-core/episode";
import { requires } from "@nexul/client-core/requires";

import { api } from "@/api/client";
import { defineQuery } from "@/lib/liveQuery";
import type { Deploy } from "@/models/Stack";

export type EpisodeTimeline = EpisodeTimelineOf<Deploy>;

export const getEpisodeKey = "getEpisode";

const fetchEpisodePage = (stackId: string, episodeId: string, before: string | undefined) =>
  api.get<EpisodeTimeline>(`/api/stacks/${stackId}/episodes/${episodeId}${before ? `?before=${encodeURIComponent(before)}` : ""}`);

const refetchEpisode = (client: QueryClient, stackId: string, episodeId: string) =>
  void client.invalidateQueries({ queryKey: [getEpisodeKey, stackId, episodeId] });

const deployMoved = (client: QueryClient, frame: { id: string; status: string; stack_id: string; created_at?: string | undefined }) =>
  void client.invalidateQueries({
    queryKey: [getEpisodeKey, frame.stack_id],
    predicate: (query) => deployMovesEpisode((query.state.data as InfiniteData<EpisodeTimeline> | undefined)?.pages, frame),
  });

const retrospectiveGone = (client: QueryClient, docId: string) =>
  void client.invalidateQueries({
    queryKey: [getEpisodeKey],
    predicate: (query) => (query.state.data as InfiniteData<EpisodeTimeline> | undefined)?.pages[0]?.retrospective_doc_id === docId,
  });

// Registered for its frames only: the page itself is read as pages below. Each frame names its episode, so only that page refetches.
defineQuery({
  key: getEpisodeKey,
  fetch: fetchEpisodePage,
  refreshes: {
    "service.container_stopped": { patch: (client, p) => refetchEpisode(client, p.stack_id, p.outage_id) },
    "service.container_recovered": { patch: (client, p) => refetchEpisode(client, p.stack_id, p.outage_id) },
    "stack.error_rate_crossed": { patch: (client, p) => refetchEpisode(client, p.stack_id, p.episode_id) },
    "stack.error_rate_recovered": { patch: (client, p) => refetchEpisode(client, p.stack_id, p.episode_id) },
    "service.degraded_started": { patch: (client, p) => refetchEpisode(client, p.stack_id, p.episode_id) },
    "service.degraded_ended": { patch: (client, p) => refetchEpisode(client, p.stack_id, p.episode_id) },
    "stack.episode_acknowledged": { patch: (client, p) => refetchEpisode(client, p.stack_id, p.episode_id) },
    "stack.episode_unacknowledged": { patch: (client, p) => refetchEpisode(client, p.stack_id, p.episode_id) },
    "stack.episode_retrospective_written": { patch: (client, p) => refetchEpisode(client, p.stack_id, p.episode_id) },
    "deploy.updated": { patch: deployMoved },
    // A retrospective trashed or deleted unlinks itself, so only the page that links it refetches.
    "doc.trashed": { patch: (client, p) => retrospectiveGone(client, p.id) },
    "doc.deleted": { patch: (client, p) => retrospectiveGone(client, p.id) },
  },
  kept: false,
});

// Newest lines first; an older page loads only when the reader asks for it.
export const useFetchEpisode = (stackId: string | undefined, episodeId: string | undefined) =>
  useInfiniteQuery({
    queryKey: [getEpisodeKey, stackId, episodeId],
    queryFn: ({ pageParam }) => fetchEpisodePage(stackId ?? "", episodeId ?? "", pageParam),
    initialPageParam: undefined as string | undefined,
    getNextPageParam: (last) => last.before || undefined,
    enabled: !!stackId && !!episodeId,
  });

// Writes the resolved episode's retrospective into a new doc, or answers with the one already written.
export const useWriteRetrospective = (stackId: string, episodeId: string) => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: requires("docs:write", () => api.post<EpisodeRetrospective>(`/api/stacks/${stackId}/episodes/${episodeId}/retrospective`, {})),
    onSuccess: () => client.invalidateQueries({ queryKey: [getEpisodeKey, stackId, episodeId] }),
  });
};
