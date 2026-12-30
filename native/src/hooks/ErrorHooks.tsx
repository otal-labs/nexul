import { keepPreviousData, useMutation, useQuery, useQueryClient } from "@tanstack/react-query";

import type { ErrorGroup, ErrorGroupStatus, ErrorTracking } from "@nexul/client-core/errorGroups";
import { requires } from "@nexul/client-core/requires";

import { api } from "@/api/client";
import { defineQuery } from "@/lib/liveQuery";
import { shownAtOnce } from "@/lib/shownAtOnce";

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
  kept: false,
});

export const useFetchStackErrors = (stackId: string | undefined, archived: boolean) =>
  useQuery({ ...stackErrorsQuery.options(stackId, archived), enabled: !!stackId, placeholderData: keepPreviousData });

// The move shows on the tap, in the list it was made from; the reread then files the group where it belongs.
export const useSetErrorGroupStatus = (stackId: string, archived: boolean) => {
  const client = useQueryClient();
  return useMutation({
    ...shownAtOnce<ErrorTracking, { id: string; status: ErrorGroupStatus }>(client, stackErrorsQuery.options(stackId, archived).queryKey, (now, { id, status }) => ({
      ...now,
      groups: now.groups.map((g) => (g.id === id ? { ...g, status } : g)),
    })),
    mutationFn: requires("stacks:write", ({ id, status }: { id: string; status: ErrorGroupStatus }) => api.patch<ErrorGroup>(`/api/error-groups/${id}`, { status })),
    onSuccess: (group) => client.invalidateQueries({ queryKey: [getStackErrorsKey, group.stack_id] }),
  });
};
