import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { toast } from "sonner";

import type { Approval } from "@nexul/client-core/approval";
import { requires } from "@nexul/client-core/requires";

import { api, errorMessage } from "@/api/client";
import { followEach, type LiveFollower } from "@/lib/live";

const getTokenApprovalsKey = "getTokenApprovals";

// One token's newest calls, waiting first in time order of asking; the notice opens these.
export const useFetchTokenApprovals = (tokenId: string) =>
  useQuery({
    queryKey: [getTokenApprovalsKey, tokenId],
    queryFn: async () => (await api.get<{ items: Approval[]; total: number }>("/api/auth/approvals", { params: { token_id: tokenId, limit: 20 } })).data.items,
    enabled: !!tokenId,
  });

// A held call wakes on the server, not through this client; the list refetches with the answer in it.
export const useDecideApproval = (approval: Approval) => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: requires("none", async ({ approve, reason }: { approve: boolean; reason?: string }) =>
      (await api.post<Approval>(`/api/auth/approvals/${approval.id}/${approve ? "approve" : "deny"}`, { reason: reason ?? "" })).data),
    onSuccess: async (decided) => {
      await client.invalidateQueries({ queryKey: [getTokenApprovalsKey, approval.token_id], exact: true });
      toast.success(decided.status === "approved" ? "Approved. The call runs once." : "Denied. The agent is told why.");
    },
    onError: (error) => toast.error(errorMessage(error)),
  });
};

// Clears a flood of waiting calls in one go; each held call hears the denial.
export const useDenyWaiting = (tokenId: string) => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: requires("none", async () => (await api.post<{ denied: number }>(`/api/auth/tokens/${tokenId}/deny-waiting`, {})).data),
    onSuccess: async ({ denied }) => {
      await client.invalidateQueries({ queryKey: [getTokenApprovalsKey, tokenId], exact: true });
      toast.success(`Denied ${denied} waiting ${denied === 1 ? "call" : "calls"}. Revoke the token to stop it asking.`);
    },
    onError: (error) => toast.error(errorMessage(error)),
  });
};

// A frame names the token, so only its list refetches; one answered elsewhere settles here too.
export const approvalFollower: LiveFollower = followEach(
  ["approval.requested", "approval.decided"],
  ({ token_id: tokenId }: { token_id: string }, { client }) => client.invalidateQueries({ queryKey: [getTokenApprovalsKey, tokenId], exact: true }),
);
