import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { toast } from "sonner";

import type { SecretFinding, SecretScan } from "@nexul/client-core/secretFindings";
import { requires } from "@nexul/client-core/requires";

import { api, errorMessage } from "@/api/client";
import { followEach, type LiveFollower } from "@/lib/live";
import type { Page } from "@/models/Release";

export const getSecretScansKey = "getSecretScans";
export const getSecretFindingsKey = "getSecretFindings";

export const useFetchSecretScans = (projectId: string) =>
  useQuery({
    queryKey: [getSecretScansKey, projectId],
    queryFn: async () => (await api.get<SecretScan[]>(`/api/projects/${projectId}/secret-scans`)).data,
    enabled: !!projectId,
  });

// The newest 100 of one repository's findings; dismissed ones only when asked.
export const useFetchSecretFindings = (projectId: string, owner: string, repo: string, dismissed: boolean, enabled: boolean) =>
  useQuery({
    queryKey: [getSecretFindingsKey, projectId, owner, repo, dismissed],
    queryFn: async () =>
      (await api.get<Page<SecretFinding>>(`/api/projects/${projectId}/secret-findings`, { params: { owner, repo, dismissed, limit: 100 } })).data,
    enabled: enabled && !!projectId,
  });

// Optimistic: the switch is the feedback, so a failure puts it back and says why.
export const useSetSecretScan = (projectId: string) => {
  const client = useQueryClient();
  const key = [getSecretScansKey, projectId];
  return useMutation({
    mutationFn: requires("repositories:scan", async (change: { owner: string; repo: string; enabled: boolean }) =>
      (await api.put<SecretScan>(`/api/projects/${projectId}/secret-scans`, change)).data),
    onMutate: async (change) => {
      await client.cancelQueries({ queryKey: key });
      const before = client.getQueryData<SecretScan[]>(key);
      const current = before?.find((s) => s.owner === change.owner && s.repo === change.repo);
      const others = (before ?? []).filter((s) => s !== current);
      const next: SecretScan = { project_id: projectId, skipped: 0, ...current, ...change };
      client.setQueryData<SecretScan[]>(key, [...others, next]);
      return { before };
    },
    onError: (error, _change, context) => {
      client.setQueryData(key, context?.before);
      toast.error(errorMessage(error));
    },
    onSettled: () => client.invalidateQueries({ queryKey: key }),
  });
};

// A dismissal or a restore refetches the open list and each repository's count.
const useFindingSettled = (projectId: string) => {
  const client = useQueryClient();
  return {
    onError: (error: unknown) => toast.error(errorMessage(error)),
    onSettled: () => {
      void client.invalidateQueries({ queryKey: [getSecretFindingsKey, projectId] });
      void client.invalidateQueries({ queryKey: [getSecretScansKey, projectId] });
    },
  };
};

export const useDismissSecretFinding = (projectId: string) =>
  useMutation({
    mutationFn: requires("repositories:findings", async ({ id, reason }: { id: string; reason: string }) =>
      (await api.post<SecretFinding>(`/api/projects/${projectId}/secret-findings/${id}/dismiss`, { reason })).data),
    ...useFindingSettled(projectId),
  });

export const useRestoreSecretFinding = (projectId: string) =>
  useMutation({
    mutationFn: requires("repositories:findings", async ({ id }: { id: string }) =>
      (await api.delete<SecretFinding>(`/api/projects/${projectId}/secret-findings/${id}/dismiss`)).data),
    ...useFindingSettled(projectId),
  });

// A push's findings and a switch or dismissal elsewhere refetch the project's scans and the open list.
export const secretScanFollower: LiveFollower = followEach(
  ["secret_scan.found", "secret_scan.changed"],
  ({ project_id }: { project_id: string }, { client }) => {
    void client.invalidateQueries({ queryKey: [getSecretScansKey, project_id] });
    void client.invalidateQueries({ queryKey: [getSecretFindingsKey, project_id] });
  },
);
