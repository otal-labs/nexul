import { useQuery } from "@tanstack/react-query";

import { requires } from "@nexul/client-core/requires";

import { api } from "@/api/client";
import { getAutomationRunsKey } from "@/hooks/AutomationRunHooks";
import { getAutomationsKey } from "@/hooks/AutomationHooks";
import { getAutomationSecretsKey } from "@/hooks/AutomationSecretHooks";
import { getHistoryKey } from "@/hooks/HistoryHooks";
import { useChange } from "@/hooks/useChange";
import type { LiveFollower } from "@/lib/live";
import type { AutomationVersion, AutomationVersionDiff } from "@/models/AutomationVersion";

export const getAutomationVersionDiffKey = "getAutomationVersionDiff";

export const automationHistoryUrl = (automationId: string) => `/api/automations/${automationId}/history`;
export const automationVersionUrl = (automationId: string, sequence: number) => `/api/automations/${automationId}/versions/${sequence}`;

export const useFetchAutomationVersionDiff = (automationId: string | undefined) =>
  useQuery({
    queryKey: [getAutomationVersionDiffKey, automationId],
    queryFn: async () =>
      (await api.get<AutomationVersionDiff>(`/api/automations/${automationId}/versions/diff`)).data,
    enabled: !!automationId,
  });

const versionKeys = (automationId: string) => [
  [getAutomationVersionDiffKey, automationId],
  [getHistoryKey, automationHistoryUrl(automationId)],
  ["getAutomation", automationId],
  [getAutomationsKey],
];

export const useMergeAutomationVersion = (automationId: string) =>
  useChange({
    mutationFn: requires("automations:write", async (versionId: string) =>
      (await api.post<AutomationVersion>(`/api/automations/${automationId}/versions/${versionId}/merge`)).data),
    refresh: versionKeys(automationId),
    done: "Version merged",
  });

export const useRollbackAutomationVersion = (automationId: string) =>
  useChange({
    mutationFn: requires("automations:write", async (versionId: string) =>
      (await api.post<AutomationVersion>(`/api/automations/${automationId}/versions/${versionId}/rollback`)).data),
    refresh: versionKeys(automationId),
    done: "Rolled back",
  });

// The frame names the automation, or none for the workspace's secrets, so only what shows that one is read again.
export const automationFollower: LiveFollower = {
  "automation.changed": ({ workspace_id, automation_id }: { workspace_id: string; automation_id?: string }, { client }) => {
    if (!automation_id) return client.invalidateQueries({ queryKey: [getAutomationSecretsKey, { workspace_id }] });
    return Promise.all([
      client.invalidateQueries({ queryKey: [getAutomationsKey, workspace_id] }),
      client.invalidateQueries({ queryKey: ["getAutomation", automation_id] }),
      client.invalidateQueries({ queryKey: [getAutomationVersionDiffKey, automation_id] }),
      client.invalidateQueries({ queryKey: [getHistoryKey, automationHistoryUrl(automation_id)] }),
    ]);
  },
  "automation.event_skipped": ({ workspace_id, automation_id }: { workspace_id: string; automation_id: string }, { client }) =>
    Promise.all([client.invalidateQueries({ queryKey: [getAutomationsKey, workspace_id] }), client.invalidateQueries({ queryKey: [getAutomationRunsKey, automation_id] })]),
};
