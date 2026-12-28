// How a client follows a card put at a place by hand, and proves the order it ends up with, without reading the board
// again (ADR 0610).
export interface OrderChange {
  // Every other card of the column and category at from up to to, both included, moved down by by.
  from: number;
  to: number;
  by: number;
  check: number;
}

interface InCell {
  status: string;
  category_id?: string | undefined;
}

interface Card extends InCell {
  id: string;
  position: number;
  // Absent from an older server, and from a copy that shows a column the server hasn't answered yet.
  revision?: number | undefined;
  updated_at: string;
}

// What ticket.position_changed carries, and what the answer of the move does.
export interface TicketMove extends InCell {
  ticket_id: string;
  project_id: string;
  position: number;
  revision?: number | undefined;
  updated_at: string;
  // Absent from an older server, whose moves have to be read.
  order?: OrderChange | undefined;
}

const sameCell = (a: InCell, b: InCell) => a.status === b.status && (a.category_id ?? "") === (b.category_id ?? "");

// The 32-bit FNV-1a hash internal/tickets/order.go makes of the same cards.
export const orderCheck = (cell: Pick<Card, "id" | "position">[]): number => {
  const text = [...cell].sort((a, b) => (a.id < b.id ? -1 : 1)).map(({ id, position }) => `${id}:${position};`).join("");
  let hash = 0x811c9dc5;
  for (let i = 0; i < text.length; i += 1) hash = Math.imul(hash ^ text.charCodeAt(i), 0x01000193);
  return hash >>> 0;
};

// One copy of the moved card after the move, or undefined when the copy is not the one the move was made on.
export const movedCopy = <T extends Card>(held: T, move: TicketMove): T | undefined => {
  if (move.revision === undefined || held.revision === undefined || !sameCell(held, move)) return undefined;
  if (held.revision === move.revision) return held;
  if (held.revision !== move.revision - 1) return undefined;
  return { ...held, position: move.position, revision: move.revision, updated_at: move.updated_at };
};

// The project's cards after the move, or undefined when they have to be read: a change was missed or came out of order,
// two cards share a place, or the server is older than order.
export const moveTicketInList = <T extends Card>(list: T[], move: TicketMove): T[] | undefined => {
  const { order } = move;
  const held = list.find((card) => card.id === move.ticket_id);
  const moved = held && movedCopy(held, move);
  if (!order || !moved) return undefined;
  const makesRoom = (card: T) => moved !== held && sameCell(card, move) && card.position >= order.from && card.position <= order.to;
  const after = list.map((card) => {
    if (card === held) return moved;
    return order.by > 0 && makesRoom(card) ? { ...card, position: card.position + order.by } : card;
  });
  return orderCheck(after.filter((card) => sameCell(card, move))) === order.check ? after : undefined;
};

// Times are whole seconds, so two writes of one second are told apart by their revision.
export const isOlderCopy = (incoming: Pick<Card, "revision" | "updated_at">, held: Pick<Card, "revision" | "updated_at">): boolean => {
  const { revision } = incoming;
  if (revision !== undefined && held.revision !== undefined && revision !== held.revision) return revision < held.revision;
  return Date.parse(incoming.updated_at) < Date.parse(held.updated_at);
};

// Making room changes a card's position and not its revision, so a save's answer can bring the place from before it. The
// next write of a ticket that leaves it in its cell gave it no other place, unless it was a move, whose own frame says so;
// a copy further ahead may have left the cell and come back, which puts it at the end.
export const keepPlace = <T extends Card>(incoming: T, held: Card): T =>
  incoming.revision !== undefined && held.revision !== undefined && incoming.revision <= held.revision + 1 && sameCell(incoming, held)
    ? { ...incoming, position: held.position }
    : incoming;

// A copy shown in a column or category the server hasn't answered yet has no place there, so no move is followed on it.
export const withShownFields = <T extends Card>(ticket: T, fields: Partial<T>): T => {
  const shown = { ...ticket, ...fields };
  return sameCell(shown, ticket) ? shown : { ...shown, revision: undefined };
};
