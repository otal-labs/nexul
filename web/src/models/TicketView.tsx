import type { TicketPriority } from "@nexul/client-core/ticketPriority";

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
