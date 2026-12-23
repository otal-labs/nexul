import { useIsMutating, useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { toast } from "sonner";

import type { NewService, NewServiceAccount, NewServiceAnswers, NewServicePlan } from "@nexul/client-core/newService";
import { requires } from "@nexul/client-core/requires";

import { api, errorMessage } from "@/api/client";
import { useChange } from "@/hooks/useChange";
import type { LiveFollower } from "@/lib/live";
import type { ScanResult } from "@/models/Repository";
import { useWorkspaceStore } from "@/stores/workspaceStore";

const newServicesKey = "newServices";
const newServiceKey = "newService";
const newServiceAccountsKey = "newServiceAccounts";
const newServicePlanKey = "newServicePlan";
const templateScanKey = "templateScan";
const runKey = "runNewService";

const path = (projectId: string) => `/api/projects/${projectId}/new-services`;

export const useFetchNewServices = (projectId: string) =>
  useQuery({
    queryKey: [newServicesKey, projectId],
    queryFn: async () => (await api.get<{ items: NewService[] }>(path(projectId))).data.items,
  });

export const useFetchNewService = (projectId: string, id: string) =>
  useQuery({
    queryKey: [newServiceKey, projectId, id],
    queryFn: async () => (await api.get<NewService>(`${path(projectId)}/${id}`)).data,
  });

// Read again on focus: the missing permission is given on GitHub, in another tab.
export const useFetchNewServiceAccounts = (projectId: string) =>
  useQuery({
    queryKey: [newServiceAccountsKey, projectId],
    queryFn: async () => (await api.get<{ accounts: NewServiceAccount[] }>(`${path(projectId)}/accounts`)).data.accounts,
    staleTime: 0,
    refetchOnWindowFocus: "always",
    retry: false,
  });

export const useFetchNewServicePlan = (projectId: string, answers: NewServiceAnswers) =>
  useQuery({
    queryKey: [newServicePlanKey, projectId, answers],
    queryFn: requires("projects:create", async () => (await api.post<NewServicePlan>(`${path(projectId)}/plan`, answers)).data),
    staleTime: 0,
    gcTime: 0,
    refetchOnWindowFocus: "always",
    retry: false,
  });

export const useFetchTemplateScan = (template: string) => {
  const workspaceId = useWorkspaceStore((s) => s.selectedWorkspaceId);
  const [owner, name] = template.split("/");
  return useQuery({
    queryKey: [templateScanKey, workspaceId, template],
    // A template is started from a file it has; a build without one is set up in the project wizard.
    queryFn: requires("projects:create", async () => {
      const { data } = await api.post<ScanResult>("/api/repositories/scan", { owner, name, workspace_id: workspaceId });
      return { ...data, candidates: data.candidates.filter((c) => c.kind !== "railpack") };
    }),
    retry: false,
    refetchOnWindowFocus: false,
  });
};

export const useStartNewService = (projectId: string) =>
  useChange({
    mutationFn: requires("projects:create", async (answers: NewServiceAnswers) => (await api.post<NewService>(path(projectId), answers)).data),
    refresh: [[newServicesKey, projectId]],
  });

// The answer comes once the run ends or stops; each step on the way arrives as a live frame.
export const useRunNewService = (projectId: string) => {
  const client = useQueryClient();
  return useMutation({
    mutationKey: [runKey],
    mutationFn: requires("projects:create", async (id: string) => (await api.post<NewService>(`${path(projectId)}/${id}/run`)).data),
    onSuccess: (run) => client.setQueryData([newServiceKey, projectId, run.id], run),
    onError: (error) => toast.error(errorMessage(error)),
    onSettled: () => client.invalidateQueries({ queryKey: [newServicesKey, projectId] }),
  });
};

// Whether this tab is running it, whichever page pressed the button.
export const useIsNewServiceRunning = (id: string) =>
  useIsMutating({ mutationKey: [runKey], predicate: (m) => m.state.variables === id }) > 0;

export const useDismissNewService = (projectId: string) =>
  useChange({
    mutationFn: requires("stacks:read", async (id: string) => api.delete(`${path(projectId)}/${id}`)),
    refresh: [[newServicesKey, projectId]],
  });

export const newServiceFollower: LiveFollower = {
  "new_service.changed": ({ id, project_id }: { id: string; project_id: string }, { client }) => {
    void client.invalidateQueries({ queryKey: [newServiceKey, project_id, id] });
    void client.invalidateQueries({ queryKey: [newServicesKey, project_id] });
  },
};
