import { useQuery } from "@tanstack/react-query";

import { api } from "@/api/client";
import { defineQuery } from "@/lib/liveQuery";

export const getTicketEvidenceKey = "getTicketEvidence";

// The part of a ticket's evidence (ADR 0225) the phone reads: how many Definition of done lines are ticked (ADR 0258).
export interface TicketEvidence {
  checklist?: { done: number; total: number };
}

const ticketEvidenceQuery = defineQuery({
  key: getTicketEvidenceKey,
  fetch: (ticketId: string | undefined) => api.get<TicketEvidence | null>(`/api/tickets/${encodeURIComponent(ticketId ?? "")}/evidence`),
  refreshes: {
    "ticket.evidence_changed": { key: (p) => p.ticket_id },
  },
});

export const useFetchTicketEvidence = (ticketId: string | undefined) =>
  useQuery({ ...ticketEvidenceQuery.options(ticketId), enabled: !!ticketId });
