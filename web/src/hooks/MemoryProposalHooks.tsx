import { useMutation, useQuery, useQueryClient, type QueryClient } from "@tanstack/react-query";
import { toast } from "sonner";

import type { MemoryProposal } from "@nexul/client-core/memoryProposal";
import { requires } from "@nexul/client-core/requires";

import { api, errorMessage } from "@/api/client";
import { getMemoriesKey } from "@/hooks/MemoryHooks";
import { followEach, type LiveFollower } from "@/lib/live";
import type { Memory } from "@/models/Memory";
import type { AcceptProposalFormData } from "@/models/MemoryProposal";

export const getMemoryProposalsKey = "getMemoryProposals";

// Only people who may write memories see proposals; enabled is false for everyone else, so they send no request.
export const useFetchMemoryProposals = (projectId: string, enabled: boolean) =>
  useQuery({
    queryKey: [getMemoryProposalsKey, projectId],
    queryFn: async () => (await api.get<MemoryProposal[]>("/api/memories/proposals", { params: { project_id: projectId } })).data,
    enabled: enabled && projectId !== "",
  });

const refetchProposals = (client: QueryClient, projectId: string) =>
  client.invalidateQueries({ queryKey: [getMemoryProposalsKey, projectId], exact: true });

export const useAcceptMemoryProposal = (projectId: string) => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: requires("memories:write", async ({ id, ...text }: AcceptProposalFormData & { id: string }) =>
      (await api.post<Memory>(`/api/memories/proposals/${id}/accept`, text)).data,
    ),
    onSuccess: async () => {
      await Promise.all([refetchProposals(client, projectId), client.invalidateQueries({ queryKey: [getMemoriesKey] })]);
      toast.success("Memory saved");
    },
    onError: (error) => toast.error(errorMessage(error)),
  });
};

export const useDismissMemoryProposal = (projectId: string) => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: requires("memories:write", async (id: string) => {
      await api.delete(`/api/memories/proposals/${id}`);
    }),
    onSuccess: async () => {
      await refetchProposals(client, projectId);
      toast.success("Proposal dismissed");
    },
    onError: (error) => toast.error(errorMessage(error)),
  });
};

export const memoryProposalFollower: LiveFollower = {
  ...followEach(["memory.proposed", "memory_proposal.accepted", "memory_proposal.dismissed"], ({ project_id }: { project_id: string }, { client }) =>
    refetchProposals(client, project_id),
  ),
};
