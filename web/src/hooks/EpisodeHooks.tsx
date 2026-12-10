import { useInfiniteQuery, useMutation, useQueryClient, type InfiniteData, type QueryClient } from "@tanstack/react-query";
import { toast } from "sonner";

import { requires } from "@nexul/client-core/requires";

import { api, errorMessage } from "@/api/client";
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

// Acknowledging needs the person's own browser session; withdrawing is the same call's DELETE.
export const useAcknowledgeEpisode = (stackId: string, episodeId: string) => {
  const client = useQueryClient();
  const url = `/api/stacks/${stackId}/episodes/${episodeId}/acknowledgement`;
  return useMutation({
    mutationFn: requires("stacks:write", async (acknowledge: boolean) => (acknowledge ? api.put(url) : api.delete(url))),
    onSuccess: () => client.invalidateQueries({ queryKey: [getEpisodeKey, stackId, episodeId] }),
    onError: (error) => toast.error(errorMessage(error)),
  });
};

// A deploy changes an open episode's page when a listed one's status moves, or one started during it is not listed
// yet; log batches change neither, and a deploy started before the episode is never listed (EpisodeDeploys).
const deployMoved = (client: QueryClient, frame: DeployFrame) =>
  client.invalidateQueries({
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

// Each frame names its episode, so only that episode's page refetches.
export const episodeFollower: LiveFollower = {
  ...followEach(["service.container_stopped", "service.container_recovered"], ({ stack_id, outage_id }: { stack_id: string; outage_id: string }, { client }) =>
    client.invalidateQueries({ queryKey: [getEpisodeKey, stack_id, outage_id] }),
  ),
  ...followEach(["stack.error_rate_crossed", "stack.error_rate_recovered"], ({ stack_id, episode_id }: { stack_id: string; episode_id: string }, { client }) =>
    client.invalidateQueries({ queryKey: [getEpisodeKey, stack_id, episode_id] }),
  ),
  ...followEach(
    ["stack.episode_acknowledged", "stack.episode_unacknowledged"],
    ({ stack_id, episode_id }: { stack_id: string; episode_id: string }, { client }) => client.invalidateQueries({ queryKey: [getEpisodeKey, stack_id, episode_id] }),
  ),
  "deploy.updated": (frame: DeployFrame, { client }) => deployMoved(client, frame),
};
