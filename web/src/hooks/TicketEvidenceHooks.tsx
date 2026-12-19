import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { toast } from "sonner";

import { requires } from "@nexul/client-core/requires";
import type { FailureLabel, TicketEvidence } from "@nexul/client-core/ticketEvidence";

import { api, errorMessage } from "@/api/client";
import type { LiveFollower } from "@/lib/live";

export const getTicketEvidenceKey = "getTicketEvidence";
const getProvenTicketsKey = "getProvenTickets";

export const useFetchTicketEvidence = (ticketId: string | undefined) =>
  useQuery({
    queryKey: [getTicketEvidenceKey, ticketId],
    queryFn: async () => (await api.get<TicketEvidence | null>(`/api/tickets/${ticketId}/evidence`)).data,
    enabled: !!ticketId,
  });

// Once per board, naming the project, so a big board's request stays one size.
export const useFetchProvenTickets = (projectId: string | undefined) =>
  useQuery({
    queryKey: [getProvenTicketsKey, projectId],
    queryFn: async () => (await api.get<Record<string, boolean>>("/api/tickets/evidence", { params: { project_id: projectId } })).data,
    enabled: !!projectId,
  });

interface EvidenceFrame {
  ticket_id: string;
  project_id: string;
  cause: string;
}

// A CI report never proves a ticket (ADR 0280), so it leaves the board's proven set alone.
export const ticketEvidenceFollower: LiveFollower = {
  "ticket.evidence_changed": ({ ticket_id: ticketId, project_id: projectId, cause }: EvidenceFrame, { client }) =>
    Promise.all([
      client.invalidateQueries({ queryKey: [getTicketEvidenceKey, ticketId], exact: true }),
      cause !== "report" && client.invalidateQueries({ queryKey: [getProvenTicketsKey, projectId], exact: true }),
    ]),
};

// The label lands through ticket.evidence_changed, and a product bug's move through the ticket's own frame.
export const useClassifyTest = (ticketId: string) => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: requires("tickets:write", async ({ resultId, label }: { resultId: string; label: FailureLabel }) =>
      (await api.put(`/api/tickets/${ticketId}/tests/${resultId}/classification`, { classification: label })).data),
    onSuccess: () => client.invalidateQueries({ queryKey: [getTicketEvidenceKey, ticketId], exact: true }),
    onError: (error) => toast.error(errorMessage(error)),
  });
};
