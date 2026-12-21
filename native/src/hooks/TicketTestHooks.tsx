import { useQuery } from "@tanstack/react-query";

import { api } from "@/api/client";
import { defineQuery } from "@/lib/liveQuery";

export const getTestTargetKey = "getTestTarget";

// Where a ticket is tested: its branch's preview, or a shared environment other work lands on too. An empty url means
// nothing is safe to test on, since production is never offered; deploy_id and commit name its newest healthy deploy.
export interface TestTarget {
  url: string;
  kind?: "preview" | "shared";
  branch?: string;
  deploy_id?: string;
  commit?: string;
}

const testTargetQuery = defineQuery({
  key: getTestTargetKey,
  fetch: (ticketId: string) => api.get<TestTarget>(`/api/tickets/${encodeURIComponent(ticketId)}/test-target`),
  refreshes: {
    // The frame doesn't say which stack is the target, and only an open testing ticket holds this query.
    "deploy.updated": "all",
    // A pull request linked or unlinked brings or drops the branch the preview is found by.
    "ticket.evidence_changed": { key: (p) => p.ticket_id },
  },
});

export const useFetchTestTarget = (ticketId: string) => useQuery(testTargetQuery.options(ticketId));
