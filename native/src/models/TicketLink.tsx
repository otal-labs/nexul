import type { LinkedTicket } from "@nexul/client-core/ticketLinks";

// The part of GET /api/tickets/{id}/ticket-links the phone shows: one level deep, in one project.
export interface TicketLinkSet {
  parent: LinkedTicket | null;
  children: LinkedTicket[];
  // Where this duplicate was merged, what was merged into it, and a merge an agent proposed (ADR 0265); absent from an
  // older server.
  merged_into?: LinkedTicket | null;
  merged_from?: LinkedTicket[];
  merge_proposed_into?: LinkedTicket | null;
}
