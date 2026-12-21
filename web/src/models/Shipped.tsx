import type { ShippedTicket } from "@nexul/client-core/shipped";

export const shippedTicketPath = (ticket: ShippedTicket): string => `/tickets/${ticket.key || ticket.id}`;
