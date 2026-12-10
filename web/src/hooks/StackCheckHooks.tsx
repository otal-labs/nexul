import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { toast } from "sonner";

import { requires } from "@nexul/client-core/requires";

import { api, errorMessage } from "@/api/client";
import { followEach, type LiveFollower } from "@/lib/live";
import type { CheckInput, StackCheck, StackChecks } from "@/models/StackCheck";

export const getStackChecksKey = "getStackChecks";

export const useFetchStackChecks = (stackId: string) =>
  useQuery({
    queryKey: [getStackChecksKey, stackId],
    queryFn: async () => (await api.get<StackChecks>(`/api/stacks/${stackId}/checks`)).data,
  });

// The answer keeps a heartbeat's ping_url for the caller to show once; the list refetches without it.
export const useCreateStackCheck = (stackId: string) => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: requires("stacks:write", async (input: CheckInput) => (await api.post<StackCheck>(`/api/stacks/${stackId}/checks`, input)).data),
    onSuccess: async () => {
      await client.invalidateQueries({ queryKey: [getStackChecksKey, stackId] });
      toast.success("Check added");
    },
  });
};

export const useUpdateStackCheck = (stackId: string) => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: requires("stacks:write", async ({ id, patch }: { id: string; patch: CheckInput }) =>
      (await api.patch<StackCheck>(`/api/stacks/${stackId}/checks/${id}`, patch)).data,
    ),
    onSuccess: () => client.invalidateQueries({ queryKey: [getStackChecksKey, stackId] }),
    onError: (error) => toast.error(errorMessage(error)),
  });
};

export const useDeleteStackCheck = (stackId: string) => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: requires("stacks:write", async (id: string) => api.delete(`/api/stacks/${stackId}/checks/${id}`)),
    onSuccess: async () => {
      await client.invalidateQueries({ queryKey: [getStackChecksKey, stackId] });
      toast.success("Check removed");
    },
    onError: (error) => toast.error(errorMessage(error)),
  });
};

// A frame names the stack, so only its checks refetch: an add, a change, a status flip, an episode opening or closing.
export const stackCheckFollower: LiveFollower = followEach(
  ["stack.checks_changed", "stack.check_failed", "stack.check_recovered", "stack.check_certificate_expiring", "stack.check_switched_off"],
  ({ stack_id }: { stack_id: string }, { client }) => client.invalidateQueries({ queryKey: [getStackChecksKey, stack_id] }),
);
