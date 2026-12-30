import { useMutation, useQuery, useQueryClient, type QueryClient } from "@tanstack/react-query";

import { appendLogLines, lastLogSeq, type DeployLogLine } from "@nexul/client-core/deployLog";
import { requires } from "@nexul/client-core/requires";

import { api } from "@/api/client";
import { usePersonNamer } from "@/hooks/PeopleHooks";
import { useCurrentWorkspaceId } from "@/hooks/WorkspaceHooks";
import { defineQuery } from "@/lib/liveQuery";
import { recordQueries } from "@/lib/queryClient";
import type { Deploy } from "@/models/Stack";

export const getDeployKey = "getDeploy";
export const getDeployLogKey = "getDeployLog";
const getDeployLogTailKey = "getDeployLogTail";

export const deployQuery = defineQuery({
  key: getDeployKey,
  fetch: (id: string | undefined) => api.get<Deploy>(`/api/deploys/${id}`),
  refreshes: {
    "deploy.updated": {
      // A log batch leaves the deploy as it was: the server saves everything else on the record before a new status.
      patch: (client, { id, status }) => {
        if (id && client.getQueryData<Deploy>([getDeployKey, id])?.status === status) return;
        void client.invalidateQueries(id ? recordQueries(getDeployKey, id) : { queryKey: [getDeployKey] });
      },
    },
  },
});

export const useFetchDeploy = (id: string | undefined) => useQuery({ ...deployQuery.options(id), enabled: !!id });

// An open log fetches only the lines after its newest one, up to four batches a second; a closed one loads whole on open.
const appendDeployLog = async (client: QueryClient, id: string | undefined) => {
  if (!id) return client.invalidateQueries({ queryKey: [getDeployLogKey] });
  const queryKey = [getDeployLogKey, id];
  const cached = client.getQueryData<DeployLogLine[]>(queryKey);
  if (!cached || !client.getQueryCache().find({ queryKey, exact: true })?.isActive()) return client.invalidateQueries({ queryKey, exact: true });
  const after = lastLogSeq(cached);
  const readTail = () => api.get<DeployLogLine[]>(`/api/deploys/${id}/log?after=${after}`);
  try {
    // Frames that land while this read is out share it, and are followed once more after it for the lines it missed.
    const added = await client.fetchQuery({ queryKey: [getDeployLogTailKey, id, after], queryFn: readTail, staleTime: 0, gcTime: 0 });
    client.setQueryData<DeployLogLine[]>(queryKey, (lines) => appendLogLines(lines ?? [], added));
  } catch {
    await client.invalidateQueries({ queryKey, exact: true });
  }
};

// The deploy screen's log follows the tail off this alone: each batch the frames name is appended to the cached lines.
const deployLogQuery = defineQuery({
  key: getDeployLogKey,
  fetch: (id: string | undefined) => api.get<DeployLogLine[]>(`/api/deploys/${id}/log`),
  refreshes: { "deploy.updated": { patch: (client, p) => void appendDeployLog(client, p.id) } },
  kept: false,
});

export const useFetchDeployLog = (id: string | undefined) => useQuery({ ...deployLogQuery.options(id), enabled: !!id });

// The runner stops the deploy and the live deploy.updated frame carries the new status; this only asks.
export const useCancelDeploy = () => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: requires("deploys:write", (id: string) => api.post<null>(`/api/deploys/${id}/cancel`)),
    onSuccess: (_result, id) => client.invalidateQueries({ queryKey: [getDeployKey, id] }),
  });
};

// Who or what started a deploy, in the web's words: a person, the rule or the pull request behind it.
export const useDeployStarter = () => {
  const nameOf = usePersonNamer(useCurrentWorkspaceId());
  return ({ triggered_by: by, pr_number: pr, rule_name: rule }: Deploy): string => {
    const person = by && `${nameOf(by.replace(/:mcp$/, ""))}${by.endsWith(":mcp") ? " via MCP" : ""}`;
    return [person, pr && `#${pr}`, rule && `rule ${rule}`].filter(Boolean).join(" · ");
  };
};
