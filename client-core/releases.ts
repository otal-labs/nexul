// What a release reads the same on the web and the phone (internal/tickets/releases.go).
export type ReleaseState = "planned" | "shipped";

// A release page lists at most this many tickets; the rest are counted, not shown.
export const RELEASE_TICKET_LIMIT = 100;
// The project's releases a list reads; a project with more shows its newest.
export const RELEASE_LIST_LIMIT = 100;

export const releaseStateLabel = (state: ReleaseState): string => (state === "shipped" ? "Shipped" : "Planned");

// A release's ticket by its project's prefix, "" while the project is not loaded; a ticket of a project the reader cannot
// read is never listed, so a missing prefix only means the list has not arrived.
export const releaseTicketKey = (entry: { project_id: string; number: number }, projects: { id: string; prefix: string }[] | undefined): string => {
  const prefix = projects?.find((p) => p.id === entry.project_id)?.prefix;
  return prefix ? `${prefix}-${entry.number}` : "";
};

// An open release's ticket list holds each ticket's title, column and developer, so a change to one it lists refetches it.
export const releaseListsTicket = (page: { items: { id: string }[] } | undefined, ticketId: string): boolean =>
  !!page?.items.some((entry) => entry.id === ticketId);
