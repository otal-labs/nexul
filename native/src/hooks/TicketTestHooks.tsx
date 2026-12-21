import { useQuery } from "@tanstack/react-query";

import type { TestTarget } from "@nexul/client-core/ticketEvidence";

import { api } from "@/api/client";
import { defineQuery } from "@/lib/liveQuery";

export const getTestTargetKey = "getTestTarget";

const testTargetQuery = defineQuery({
  key: getTestTargetKey,
  fetch: (ticketId: string) => api.get<TestTarget>(`/api/tickets/${encodeURIComponent(ticketId)}/test-target`),
  refreshes: {
    // Every log flush sends this frame and the frame doesn't name the target's stack, so only a healthy deploy refetches.
    "deploy.updated": {
      patch: (client, p) =>
        void client.invalidateQueries({ queryKey: [getTestTargetKey], refetchType: p.status === "healthy" ? "active" : "none" }),
    },
    // A pull request linked or unlinked brings or drops the branch the preview is found by.
    "ticket.evidence_changed": { key: (p) => p.ticket_id },
  },
});

export const useFetchTestTarget = (ticketId: string) => useQuery(testTargetQuery.options(ticketId));
