import { useMutation, useQuery, useQueryClient, type QueryKey } from "@tanstack/react-query";
import { toast } from "sonner";

import type { Pipeline, PipelineRun, PipelineStep } from "@nexul/client-core/pipelines";
import { requires } from "@nexul/client-core/requires";

import { api, errorMessage } from "@/api/client";
import { useChange } from "@/hooks/useChange";
import { followEach, type LiveFollower } from "@/lib/live";

const getPipelinesKey = "getPipelines";
const getPipelineRunKey = "getPipelineRun";

interface RunResponse {
  run: PipelineRun | null;
}

export const useFetchPipelines = (workspaceId: string, enabled = true) =>
  useQuery({
    queryKey: [getPipelinesKey, workspaceId],
    queryFn: async () => (await api.get<{ pipelines: Pipeline[] }>("/api/plays/pipelines", { params: { workspace_id: workspaceId } })).data.pipelines,
    enabled: enabled && workspaceId !== "",
  });

export interface PipelineBody {
  workspace_id: string;
  name: string;
  steps: PipelineStep[];
}

export const useCreatePipeline = (workspaceId: string) =>
  useChange({
    mutationFn: requires("plays:write", async (body: PipelineBody) => (await api.post<Pipeline>("/api/plays/pipelines", body)).data),
    refresh: [[getPipelinesKey, workspaceId]],
    done: "Pipeline created",
  });

export const useUpdatePipeline = (workspaceId: string, pipelineId: string) =>
  useChange({
    mutationFn: requires("plays:write", async (body: PipelineBody) => (await api.put<Pipeline>(`/api/plays/pipelines/${pipelineId}`, body)).data),
    refresh: [[getPipelinesKey, workspaceId]],
    done: "Pipeline saved",
  });

export const useDeletePipeline = (workspaceId: string, pipelineId: string) =>
  useChange({
    mutationFn: requires("plays:delete", async () => api.delete(`/api/plays/pipelines/${pipelineId}`)),
    refresh: [[getPipelinesKey, workspaceId]],
    done: "Pipeline deleted",
  });

// The newest pipeline on a ticket, null while none ever started.
export const useFetchPipelineRun = (ticketId: string) =>
  useQuery({
    queryKey: [getPipelineRunKey, ticketId],
    queryFn: async () => (await api.get<RunResponse>("/api/plays/pipeline-runs", { params: { ticket_id: ticketId } })).data.run,
  });

const useRunMutation = <V,>(ticketId: string, request: (vars: V) => Promise<RunResponse>, alsoStale?: QueryKey) => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: request,
    onSuccess: ({ run }) => client.setQueryData([getPipelineRunKey, ticketId], run),
    onError: async (error) => {
      toast.error(errorMessage(error));
      // A refusal is often a page behind the run, so the next try starts from where it is.
      await client.invalidateQueries({ queryKey: [getPipelineRunKey, ticketId] });
      if (alsoStale) await client.invalidateQueries({ queryKey: alsoStale });
    },
  });
};

export const useStartPipeline = (ticketId: string, workspaceId: string) =>
  useRunMutation(
    ticketId,
    requires("plays:run", async ({ id, rev }: Pick<Pipeline, "id" | "rev">) => (await api.post<RunResponse>("/api/plays/pipeline-runs", { ticket_id: ticketId, pipeline_id: id, rev })).data),
    [getPipelinesKey, workspaceId],
  );

export interface GateDecision {
  approve: boolean;
  to?: number;
  note?: string;
}

export const useDecideGate = ({ id: runId, ticket_id: ticketId, rev }: PipelineRun) =>
  useRunMutation(ticketId, requires("tickets:write", async (decision: GateDecision) => (await api.post<RunResponse>(`/api/plays/pipeline-runs/${runId}/decision`, { ...decision, rev })).data));

export const useResumePipeline = ({ id: runId, ticket_id: ticketId }: PipelineRun) =>
  useRunMutation(ticketId, requires("none", async () => (await api.post<RunResponse>(`/api/plays/pipeline-runs/${runId}/resume`)).data));

export const useCancelPipeline = ({ id: runId, ticket_id: ticketId }: PipelineRun) =>
  useRunMutation(ticketId, requires("tickets:write", async () => (await api.post<RunResponse>(`/api/plays/pipeline-runs/${runId}/cancel`)).data));

export const pipelineFollower: LiveFollower = {
  "pipeline.changed": ({ workspace_id }: { workspace_id: string }, { client }) => client.invalidateQueries({ queryKey: [getPipelinesKey, workspace_id] }),
  // Each comes with a run_updated, which refetches the ticket's; these two are for the inbox.
  ...followEach(["pipeline.run_updated"], ({ ticket_id }: { ticket_id: string }, { client }) => client.invalidateQueries({ queryKey: [getPipelineRunKey, ticket_id] })),
};
