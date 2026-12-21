import { useInfiniteQuery, type InfiniteData, type QueryClient } from "@tanstack/react-query";

import { episodeSpan, type EpisodeTimelineOf } from "@nexul/client-core/episode";

import { api } from "@/api/client";
import { defineQuery } from "@/lib/liveQuery";
import type { Deploy } from "@/models/Stack";

export type EpisodeTimeline = EpisodeTimelineOf<Deploy>;

export const getEpisodeKey = "getEpisode";

const fetchEpisodePage = (stackId: string, episodeId: string, before: string | undefined) =>
  api.get<EpisodeTimeline>(`/api/stacks/${stackId}/episodes/${episodeId}${before ? `?before=${encodeURIComponent(before)}` : ""}`);

const refetchEpisode = (client: QueryClient, stackId: string, episodeId: string) =>
  void client.invalidateQueries({ queryKey: [getEpisodeKey, stackId, episodeId] });

// A deploy changes an open episode's page when a listed one's status moves, or one started during it is not listed yet.
const deployMoved = (client: QueryClient, frame: { id: string; status: string; stack_id: string; created_at?: string | undefined }) =>
  void client.invalidateQueries({
    queryKey: [getEpisodeKey, frame.stack_id],
    predicate: (query) => {
      const data = query.state.data as InfiniteData<EpisodeTimeline> | undefined;
      const first = data?.pages[0];
      if (!first) return false;
      const { startedAt, endedAt } = episodeSpan(first.episode);
      if (endedAt) return false;
      const shown = data.pages.flatMap((p) => p.lines).find((l) => l.kind === "deploy" && l.id === frame.id);
      if (shown) return shown.status !== frame.status;
      return !!frame.created_at && Date.parse(frame.created_at) >= Date.parse(startedAt);
    },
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
    "stack.episode_acknowledged": { patch: (client, p) => refetchEpisode(client, p.stack_id, p.episode_id) },
    "stack.episode_unacknowledged": { patch: (client, p) => refetchEpisode(client, p.stack_id, p.episode_id) },
    "stack.episode_retrospective_written": { patch: (client, p) => refetchEpisode(client, p.stack_id, p.episode_id) },
    "deploy.updated": { patch: deployMoved },
  },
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
