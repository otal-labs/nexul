// The ticket at the other end of a found-in, blocked-by, parent or merge link; done reads its column's stage, never the
// name, and finished means a pull request of it merged.
export interface LinkedTicket {
  id: string;
  project_id: string;
  prefix: string;
  number: number;
  title: string;
  status: string;
  done: boolean;
  finished: boolean;
  // Merged into another ticket, so its own links stay as they are until it is un-merged.
  merged?: boolean;
}

// How many of a parent's sub-tickets sit in a done-stage column, out of all it has.
export interface SubProgress {
  done: number;
  total: number;
}

// Parent ticket id to its sub-tickets' progress; a ticket without any is absent.
export type SubProgressByTicket = Record<string, SubProgress>;

export const linkedTicketKey = (ticket: LinkedTicket): string => (ticket.prefix ? `${ticket.prefix}-${ticket.number}` : ticket.id);

export type LinkedTicketState = "done" | "merged" | "waiting" | "open";

// A blocker the ticket still waits on reads as waiting instead of plainly open; each surface draws the state its own way.
export const linkedTicketState = (ticket: LinkedTicket, waiting = false): { state: LinkedTicketState; label: string } => {
  if (ticket.done) return { state: "done", label: "Done" };
  if (ticket.finished) return { state: "merged", label: "Merged" };
  if (waiting) return { state: "waiting", label: "Not done yet" };
  return { state: "open", label: "Not done" };
};

export const subProgressLabel = ({ done, total }: SubProgress): string => `${done} of ${total} sub-tickets done`;
