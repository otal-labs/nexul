import { useMutation, useQuery, useQueryClient, type QueryClient } from "@tanstack/react-query";
import { toast } from "sonner";

import type { DeployStatus } from "@nexul/client-core/deployStates";
import { appendLogLines, type DeployLogLine, lastLogSeq } from "@nexul/client-core/deployLog";
import type { DeployPage } from "@nexul/client-core/deployPages";
import { requires } from "@nexul/client-core/requires";

import { api, errorMessage } from "@/api/client";
import type { Deploy } from "@/models/Stack";
import { refetchHolding, type LiveFollower } from "@/lib/live";

export const getDeployKey = "getDeploy";
export const getDeployLogKey = "getDeployLog";
const getDeployLogTailKey = "getDeployLogTail";

export const useFetchDeploy = (id: string | undefined) =>
  useQuery({
    queryKey: [getDeployKey, id],
    queryFn: async () => (await api.get<Deploy>(`/api/deploys/${id}`)).data,
    enabled: !!id,
  });

export const useFetchDeployLog = (id: string | undefined) =>
  useQuery({
    queryKey: [getDeployLogKey, id],
    queryFn: async () => (await api.get<DeployLogLine[]>(`/api/deploys/${id}/log`)).data,
    enabled: !!id,
  });

export const useCancelDeploy = () => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: requires("deploys:write", async (id: string) => api.post(`/api/deploys/${id}/cancel`)),
    onSuccess: async (_data, id) => {
      await client.invalidateQueries({ queryKey: [getDeployKey, id] });
      toast.success("Cancel requested", { description: "If the old version is already down, the deploy goes on. Cancel again to end it anyway." });
    },
    onError: (error) => toast.error(errorMessage(error)),
  });
};

// A deploy.updated frame: the record's status, or its log, changed (internal/deploy/events.go).
export interface DeployFrame {
  id: string;
  status: DeployStatus;
  stack_id: string;
  created_at?: string;
}

// A log batch leaves the newest deploy as it was, so the stack's deploys refetch, its loaded history windows with them,
// only for a new deploy or a new status.
export const refetchDeployHistory = (client: QueryClient, key: string, { id, status, stack_id }: DeployFrame) => {
  const queryKey = [key, stack_id];
  if (client.getQueryData<DeployPage<Deploy>>(queryKey)?.items.find((d) => d.id === id)?.status === status) return;
  return client.invalidateQueries({ queryKey });
};

// A log batch leaves the open deploy as it was too: the server saves everything else on the record before a new status.
const refetchDeploy = (client: QueryClient, { id, status }: DeployFrame) => {
  const queryKey = [getDeployKey, id];
  if (client.getQueryData<Deploy>(queryKey)?.status === status) return;
  return client.invalidateQueries({ queryKey, exact: true });
};

// An open log fetches only the lines after its newest one, up to four batches a second; a closed one loads whole on open.
const appendDeployLog = async (client: QueryClient, id: string) => {
  const queryKey = [getDeployLogKey, id];
  const cached = client.getQueryData<DeployLogLine[]>(queryKey);
  if (!cached || !client.getQueryCache().find({ queryKey, exact: true })?.isActive()) return client.invalidateQueries({ queryKey, exact: true });
  const after = lastLogSeq(cached);
  const readTail = async () => (await api.get<DeployLogLine[]>(`/api/deploys/${id}/log?after=${after}`)).data;
  try {
    // Frames that land while this read is out share it, and are followed once more after it for the lines it missed.
    const added = await client.fetchQuery({ queryKey: [getDeployLogTailKey, id, after], queryFn: readTail, staleTime: 0, gcTime: 0 });
    client.setQueryData<DeployLogLine[]>(queryKey, (lines) => appendLogLines(lines ?? [], added));
  } catch {
    await client.invalidateQueries({ queryKey, exact: true });
  }
};

export const deployFollower: LiveFollower = {
  // Only deploy.updated refetches the record; the runner's topics fire before the deploy domain commits the change.
  "deploy.updated": (frame: DeployFrame, { client }) => Promise.all([refetchDeploy(client, frame), appendDeployLog(client, frame.id)]),
  // A deleted stack takes its deploys with it, so an open one finds out by reading it.
  "service.deleted": ({ id }: { id: string }, { client }) => refetchHolding(client, [getDeployKey], (deploy: Deploy) => deploy.stack_id === id),
};
