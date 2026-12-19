import type { LinkedTicket } from "@nexul/client-core/ticketLinks";

// The part of GET /api/tickets/{id}/ticket-links the phone shows: one level deep, in one project.
export interface TicketLinkSet {
  parent: LinkedTicket | null;
  children: LinkedTicket[];
}
