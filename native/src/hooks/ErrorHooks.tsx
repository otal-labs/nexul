import { keepPreviousData, useMutation, useQuery, useQueryClient } from "@tanstack/react-query";

import type { ErrorGroup, ErrorGroupStatus, ErrorTracking } from "@nexul/client-core/errorGroups";
import { requires } from "@nexul/client-core/requires";

import { api } from "@/api/client";
import { defineQuery } from "@/lib/liveQuery";

export const getStackErrorsKey = "getStackErrors";

// A frame names the stack and no list, so that stack's groups refetch, current and archived alike.
const stackErrorsQuery = defineQuery({
  key: getStackErrorsKey,
  fetch: (stackId: string | undefined, archived: boolean) => api.get<ErrorTracking>(`/api/stacks/${stackId}/errors${archived ? "?archived=true" : ""}`),
  refreshes: {
    "error.group_created": { key: (p) => p.stack_id },
    "error.group_updated": { key: (p) => p.stack_id },
    "error.regressed": { key: (p) => p.stack_id },
  },
});

export const useFetchStackErrors = (stackId: string | undefined, archived: boolean, enabled: boolean) =>
  useQuery({ ...stackErrorsQuery.options(stackId, archived), enabled: enabled && !!stackId, placeholderData: keepPreviousData });

export const useSetErrorGroupStatus = () => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: requires("stacks:write", ({ id, status }: { id: string; status: ErrorGroupStatus }) => api.patch<ErrorGroup>(`/api/error-groups/${id}`, { status })),
    onSuccess: (group) => client.invalidateQueries({ queryKey: [getStackErrorsKey, group.stack_id] }),
  });
};
