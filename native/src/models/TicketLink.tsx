// The ticket at the other end of a parent link; done reads its column's stage, never the name.
export interface LinkedTicket {
  id: string;
  project_id: string;
  prefix: string;
  number: number;
  title: string;
  status: string;
  done: boolean;
  finished: boolean;
}

// The part of GET /api/tickets/{id}/ticket-links the phone shows: one level deep, in one project.
export interface TicketLinkSet {
  parent: LinkedTicket | null;
  children: LinkedTicket[];
}

// Parent ticket id to how many of its sub-tickets sit in a done-stage column; a ticket without any is absent.
export type SubProgressByTicket = Record<string, SubProgress>;

export interface SubProgress {
  done: number;
  total: number;
}

export const linkedTicketKey = (ticket: LinkedTicket): string => (ticket.prefix ? `${ticket.prefix}-${ticket.number}` : ticket.id);

export const subProgressLabel = ({ done, total }: SubProgress): string => `${done} of ${total} sub-tickets done`;
