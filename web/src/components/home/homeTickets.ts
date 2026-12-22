import { StatusKind } from "@nexul/client-core/boardStage";
import { namesAccount } from "@nexul/client-core/ticketPeople";

import { resolveStatus } from "@/hooks/StatusHooks";
import type { BoardStatus } from "@/models/Status";
import { cardPerson, type Ticket, type TicketRow } from "@/models/Ticket";

// Work in motion first: what is being built, then reviewed, then tested, then what waits in the backlog.
const STAGE_ORDER: StatusKind[] = [StatusKind.Progress, StatusKind.Review, StatusKind.Testing, StatusKind.Backlog];

export interface TicketOnYou {
  ticket: TicketRow;
  status: Pick<BoardStatus, "name" | "kind" | "icon"> | undefined;
}

export const withStatuses = (rows: TicketRow[], statuses: BoardStatus[] | undefined): TicketOnYou[] =>
  rows.map((ticket) => ({ ticket, status: resolveStatus(statuses, ticket.status) }));

// Whether the ticket is open and its next move the account's, by the board card's rule (the tester while testing, else the developer);
// the server's waiting_on filter (internal/platform/storage/tickets_repo.go) keeps the same tickets.
export const isOnYou = (ticket: Ticket, statuses: BoardStatus[] | undefined, account: { id: string; login: string }): boolean => {
  const kind = resolveStatus(statuses, ticket.status)?.kind;
  return kind !== StatusKind.Done && namesAccount(cardPerson(ticket, kind), account);
};

// The order the server sends the tickets on the account in, newest first within a stage.
export const byStage = (statuses: BoardStatus[] | undefined) => (a: TicketRow, b: TicketRow) =>
  stageRank(resolveStatus(statuses, a.status)?.kind) - stageRank(resolveStatus(statuses, b.status)?.kind) || b.updated_at.localeCompare(a.updated_at);

const stageRank = (kind: StatusKind | undefined) => {
  const rank = kind ? STAGE_ORDER.indexOf(kind) : -1;
  return rank === -1 ? STAGE_ORDER.length : rank;
};
