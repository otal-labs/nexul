import type { AutomationRun } from "@nexul/client-core/automationRun";
import { useQuery } from "@tanstack/react-query";

import { api } from "@/api/client";
import { useCurrentWorkspaceId } from "@/hooks/WorkspaceHooks";
import { only, type Parts } from "@/lib/keptParts";
import { defineQuery } from "@/lib/liveQuery";
import type { Automation } from "@/models/Automation";

export const getAutomationsKey = "getAutomations";
export const getAutomationKey = "getAutomation";
export const getAutomationRunsKey = "getAutomationRuns";
export const getAutomationRunKey = "getAutomationRun";

// The server also sends the values its settings were filled in with, and the defaults its runs by hand start from.
const automationParts: Parts<Automation> = {
  id: true, workspace_id: true, name: true, description: true, kind: true, enabled: true, creator_inactive: true, subscriptions: true, run_inputs: false, last_run: true,
};

const automationPart = only<Automation>(automationParts);
// That it runs by hand stays known, without the values.
const keptAutomation = (automation: Automation): Automation => ({ ...automationPart(automation), ...(automation.run_inputs ? { run_inputs: true } : {}) });

const automationsQuery = defineQuery({
  key: getAutomationsKey,
  fetch: (workspaceId: string | undefined) => api.get<Automation[]>(`/api/automations?workspace_id=${encodeURIComponent(workspaceId ?? "")}`),
  refreshes: { "automation.changed": { key: (p) => p.workspace_id } },
  kept: (automations) => automations.map(keptAutomation),
});

export const useFetchAutomations = () => {
  const workspaceId = useCurrentWorkspaceId();
  return useQuery({ ...automationsQuery.options(workspaceId), enabled: !!workspaceId });
};

export const automationQuery = defineQuery({
  key: getAutomationKey,
  fetch: (id: string) => api.get<Automation>(`/api/automations/${id}`),
  // The frame names no automation when only the workspace's secrets changed.
  refreshes: {
    "automation.changed": {
      patch: (client, p) => void client.invalidateQueries({ queryKey: [getAutomationKey, p.automation_id], exact: true }),
    },
  },
  kept: keptAutomation,
});

export const useFetchAutomation = (id: string) => useQuery({ ...automationQuery.options(id), enabled: !!id });

// No frame names a run that ended, as on the web, so runs refetch on open, on foreground and on a pull.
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
