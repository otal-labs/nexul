import { linkedTicketKey, type LinkedTicket } from "@nexul/client-core/ticketLinks";

// The link is the other ticket's own, which the server keeps as it is while that one is merged.
export const mergedAway = (ticket: LinkedTicket) => (ticket.merged ? `${linkedTicketKey(ticket)} is merged into another ticket. Un-merge it first.` : undefined);

export const subTicketsTitle = (children: LinkedTicket[]) => `Sub-tickets · ${children.filter((t) => t.done).length} of ${children.length} done`;
