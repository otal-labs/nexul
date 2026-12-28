import { ticketDeveloper, type TicketPeople } from "@nexul/client-core/ticketPeople";
import { ticketPriority, type TicketPriority } from "@nexul/client-core/ticketPriority";

// A saved view's filter as the server stores it (internal/tickets/views.go); category_id "" is uncategorized, null any.
export interface TicketViewFilter {
  category_id: string | null;
  status_ids: string[];
  labels: string[];
  type_id: string;
  developers: string[];
  unblocked: boolean;
  search: string;
  // "" keeps the tickets with no priority; a view saved before priority existed reads back with none.
  priorities: TicketPriority[];
}

export interface TicketView {
  id: string;
  project_id: string;
  owner_id: string;
  owner_login: string;
  name: string;
  shared: boolean;
  filter: TicketViewFilter;
  mine: boolean;
  can_edit: boolean;
  created_at: string;
  updated_at: string;
}

export interface ViewTicket extends TicketPeople {
  id: string;
  title: string;
  number: number;
  category_id?: string;
  type_id: string;
  status: string;
  labels: string[] | null;
  priority?: TicketPriority;
}

// What a filter reads beyond the ticket itself: the tickets still waiting on a blocker and the running cycle's ids.
export interface ViewContext {
  blockedIds: ReadonlySet<string>;
  currentCycleIds: ReadonlySet<string>;
}

// The UTC day, the one the server reads a cycle by, so the board and ticket_list agree on which cycle is current.
export const utcToday = (now = new Date()): string => now.toISOString().slice(0, 10);

export const isCurrentCycle = (category: { starts_on: string; ends_on: string }, today = utcToday()): boolean =>
  !!category.starts_on && category.starts_on <= today && today <= category.ends_on;

const matchesCategory = (ticket: ViewTicket, categoryId: string | null, currentCycleIds: ReadonlySet<string>) => {
  if (categoryId === null) return true;
  if (categoryId === "current") return currentCycleIds.has(ticket.category_id ?? "");
  return (ticket.category_id ?? "") === categoryId;
};

type Known = { id: string }[] | undefined;

// What a view filters by that was deleted since, so that no ticket can match it; undefined for nothing, or until the lists are here.
export const deletedFilter = (filter: TicketViewFilter, has: { categories: Known; types: Known; columns: Known }): "category" | "type" | "column" | undefined => {
  const gone = (known: Known, ids: string[]) => !!known && ids.length > 0 && !known.some((item) => ids.includes(item.id));
  if (filter.category_id !== "current" && gone(has.categories, filter.category_id ? [filter.category_id] : [])) return "category";
  if (gone(has.types, filter.type_id ? [filter.type_id] : [])) return "type";
  return gone(has.columns, filter.status_ids) ? "column" : undefined;
};

// Matches the title, or the number typed bare or as the full key ("12", "WEB-12").
const matchesSearch = (ticket: ViewTicket, query: string) =>
  query === "" || ticket.title.toLowerCase().includes(query) || query.replace(/^[a-z][a-z0-9]*-/, "") === String(ticket.number);

// The same filter the server runs for ?view_id= in SQL, over the tickets a board already holds.
export const viewMatcher = (filter: TicketViewFilter, { blockedIds, currentCycleIds }: ViewContext) => {
  const statuses = new Set(filter.status_ids);
  const labels = new Set(filter.labels);
  const developers = new Set(filter.developers);
  const priorities = filter.priorities ?? [];
  const query = filter.search.trim().toLowerCase();
  return (ticket: ViewTicket): boolean =>
    matchesCategory(ticket, filter.category_id, currentCycleIds) &&
    (!filter.type_id || ticket.type_id === filter.type_id) &&
    (statuses.size === 0 || statuses.has(ticket.status)) &&
    (labels.size === 0 || (ticket.labels ?? []).some((l) => labels.has(l))) &&
    (developers.size === 0 || developers.has(ticketDeveloper(ticket).key)) &&
    (!filter.unblocked || !blockedIds.has(ticket.id)) &&
    (priorities.length === 0 || priorities.includes(ticketPriority(ticket))) &&
    matchesSearch(ticket, query);
};
