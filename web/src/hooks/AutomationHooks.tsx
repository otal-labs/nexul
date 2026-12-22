import { useQuery } from "@tanstack/react-query";

import { requires } from "@nexul/client-core/requires";

import { api } from "@/api/client";
import { useChange } from "@/hooks/useChange";
import type { Automation, AutomationTokenMint } from "@/models/Automation";
import type { PermissionInfo } from "@/models/Permission";
import { useWorkspaceStore } from "@/stores/workspaceStore";

export const getAutomationsKey = "getAutomations";

// Automations belong to a workspace: the page lists the selected one's.
export const useFetchAutomations = () => {
  const workspaceId = useWorkspaceStore((s) => s.selectedWorkspaceId);
  return useQuery({
    queryKey: [getAutomationsKey, workspaceId],
    queryFn: async () =>
      (await api.get<Automation[]>("/api/automations", { params: { workspace_id: workspaceId } })).data,
    enabled: workspaceId !== "",
  });
};

export const useFetchAutomation = (id: string | undefined) =>
  useQuery({
    queryKey: ["getAutomation", id],
    queryFn: async () => (await api.get<Automation>(`/api/automations/${id}`)).data,
    enabled: !!id,
  });

export const useFetchScopeCatalog = () =>
  useQuery({
    queryKey: ["getScopeCatalog"],
    queryFn: async () => (await api.get<{ scopes: PermissionInfo[] }>("/api/integrations/scopes")).data.scopes,
    staleTime: Infinity,
  });

export const useCreateAutomation = () => {
  const workspaceId = useWorkspaceStore((s) => s.selectedWorkspaceId);
  return useChange({
    mutationFn: requires("automations:write", async (input: { name: string; scopes: string[] }) =>
      (await api.post<AutomationTokenMint>("/api/automations", { ...input, workspace_id: workspaceId })).data),
    refresh: [[getAutomationsKey]],
    done: "Automation created",
  });
};

export const useUpdateAutomationConfig = (id: string) =>
  useChange({
    mutationFn: requires("automations:write", async (configValues: Record<string, string | number | boolean>) =>
      (await api.patch<Automation>(`/api/automations/${id}/config`, { config_values: configValues })).data),
    refresh: [["getAutomation", id]],
  });

export const useSetAutomationEnabled = () =>
  useChange({
    mutationFn: requires("automations:write", async ({ id, enabled }: { id: string; enabled: boolean }) =>
      (await api.patch<Automation>(`/api/automations/${id}/enabled`, { enabled })).data),
    refresh: (automation) => [[getAutomationsKey], ["getAutomation", automation.id]],
    done: (automation) => automation.enabled ? "Automation enabled" : "Automation disabled",
  });

// hostId null places the automation back on the bundled instance host.
export const useSetAutomationHost = (id: string) =>
  useChange({
    mutationFn: requires("automations:write", async (hostId: string | null) =>
      (await api.patch<Automation>(`/api/automations/${id}/host`, { host_id: hostId })).data),
    refresh: [["getAutomation", id]],
    done: "Automation moved",
  });

export const useDeleteAutomation = () =>
  useChange({
    mutationFn: requires("automations:delete", async (id: string) => (await api.delete(`/api/automations/${id}`)).data),
    refresh: [[getAutomationsKey]],
    done: "Automation deleted",
  });

// The new prefix and a cleared revocation show at once; the raw token is the caller's to reveal.
export const useMintAutomationToken = (id: string) =>
  useChange({
    mutationFn: requires("automations:write", async () => (await api.post<AutomationTokenMint>(`/api/automations/${id}/token`)).data),
    refresh: [["getAutomation", id]],
  });

export const useRevokeAutomationToken = (id: string) =>
  useChange({
    mutationFn: requires("automations:write", async () => (await api.delete<Automation>(`/api/automations/${id}/token`)).data),
    refresh: [["getAutomation", id]],
    done: "Token revoked",
  });
