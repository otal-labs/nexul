import { useQuery } from "@tanstack/react-query";

import { api } from "@/api/client";
import type { LiveFollower } from "@/lib/live";
import type { TicketEvidence } from "@/models/TicketEvidence";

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
