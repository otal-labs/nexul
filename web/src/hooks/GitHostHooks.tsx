import { useMutation, useQuery, useQueryClient, type QueryClient } from "@tanstack/react-query";
import { toast } from "sonner";

import { gitHostKindLabel, repoLinks, splitOwner, type GitHost, type RepoLinks } from "@nexul/client-core/gitHosts";
import { requires } from "@nexul/client-core/requires";

import { api, errorMessage } from "@/api/client";
import { getRepositoriesKey } from "@/hooks/RepositoryHooks";
import { useChange } from "@/hooks/useChange";
import type { LiveFollower } from "@/lib/live";
import type { GitHostFormData, GitHostPatch } from "@/models/GitHost";
import { useWorkspaceStore } from "@/stores/workspaceStore";

export const getGitHostsKey = "git-hosts";

export const useFetchGitHosts = (enabled = true) => {
  const workspaceId = useWorkspaceStore((s) => s.selectedWorkspaceId);
  return useQuery({
    queryKey: [getGitHostsKey, workspaceId],
    queryFn: async () => (await api.get<GitHost[]>(`/api/workspaces/${workspaceId}/git-hosts`)).data,
    enabled: enabled && workspaceId !== "",
    meta: { workspaceId },
  });
};

const refresh = async (client: QueryClient) => {
  await client.invalidateQueries({ queryKey: [getGitHostsKey] });
  await client.invalidateQueries({ queryKey: [getRepositoriesKey] });
};

// Where a repository's pages are; only one on a connected host asks for the workspace's hosts.
export const useRepoLinks = (name: { owner: string; repo: string }): RepoLinks => {
  const { data: hosts } = useFetchGitHosts(splitOwner(name.owner).host !== "");
  return repoLinks(name, hosts);
};

// The form keeps a refusal on screen, beside the field that needs another value.
export const useConnectGitHost = () => {
  const client = useQueryClient();
  const workspaceId = useWorkspaceStore((s) => s.selectedWorkspaceId);
  return useMutation({
    mutationFn: requires("git_hosts:write", async (input: GitHostFormData) =>
      (await api.post<GitHost>(`/api/workspaces/${workspaceId}/git-hosts`, input)).data),
    onSuccess: async (host) => {
      await refresh(client);
      toast.success(`${host.key} connected`);
    },
  });
};

export const useUpdateGitHost = () => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: requires("git_hosts:write", async ({ id, patch }: { id: string; patch: GitHostPatch }) =>
      (await api.patch<GitHost>(`/api/git-hosts/${id}`, patch)).data),
    onSuccess: async (host) => {
      await refresh(client);
      toast.success(`${host.key} saved`);
    },
  });
};

export const useDisconnectGitHost = () =>
  useChange({
    mutationFn: requires("git_hosts:write", async (id: string) => api.delete(`/api/git-hosts/${id}`)),
    refresh: [[getGitHostsKey], [getRepositoriesKey]],
    done: "Git host disconnected",
  });

export const useCheckGitHost = () =>
  useMutation({
    mutationFn: requires("git_hosts:write", async (id: string) => (await api.post<GitHost>(`/api/git-hosts/${id}/check`)).data),
    onSuccess: (host) => toast.success(`${host.key} answers as ${gitHostKindLabel[host.kind]} ${host.access?.version ?? ""}`.trim()),
    onError: (error) => toast.error(errorMessage(error)),
  });

export const gitHostFollower: LiveFollower = {
  "git_host.changed": (_payload: unknown, { client }) => client.invalidateQueries({ queryKey: [getGitHostsKey] }),
};
