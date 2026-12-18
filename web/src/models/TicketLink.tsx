import type { LinkedTicket } from "@nexul/client-core/ticketLinks";

// Both directions of a ticket's links; blocked holds while any blocker is neither finished nor in a done-stage column.
export interface TicketLinkSet {
  found_in: LinkedTicket | null;
  origin_unknown: boolean;
  bugs_found: LinkedTicket[];
  blocked_by: LinkedTicket[];
  blocks: LinkedTicket[];
  blocked: boolean;
  // The ticket this one is a sub-ticket of, and its own sub-tickets; one level deep, in one project.
  parent: LinkedTicket | null;
  children: LinkedTicket[];
  // The ticket this duplicate was merged into, the duplicates merged into this one, and a merge someone proposed
  // that waits on a person (ADR 0265); an older server sends none.
  merged_into?: LinkedTicket | null;
  merged_from?: LinkedTicket[];
  merge_proposed_into?: LinkedTicket | null;
}

// Blocked ticket id to the blockers it still waits on; a ticket with none is absent.
export type BlockersByTicket = Record<string, LinkedTicket[]>;
