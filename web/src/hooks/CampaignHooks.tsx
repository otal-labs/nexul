import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { toast } from "sonner";

import type { Campaign } from "@nexul/client-core/catalog";
import { requires } from "@nexul/client-core/requires";

import { api, errorMessage } from "@/api/client";
import { followEach, type LiveFollower } from "@/lib/live";

const getCampaignsKey = "getCampaigns";

export const useFetchCampaigns = (projectId: string) =>
  useQuery({
    queryKey: [getCampaignsKey, projectId],
    queryFn: async () => (await api.get<Campaign[]>(`/api/projects/${projectId}/campaigns`)).data,
    enabled: !!projectId,
  });

export const useSetCampaign = (projectId: string) => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: requires("stacks:write", async ({ rule, ...change }: Pick<Campaign, "rule"> & Partial<Pick<Campaign, "play_id" | "enabled">>) =>
      (await api.put<Campaign[]>(`/api/projects/${projectId}/campaigns/${rule}`, change)).data,
    ),
    onSuccess: (campaigns, { enabled }) => {
      client.setQueryData([getCampaignsKey, projectId], campaigns);
      if (enabled === undefined) return toast.success("Play saved");
      return toast.success(enabled ? "Campaign is on" : "Campaign is off");
    },
    onError: (error) => toast.error(errorMessage(error)),
  });
};

export const campaignFollower: LiveFollower = followEach(["stack.campaign_changed"], ({ project_id }: { project_id: string }, { client }) =>
  client.invalidateQueries({ queryKey: [getCampaignsKey, project_id] }),
);
