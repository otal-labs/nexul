import { requires } from "@nexul/client-core/requires";
import type { MemoryProposal } from "@nexul/client-core/memoryProposal";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";

import { api } from "@/api/client";
import { defineQuery } from "@/lib/liveQuery";

export const getMemoryProposalsKey = "getMemoryProposals";

// A project's open proposals; another device's accept, dismiss or a new proposal refreshes the list in place.
const memoryProposalsQuery = defineQuery({
  key: getMemoryProposalsKey,
  fetch: (projectId: string) => api.get<MemoryProposal[]>(`/api/memories/proposals?project_id=${encodeURIComponent(projectId)}`),
  refreshes: {
    "memory.proposed": { key: (p) => p.project_id },
    "memory_proposal.accepted": { key: (p) => p.project_id },
    "memory_proposal.dismissed": { key: (p) => p.project_id },
  },
});

// Only people who may write the project's memories see proposals; anyone else sends no request.
export const useFetchMemoryProposals = (projectId: string, mayDecide: boolean) =>
  useQuery({ ...memoryProposalsQuery.options(projectId), enabled: mayDecide && !!projectId });

const useRefetchProposals = (projectId: string) => {
  const client = useQueryClient();
  return () => client.invalidateQueries({ queryKey: [getMemoryProposalsKey, projectId] });
};

// The phone takes the lesson as proposed: an empty edit keeps the proposal's own title, when-to-use and text.
export const useAcceptMemoryProposal = (projectId: string) => {
  const refetch = useRefetchProposals(projectId);
  return useMutation({
    mutationFn: requires("memories:write", (id: string) => api.post<unknown>(`/api/memories/proposals/${id}/accept`, {})),
    onSuccess: refetch,
  });
};

export const useDismissMemoryProposal = (projectId: string) => {
  const refetch = useRefetchProposals(projectId);
  return useMutation({
    mutationFn: requires("memories:write", (id: string) => api.delete<null>(`/api/memories/proposals/${id}`)),
    onSuccess: refetch,
  });
};
