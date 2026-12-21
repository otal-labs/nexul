import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";

import { requires } from "@nexul/client-core/requires";
import type { FailureLabel, TicketEvidence } from "@nexul/client-core/ticketEvidence";

import { api } from "@/api/client";
import { takeTicket } from "@/hooks/TicketHooks";
import { defineQuery } from "@/lib/liveQuery";
import type { Ticket } from "@/models/Ticket";

export const getTicketEvidenceKey = "getTicketEvidence";
export const getProvenTicketsKey = "getProvenTickets";

const ticketEvidenceQuery = defineQuery({
  key: getTicketEvidenceKey,
  fetch: (ticketId: string | undefined) => api.get<TicketEvidence | null>(`/api/tickets/${encodeURIComponent(ticketId ?? "")}/evidence`),
  refreshes: {
    "ticket.evidence_changed": { key: (p) => p.ticket_id },
  },
});

export const useFetchTicketEvidence = (ticketId: string | undefined) =>
  useQuery({ ...ticketEvidenceQuery.options(ticketId), enabled: !!ticketId });

// Once per board, naming the project, so a big board's request stays one size.
const provenTicketsQuery = defineQuery({
  key: getProvenTicketsKey,
  fetch: (projectId: string | undefined) => api.get<Record<string, boolean>>(`/api/tickets/evidence?project_id=${encodeURIComponent(projectId ?? "")}`),
  refreshes: {
    // A CI report never proves a ticket (ADR 0280), so it leaves the board's proven set alone.
    "ticket.evidence_changed": {
      patch: (client, p) =>
        void client.invalidateQueries({ queryKey: [getProvenTicketsKey, p.project_id], exact: true, predicate: () => p.cause !== "report" }),
    },
  },
});

export const useFetchProvenTickets = (projectId: string | undefined) =>
  useQuery({ ...provenTicketsQuery.options(projectId), enabled: !!projectId });

// A product bug on the newest result moves the ticket back to progress, so the ticket it returns is taken too.
export const useClassifyTest = (ticketId: string) => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: requires("tickets:write", ({ resultId, label }: { resultId: string; label: FailureLabel }) =>
      api.put<Ticket>(`/api/tickets/${encodeURIComponent(ticketId)}/tests/${encodeURIComponent(resultId)}/classification`, { classification: label })),
    onSuccess: (ticket) => {
      takeTicket(client, ticket);
      void client.invalidateQueries({ queryKey: [getTicketEvidenceKey, ticketId], exact: true });
    },
  });
};
