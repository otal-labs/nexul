// A board's open tickets (ADR 0611) sit under its list's own key with this added, so what finds the list finds them too.
const OPEN = "open";

export const openTicketsKey = (listKey: readonly unknown[]): unknown[] => [...listKey, OPEN];

export const isOpenTicketsKey = (queryKey: readonly unknown[]): boolean => queryKey[2] === OPEN;

interface InColumn {
  id: string;
  status: string;
}

interface Column {
  id: string;
  kind: string;
}

// Whether a ticket is in a done column; undefined while the columns aren't here.
export const isDone = (ticket: InColumn, columns: readonly Column[] | undefined): boolean | undefined =>
  columns && columns.find((column) => column.id === ticket.status)?.kind === "done";

// A card that went to a done column is on screen there, and a read of the open tickets would take it away.
export const keepDoneOnScreen = <T extends InColumn>(read: T[], shown: T[] | undefined, columns: readonly Column[] | undefined): T[] => {
  const ids = new Set(read.map((ticket) => ticket.id));
  return [...read, ...(shown ?? []).filter((ticket) => !ids.has(ticket.id) && isDone(ticket, columns))];
};
