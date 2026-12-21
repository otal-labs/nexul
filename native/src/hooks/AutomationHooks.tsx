import type { AutomationRun } from "@nexul/client-core/automationRun";
import { useQuery } from "@tanstack/react-query";

import { api } from "@/api/client";
import { useCurrentWorkspaceId } from "@/hooks/WorkspaceHooks";
import type { Automation } from "@/models/Automation";

export const getAutomationsKey = "getAutomations";
export const getAutomationKey = "getAutomation";
export const getAutomationRunsKey = "getAutomationRuns";
export const getAutomationRunKey = "getAutomationRun";

// No frame names an automation or its runs, as on the web, so each screen refetches on open, on foreground and on a pull.
export const useFetchAutomations = () => {
  const workspaceId = useCurrentWorkspaceId();
  return useQuery({
    queryKey: [getAutomationsKey, workspaceId],
    queryFn: () => api.get<Automation[]>(`/api/automations?workspace_id=${encodeURIComponent(workspaceId ?? "")}`),
    enabled: !!workspaceId,
  });
};

export const useFetchAutomation = (id: string) =>
  useQuery({ queryKey: [getAutomationKey, id], queryFn: () => api.get<Automation>(`/api/automations/${id}`), enabled: !!id });

// The newest 50, the page the web reads; the server limits it in SQL.
export const useFetchAutomationRuns = (id: string) =>
  useQuery({ queryKey: [getAutomationRunsKey, id], queryFn: () => api.get<AutomationRun[]>(`/api/automations/${id}/runs?limit=50`), enabled: !!id });

// Only a single run's read carries its event's durable steps.
export const useFetchAutomationRun = (id: string, runId: string) =>
  useQuery({
    queryKey: [getAutomationRunKey, id, runId],
    queryFn: () => api.get<AutomationRun>(`/api/automations/${id}/runs/${runId}`),
    enabled: !!id && !!runId,
  });
