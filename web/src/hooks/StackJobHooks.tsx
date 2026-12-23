import { useInfiniteQuery, useQuery } from "@tanstack/react-query";

import { requires } from "@nexul/client-core/requires";

import { api } from "@/api/client";
import { useChange } from "@/hooks/useChange";
import type { DeployFrame } from "@/hooks/DeployHooks";
import { followEach, type LiveFollower } from "@/lib/live";
import type { JobInput, JobRun, StackJob } from "@/models/StackJob";

export const getStackJobsKey = "getStackJobs";
export const getStackJobRunsKey = "getStackJobRuns";
const getStackJobRunKey = "getStackJobRun";

export const JOB_RUN_PAGE = 25;

interface JobRunPage {
  items: JobRun[];
  total: number;
  next_offset?: number;
}

export const useFetchStackJobs = (stackId: string) =>
  useQuery({
    queryKey: [getStackJobsKey, stackId],
    queryFn: async () => (await api.get<StackJob[]>(`/api/stacks/${stackId}/jobs`)).data,
  });

export const useFetchStackJobRuns = (stackId: string) =>
  useInfiniteQuery({
    queryKey: [getStackJobRunsKey, stackId],
    queryFn: async ({ pageParam }) => (await api.get<JobRunPage>(`/api/stacks/${stackId}/job-runs`, { params: { limit: JOB_RUN_PAGE, offset: pageParam } })).data,
    initialPageParam: 0,
    getNextPageParam: (last) => last.next_offset || undefined,
  });

export const useFetchStackJobRun = (stackId: string, runId: string | null) =>
  useQuery({
    queryKey: [getStackJobRunKey, stackId, runId],
    queryFn: async () => (await api.get<JobRun>(`/api/stacks/${stackId}/job-runs/${runId}`)).data,
    enabled: !!runId,
  });

export const useCreateStackJob = (stackId: string) =>
  useChange({
    mutationFn: requires("stacks:write", async (input: JobInput) => (await api.post<StackJob>(`/api/stacks/${stackId}/jobs`, input)).data),
    refresh: [[getStackJobsKey, stackId]],
    done: "Job added",
  });

export const useUpdateStackJob = (stackId: string) =>
  useChange({
    mutationFn: requires("stacks:write", async ({ id, patch }: { id: string; patch: JobInput }) =>
      (await api.patch<StackJob>(`/api/stacks/${stackId}/jobs/${id}`, patch)).data,
    ),
    refresh: [[getStackJobsKey, stackId]],
  });

export const useDeleteStackJob = (stackId: string) =>
  useChange({
    mutationFn: requires("stacks:write", async (id: string) => api.delete(`/api/stacks/${stackId}/jobs/${id}`)),
    refresh: [[getStackJobsKey, stackId]],
    done: "Job removed",
  });

export const stackJobFollower: LiveFollower = {
  // A frame names the stack, so only its jobs and runs refetch: a job added, changed or removed, a run starting or ending.
  ...followEach(
    ["stack.jobs_changed", "stack.job_succeeded", "stack.job_failed"],
    ({ stack_id, run_id }: { stack_id: string; run_id?: string }, { client }) =>
      Promise.all([
        client.invalidateQueries({ queryKey: [getStackJobsKey, stack_id] }),
        client.invalidateQueries({ queryKey: [getStackJobRunsKey, stack_id] }),
        run_id && client.invalidateQueries({ queryKey: [getStackJobRunKey, stack_id, run_id] }),
      ]),
  ),
  // The jobs say while no runner is connected to run them.
  ...followEach(["runner.connected", "runner.disconnected"], (_payload: unknown, { client }) => client.invalidateQueries({ queryKey: [getStackJobsKey] })),
  // They say why none runs while the stack waits for its first deploy on another machine.
  "service.updated": ({ stack }: { stack: { id: string } }, { client }) => client.invalidateQueries({ queryKey: [getStackJobsKey, stack.id] }),
  "deploy.updated": ({ stack_id, status }: DeployFrame, { client }) => status === "healthy" && client.invalidateQueries({ queryKey: [getStackJobsKey, stack_id] }),
};
