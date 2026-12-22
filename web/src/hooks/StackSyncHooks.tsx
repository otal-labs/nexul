import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { toast } from "sonner";

import { requires } from "@nexul/client-core/requires";
import type { StackSync, StackSyncApplied, StackSyncPlan } from "@nexul/client-core/stackSync";

import { api, errorMessage } from "@/api/client";
import { useChange } from "@/hooks/useChange";
import type { LiveFollower } from "@/lib/live";

const getStackSyncKey = "getStackSync";
const getStackSyncPlanKey = "getStackSyncPlan";

interface StackSyncAnswer {
  sync: StackSync | null;
}

export const useFetchStackSync = (projectId: string, enabled: boolean) =>
  useQuery({
    queryKey: [getStackSyncKey, projectId],
    queryFn: async () => (await api.get<StackSyncAnswer>(`/api/projects/${projectId}/stack-sync`)).data.sync,
    enabled: enabled && !!projectId,
  });

// Each read asks the git host for the file, so it runs while the differences are open and is never served stale.
export const useFetchStackSyncPlan = (projectId: string) =>
  useQuery({
    queryKey: [getStackSyncPlanKey, projectId],
    queryFn: async () => (await api.get<StackSyncPlan>(`/api/projects/${projectId}/stack-sync/plan`)).data,
    staleTime: 0,
    gcTime: 0,
    retry: false,
    refetchOnWindowFocus: false,
  });

export const fetchStacksFile = async (projectId: string) =>
  (await api.get<{ file: string }>(`/api/projects/${projectId}/stack-sync/file`)).data.file;

export interface SaveStackSync {
  owner: string;
  repo: string;
  path: string;
  enabled: boolean;
}

export const useSaveStackSync = (projectId: string) => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: requires("stacks:write", async (s: SaveStackSync) =>
      (await api.put<StackSyncAnswer>(`/api/projects/${projectId}/stack-sync`, s)).data.sync),
    onSuccess: (sync) => {
      client.setQueryData([getStackSyncKey, projectId], sync);
      void client.invalidateQueries({ queryKey: [getStackSyncPlanKey, projectId] });
    },
    onError: (error) => toast.error(errorMessage(error)),
  });
};

export const useDeleteStackSync = (projectId: string) =>
  useChange({
    mutationFn: requires("stacks:write", async () => api.delete(`/api/projects/${projectId}/stack-sync`)),
    refresh: [[getStackSyncKey, projectId]],
  });

// Whatever the answer, the plan on screen is old: it was applied, stopped half way, or refused because something moved.
export const useApplyStackSync = (projectId: string) => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: requires("stacks:write", async (digest: string) =>
      (await api.post<StackSyncApplied>(`/api/projects/${projectId}/stack-sync/apply`, { digest })).data),
    onSuccess: ({ done, error }) => {
      if (error) toast.error(`${done.length} applied, then ${error}`);
      if (!error) toast.success("Applied. Each changed stack uses it on its next deploy.");
    },
    onError: (error) => toast.error(errorMessage(error)),
    onSettled: () => client.invalidateQueries({ queryKey: [getStackSyncPlanKey, projectId] }),
  });
};

export const stackSyncFollower: LiveFollower = {
  "stack_sync.changed": ({ project_id }: { project_id: string }, { client }) => {
    void client.invalidateQueries({ queryKey: [getStackSyncKey, project_id] });
    void client.invalidateQueries({ queryKey: [getStackSyncPlanKey, project_id] });
  },
};
