import type { TicketStatus } from "@/models/Ticket";

// The ticket at the other end of a found-in, blocked-by or parent link; done reads its column's stage, never the name, and
// finished means a pull request of it merged.
export interface LinkedTicket {
  id: string;
  project_id: string;
  prefix: string;
  number: number;
  title: string;
  status: TicketStatus;
  done: boolean;
  finished: boolean;
}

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

// Parent ticket id to how many of its sub-tickets sit in a done-stage column; a ticket without any is absent.
export type SubProgressByTicket = Record<string, { done: number; total: number }>;

// Blocked ticket id to the blockers it still waits on; a ticket with none is absent.
export type BlockersByTicket = Record<string, LinkedTicket[]>;

export const linkedTicketKey = (ticket: LinkedTicket): string =>
  ticket.prefix ? `${ticket.prefix}-${ticket.number}` : ticket.id;
