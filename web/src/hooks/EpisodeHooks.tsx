import { useInfiniteQuery, type InfiniteData, type QueryClient } from "@tanstack/react-query";

import { api } from "@/api/client";
import type { DeployFrame } from "@/hooks/DeployHooks";
import { followEach, type LiveFollower } from "@/lib/live";
import { episodeSpan, type EpisodeTimeline } from "@/models/Episode";

export const getEpisodeKey = "getEpisode";

export const useFetchEpisode = (stackId: string, episodeId: string) =>
  useInfiniteQuery({
    queryKey: [getEpisodeKey, stackId, episodeId],
    queryFn: async ({ pageParam }) =>
      (await api.get<EpisodeTimeline>(`/api/stacks/${stackId}/episodes/${episodeId}`, { params: pageParam ? { before: pageParam } : {} })).data,
    initialPageParam: "",
    getNextPageParam: (last) => last.before || undefined,
    enabled: !!stackId && !!episodeId,
  });

// A deploy changes an open episode's page only when it is new to it or its status moved; log batches change neither.
const deployMoved = (client: QueryClient, frame: DeployFrame) =>
  client.invalidateQueries({
    queryKey: [getEpisodeKey, frame.stack_id],
    predicate: (query) => {
      const data = query.state.data as InfiniteData<EpisodeTimeline> | undefined;
      const first = data?.pages[0];
      if (!first || episodeSpan(first.episode).endedAt) return false;
      const shown = data.pages.flatMap((p) => p.lines).find((l) => l.kind === "deploy" && l.id === frame.id);
      return shown?.status !== frame.status;
    },
  });

// Each frame names its episode, so only that episode's page refetches.
export const episodeFollower: LiveFollower = {
  ...followEach(["service.container_stopped", "service.container_recovered"], ({ stack_id, outage_id }: { stack_id: string; outage_id: string }, { client }) =>
    client.invalidateQueries({ queryKey: [getEpisodeKey, stack_id, outage_id] }),
  ),
  ...followEach(["stack.error_rate_crossed", "stack.error_rate_recovered"], ({ stack_id, episode_id }: { stack_id: string; episode_id: string }, { client }) =>
    client.invalidateQueries({ queryKey: [getEpisodeKey, stack_id, episode_id] }),
  ),
  "deploy.updated": (frame: DeployFrame, { client }) => deployMoved(client, frame),
};
