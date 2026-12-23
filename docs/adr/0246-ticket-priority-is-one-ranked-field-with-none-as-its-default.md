# Ticket priority is one ranked field, with none as its default

Tickets had a status and labels but no priority. An import turned a source's priority into a `priority:*` label that
nothing read, and an agent picking up work had no common order, so the urgent bug waited behind a cleanup.

Decision: a ticket has one priority, `urgent`, `high`, `normal` or `low`, or none, written as an empty string. It is
stored as a rank, 0 for none up to 4 for urgent (migration 0216, `tickets.priority`, default 0), so a list sorts by it
on an index; the API and the event payloads carry the name.

- **Four names and none, not a number.** People and agents read the names; a number invites a scale nobody agrees on.
  Normal is a level a person picks, not the default: a ticket nobody has ranked says so.
- **Nothing is converted** (ADR 0572 later did, once). Every existing ticket keeps none, and a `priority:*` or `high-priority` label stays a label,
  so no ticket looks different after the upgrade. A team that wants the field filters by the label and sets the field
  on all of them at once (`ticket_update` `ids`).
- **Who writes it.** Anyone with `tickets:write` on the ticket, through the rail, the card's menu, `PATCH
  /api/tickets/{id}/priority`, `priority` on `POST /api/tickets`, and `priority` on `ticket_create` and `ticket_update`.
  A Linear import maps its issue priority (1 urgent to 4 low) into the field instead of a label; a crash that comes
  back after its fix is filed as high beside its label, and an error group that regresses after a deploy raises its
  ticket to high when it reopens it, never lowering one a person set higher and publishing nothing of its own (the
  reopen's status move carries it). GitHub, Asana and Trello carry no priority the importers read.
- **A change is a field change and a `ticket.updated`.** It is in the ticket's history, and it publishes the ticket on
  `ticket.updated`, which the web, the phone app, automations and live push already follow, so no reader needed a new
  topic. A ticket synced to a GitHub issue queues its usual push, which sends nothing new.
- **Filtered and ordered in SQL.** `ticket_list`'s `priority` (a list, `""` for none) and `GET /api/tickets?priority=`
  keep those tickets and order them highest first, then oldest, as a due-date filter orders by date. Priority's order
  comes last: a query's relevance, `next_move`'s order and a due range's date order each win over it, and the filter
  then only narrows. `idx_tickets_project_priority` (project, rank descending, created, id) serves it, and a plan test
  holds the read to it on a database that was never analysed. A saved view gains `priorities`; a view saved before it
  reads back with none and keeps every ticket.
- **The board.** A card shows a mark beside its key for urgent and high only, in the status hues the board already uses
  for trouble and attention (`destructive`, `warning`), so most cards carry nothing new. The status marks beside it
  (a run, the proven shield, the thread) never get cut off: when a long key leaves no room, they move to a line of
  their own. The Filter menu has a Priority
  row and a view keeps it. A **Priority** toggle in the toolbar, kept per browser, lists each column highest priority
  first, then by position; while it is on, a drop moves a card between cells but never reorders one, since the order
  is priority's.
- **MCP text paid for.** The new parameters and words were paid for by cutting text the ticket tools said twice (a tool
  description repeating its own parameters), so `advertisedBudget` is unchanged.

Left for later, as the feature's doc says: an auto play's run priority following the ticket's, priority rules by type,
a default per project, and a priority filter in the command palette, which has no field filters yet. The phone app
shows no priority yet.
