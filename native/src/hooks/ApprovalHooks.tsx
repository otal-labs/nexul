import { requires } from "@nexul/client-core/requires";
import type { Approval } from "@nexul/client-core/approval";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";

import { api } from "@/api/client";
import { defineQuery } from "@/lib/liveQuery";

export const getTokenApprovalsKey = "getTokenApprovals";

// A frame names the token, so only its list refetches; a call answered on the web settles here too.
const tokenApprovalsQuery = defineQuery({
  key: getTokenApprovalsKey,
  fetch: async (tokenId: string) =>
    (await api.get<{ items: Approval[]; total: number }>(`/api/auth/approvals?token_id=${encodeURIComponent(tokenId)}&limit=20`)).items,
  refreshes: {
    "approval.requested": { key: (p) => p.token_id },
    "approval.decided": { key: (p) => p.token_id },
  },
  untilPushed: true,
  kept: false,
});

export const useFetchTokenApprovals = (tokenId: string) => useQuery({ ...tokenApprovalsQuery.options(tokenId), enabled: !!tokenId });

// Any answer, or a refusal because it was answered or expired meanwhile, refetches the list for the state that holds now.
export const useDecideApproval = (approval: Approval) => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: requires("none", ({ approve, reason }: { approve: boolean; reason: string }) =>
      api.post<Approval>(`/api/auth/approvals/${approval.id}/${approve ? "approve" : "deny"}`, { reason })),
    onSettled: () => client.invalidateQueries({ queryKey: [getTokenApprovalsKey, approval.token_id] }),
  });
};
