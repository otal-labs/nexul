import { type QueryClient, useMutation, useQuery, useQueryClient } from "@tanstack/react-query";

import { requires } from "@nexul/client-core/requires";
import type { SecretFinding, SecretScan } from "@nexul/client-core/secretFindings";

import { api } from "@/api/client";
import { useActionState } from "@/hooks/useActionState";
import { defineQuery } from "@/lib/liveQuery";
import type { ReleasePage } from "@/models/Release";
import type { RepoRef } from "@/models/Project";

export const getProjectReposKey = "getProjectRepos";
export const getSecretScansKey = "getSecretScans";
export const getSecretFindingsKey = "getSecretFindings";

// project.updated carries every rename too, so only one that says its repositories changed refetches the list.
const projectReposQuery = defineQuery({
  key: getProjectReposKey,
  fetch: (projectId: string | undefined) => api.get<RepoRef[]>(`/api/projects/${projectId}/repos`),
  refreshes: {
    "project.updated": {
      patch: (client, p) => void client.invalidateQueries({ queryKey: [getProjectReposKey, p.project_id], exact: true, predicate: () => p.repositories === true }),
    },
  },
});

export const useFetchProjectRepos = (projectId: string | undefined) => useQuery({ ...projectReposQuery.options(projectId), enabled: !!projectId });

// A push's findings, a dismissal or a switch anywhere refetch the project's counts and lists.
const byProject = { key: (p: { project_id: string }) => p.project_id };

// Each repository's scan, with its open count only for who may see findings.
const secretScansQuery = defineQuery({
  key: getSecretScansKey,
  fetch: (projectId: string | undefined) => api.get<SecretScan[]>(`/api/projects/${projectId}/secret-scans`),
  refreshes: { "secret_scan.found": byProject, "secret_scan.changed": byProject },
});

// The server refuses the scans without repositories:read, so a viewer without it asks nothing and sees no scan state.
export const useFetchSecretScans = (projectId: string | undefined) => {
  const canRead = useActionState({ permission: "repositories:read", projectId }).state === "live";
  return useQuery({ ...secretScansQuery.options(projectId), enabled: !!projectId && canRead });
};

// A frame names its repository, so only that repository's lists refetch.
const byRepo = {
  patch: (client: QueryClient, p: { project_id: string; owner: string; repo: string }) =>
    void client.invalidateQueries({ queryKey: [getSecretFindingsKey, p.project_id, p.owner, p.repo] }),
};

// The newest 100 of one repository's findings; with dismissed, the dismissed ones too, as on the web.
const secretFindingsQuery = defineQuery({
  key: getSecretFindingsKey,
  fetch: (projectId: string | undefined, owner: string, repo: string, dismissed: boolean) =>
    api.get<ReleasePage<SecretFinding>>(
      `/api/projects/${projectId}/secret-findings?owner=${encodeURIComponent(owner)}&repo=${encodeURIComponent(repo)}&dismissed=${dismissed}&limit=100`,
    ),
  refreshes: { "secret_scan.found": byRepo, "secret_scan.changed": byRepo },
  kept: false,
});

export const useFetchSecretFindings = (projectId: string | undefined, owner: string, repo: string, dismissed: boolean) =>
  useQuery({ ...secretFindingsQuery.options(projectId, owner, repo, dismissed), enabled: !!projectId && !!owner && !!repo });

// A dismissal or a restore refetches the lists and the counts; the frame it sends does the same for everyone else.
const useFindingSettled = (projectId: string) => {
  const client = useQueryClient();
  return () =>
    Promise.all([
      client.invalidateQueries({ queryKey: [getSecretFindingsKey, projectId] }),
      client.invalidateQueries({ queryKey: [getSecretScansKey, projectId] }),
    ]);
};

export const useDismissSecretFinding = (projectId: string) =>
  useMutation({
    mutationFn: requires("repositories:findings", ({ id, reason }: { id: string; reason: string }) =>
      api.post<SecretFinding>(`/api/projects/${projectId}/secret-findings/${id}/dismiss`, { reason })),
    onSuccess: useFindingSettled(projectId),
  });

export const useRestoreSecretFinding = (projectId: string) =>
  useMutation({
    mutationFn: requires("repositories:findings", ({ id }: { id: string }) => api.delete<SecretFinding>(`/api/projects/${projectId}/secret-findings/${id}/dismiss`)),
    onSuccess: useFindingSettled(projectId),
  });
