import type { TicketClaim } from "@nexul/client-core/ticketClaim";
import { ticketDeveloper, ticketTester, type TicketPersonRef, TicketRole } from "@nexul/client-core/ticketPeople";
import type { TicketPriority } from "@nexul/client-core/ticketPriority";
import type { ReporterRef } from "@nexul/client-core/ticketReporter";
import { StatusKind } from "@nexul/client-core/boardStage";

export interface Ticket {
  id: string;
  project_id: string;
  type_id: string;
  title: string;
  body: string;
  // The board column id (a BoardStatus.id), not a fixed lifecycle value — matches what the web board groups on.
  status: string;
  position: number;
  // Per-project sequential number, combined with the project's prefix for a human-readable PREFIX-N id.
  number: number;
  // Member logins; empty when nobody holds the role. An id is empty for a login nobody has signed in with, and absent
  // from a server older than ids.
  developer: string;
  developer_id?: string;
  tester: string;
  tester_id?: string;
  created_at: string;
  updated_at: string;
  // One more with every write to the ticket itself; absent from an older server, and while a move waits for its answer.
  revision?: number | undefined;
  // The day it is due as YYYY-MM-DD; absent when it has none.
  due_on?: string;
  // Its category, a cycle when that has dates; "" or absent when it has none.
  category_id?: string;
  // The gateway serializes labels as null when a ticket has none.
  labels: string[] | null;
  // Absent from a server older than priorities; read it through ticketPriority, which takes that as none.
  priority?: TicketPriority;
  // Who filed it; absent from an older server, which reads as text from outside.
  reporter?: ReporterRef;
  // Absent while nobody holds it, and from a server older than claims.
  claim?: TicketClaim | undefined;
}

// Links use the human-readable PREFIX-NUMBER key, falling back to the raw id when the prefix isn't at hand.
export const ticketKey = (ticket: Ticket, prefix: string | undefined): string =>
  prefix ? `${prefix}-${ticket.number}` : ticket.id;

// A board card shows who acts next: the tester while the ticket sits in a testing-stage column, else the developer.
export const cardPerson = (ticket: Ticket, stage: StatusKind | undefined): TicketPersonRef & { role: TicketRole } =>
  stage === StatusKind.Testing
    ? { role: TicketRole.Tester, ...ticketTester(ticket) }
    : { role: TicketRole.Developer, ...ticketDeveloper(ticket) };
