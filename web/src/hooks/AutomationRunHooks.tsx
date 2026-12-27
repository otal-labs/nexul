import { useQuery } from "@tanstack/react-query";

import type { AutomationRun, AutomationStartedRun } from "@nexul/client-core/automationRun";
import { requires } from "@nexul/client-core/requires";

import { api } from "@/api/client";
import { getAutomationsKey } from "@/hooks/AutomationHooks";
import { useChange } from "@/hooks/useChange";

// Past the longest the server waits: 20 seconds for the run going on to end, 35 for this one.
const RUN_TIMEOUT_MS = 70_000;

export const getAutomationRunsKey = "getAutomationRuns";

// The newest 50 runs, or with failedOnly the newest 50 failures and crashes.
export const useFetchAutomationRuns = (automationId: string | undefined, failedOnly = false) =>
  useQuery({
    queryKey: [getAutomationRunsKey, automationId, failedOnly],
    queryFn: async () =>
      (await api.get<AutomationRun[]>(`/api/automations/${automationId}/runs`, { params: failedOnly ? { outcome: "failed" } : {} })).data,
    enabled: !!automationId,
  });

export const useFetchAutomationRun = (automationId: string | undefined, runId: string | undefined) =>
  useQuery({
    queryKey: ["getAutomationRun", automationId, runId],
    queryFn: async () =>
      (await api.get<AutomationRun>(`/api/automations/${automationId}/runs/${runId}`)).data,
    enabled: !!automationId && !!runId,
  });

// Runs the automation for real with the values given; the answer lives on the mutation.
export const useRunAutomation = (automationId: string) =>
  useChange({
    mutationFn: requires("automations:run", async (inputs: Record<string, string | number | boolean>) =>
      (await api.post<AutomationStartedRun>(`/api/automations/${automationId}/run`, { inputs }, { timeout: RUN_TIMEOUT_MS })).data),
    refresh: [[getAutomationRunsKey, automationId], ["getAutomation", automationId], [getAutomationsKey]],
  });
