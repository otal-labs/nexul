import { useMutation, useQuery, useQueryClient, type QueryClient } from "@tanstack/react-query";
import { toast } from "sonner";

import { requires } from "@nexul/client-core/requires";

import { api, errorMessage } from "@/api/client";
import { getInstallationsKey, getRepositoriesKey } from "@/hooks/RepositoryHooks";
import type { LiveFollower } from "@/lib/live";
import type { GitHubLinkStatus } from "@/models/GitHubLink";

export const getGitHubLinkKey = "github-link";

export const useFetchGitHubLink = () =>
  useQuery({
    queryKey: [getGitHubLinkKey],
    queryFn: async () => (await api.get<GitHubLinkStatus>("/api/auth/github-link")).data,
  });

// The person's repositories and installations are read with the link's token, so both lists go stale with it.
const gitHubLinkChanged = (client: QueryClient) =>
  Promise.all([getGitHubLinkKey, getRepositoriesKey, getInstallationsKey].map((key) => client.invalidateQueries({ queryKey: [key] })));

export const useDisconnectGitHub = () => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: requires("none", async () => api.delete("/api/auth/github-link")),
    onSuccess: async () => {
      await gitHubLinkChanged(client);
      toast.success("GitHub disconnected");
    },
    onError: (error) => toast.error(errorMessage(error)),
  });
};

// The person linked or unlinked GitHub in another of their tabs.
export const gitHubLinkFollower: LiveFollower = {
  "github_link.changed": (_payload: unknown, { client }) => gitHubLinkChanged(client),
};
