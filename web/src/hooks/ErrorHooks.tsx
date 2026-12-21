import { keepPreviousData, useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { toast } from "sonner";

import type { ErrorGroup, ErrorGroupStatus, ErrorTracking } from "@nexul/client-core/errorGroups";
import { requires } from "@nexul/client-core/requires";

import { api, errorMessage } from "@/api/client";
import { followEach, type LiveFollower } from "@/lib/live";

export const getStackErrorsKey = "getStackErrors";

export const useFetchStackErrors = (stackId: string, archived: boolean, enabled: boolean) =>
  useQuery({
    queryKey: [getStackErrorsKey, stackId, archived],
    queryFn: async () => (await api.get<ErrorTracking>(`/api/stacks/${stackId}/errors`, { params: archived ? { archived: true } : {} })).data,
    enabled,
    placeholderData: keepPreviousData,
  });

export const useSetErrorTracking = (stackId: string) => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: requires("stacks:write", async (enabled: boolean) => (await api.put<ErrorTracking>(`/api/stacks/${stackId}/errors`, { enabled })).data),
    onSuccess: (_, enabled) => {
      toast.success(enabled ? "Error tracking on" : "Error tracking off");
      return client.invalidateQueries({ queryKey: [getStackErrorsKey, stackId] });
    },
    onError: (error) => toast.error(errorMessage(error)),
  });
};

export const useSetErrorGroupStatus = () => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: requires("stacks:write", async ({ id, status }: { id: string; status: ErrorGroupStatus }) =>
      (await api.patch<ErrorGroup>(`/api/error-groups/${id}`, { status })).data),
    onSuccess: (group) => client.invalidateQueries({ queryKey: [getStackErrorsKey, group.stack_id] }),
    onError: (error) => toast.error(errorMessage(error)),
  });
};

// A frame names the stack and no counts, so its group list refetches; a burst's count arrives at most once a minute.
export const errorFollower: LiveFollower = followEach(["error.group_created", "error.group_updated", "error.regressed"], ({ stack_id }: { stack_id: string }, { client }) =>
  client.invalidateQueries({ queryKey: [getStackErrorsKey, stack_id] }),
);
