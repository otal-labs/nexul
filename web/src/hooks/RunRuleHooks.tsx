import { keepPreviousData, useMutation, useQuery, useQueryClient } from "@tanstack/react-query";

import { requires } from "@nexul/client-core/requires";

import { api } from "@/api/client";
import { followEach, type LiveFollower } from "@/lib/live";
import type { RunRule, RunRuleKind, RunRuleTried, RunRuleTry } from "@/models/RunRule";
import { useWorkspaceStore } from "@/stores/workspaceStore";

export const getRunRulesKey = "getRunRules";
export const tryRunRulesKey = "tryRunRules";

export const useFetchRunRules = () => {
  const workspaceId = useWorkspaceStore((s) => s.selectedWorkspaceId);
  return useQuery({
    queryKey: [getRunRulesKey, workspaceId],
    queryFn: async () => (await api.get<RunRule[]>("/api/plays/rules", { params: { workspace_id: workspaceId } })).data,
    enabled: workspaceId !== "",
  });
};

export const useAddRunRule = () => {
  const client = useQueryClient();
  const workspaceId = useWorkspaceStore((s) => s.selectedWorkspaceId);
  return useMutation({
    mutationFn: requires(
      "plays:rules",
      async (rule: { project_id: string; kind: RunRuleKind; pattern: string }) => (await api.post<RunRule>("/api/plays/rules", { workspace_id: workspaceId, ...rule })).data,
    ),
    onSuccess: () => client.invalidateQueries({ queryKey: [getRunRulesKey, workspaceId] }),
  });
};

export const useRemoveRunRule = () => {
  const client = useQueryClient();
  const workspaceId = useWorkspaceStore((s) => s.selectedWorkspaceId);
  return useMutation({
    mutationFn: requires("plays:rules", async (id: string) => api.delete(`/api/plays/rules/${id}`)),
    onSuccess: () => client.invalidateQueries({ queryKey: [getRunRulesKey, workspaceId] }),
  });
};

// Which rule would refuse a command, answered by the code that checks a run's; the saved rules are part of the key, so a change asks again.
export const useTryRunRules = (input: RunRuleTry) => {
  const workspaceId = useWorkspaceStore((s) => s.selectedWorkspaceId);
  const { data: rules } = useFetchRunRules();
  return useQuery({
    queryKey: [tryRunRulesKey, workspaceId, input, rules?.map((r) => r.id)],
    queryFn: requires("plays:read", async () => (await api.post<RunRuleTried>("/api/plays/rules/try", { workspace_id: workspaceId, ...input })).data),
    enabled: workspaceId !== "" && input.command.trim() !== "",
    placeholderData: keepPreviousData,
    retry: false,
  });
};

export const runRulesFollower: LiveFollower = followEach(["play.rules_changed"], ({ workspace_id }: { workspace_id: string }, { client }) =>
  client.invalidateQueries({ queryKey: [getRunRulesKey, workspace_id], exact: true }),
);
