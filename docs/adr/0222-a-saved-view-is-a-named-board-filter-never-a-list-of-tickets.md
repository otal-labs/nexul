# A saved view is a named board filter, never a list of tickets

A person rebuilds the same board filter every morning, and an agent repeats the same filter arguments to ask the same
question. Nothing kept either.

Decision: a saved view is a row in `ticket_views`: a project, an owner, a name, a shared flag and the board's filter as
JSON (`tickets.ViewFilter`: category, columns, labels, type, developers, Not blocked and the text filter). It holds no
tickets. The board applies a view's filter to the tickets it already loaded for the viewer, so a view's count costs no
request; `ticket_list` takes `view_id` (MCP) and `GET /api/tickets?view_id=` (HTTP) runs one through
`tickets.Service.PageTickets`, which folds the view into the same paged, access-filtered SQL every ticket list runs. A
view can therefore never show anyone a ticket they cannot open, and two people sharing a view may count it differently.

- **Per project.** The board is always one project's, and columns, categories and types are a project's own, so a view
  belongs to one project and goes when the project is deleted.
- **Private until shared.** A private view is its owner's alone and is not found by anyone else, even by id, including
  someone viewing as its owner (ADR 0160). Sharing shows it to everyone who can read the project.
- **Who may do what.** Saving a private view needs `tickets:read` in the project; sharing one needs `tickets:write`,
  since it appears on everyone's board. Its owner renames, shares, unshares, refilters or deletes it; once shared,
  `projects:write` can too, so a view outlives the person who made it.
- **The board's own filters.** The fields are the board's, matched in SQL as `useBoardFilters` matches them, so a view
  reads the same on the board and through `ticket_list`. The run toggles (Playing, Needs answer, Mine to test) follow
  live runs, not tickets, and are not saved.
- **Stale filters stay visible.** A view naming a column, category or type deleted since keeps it: the board shows it as
  a removable "Deleted column" chip and both the board and `ticket_list` match nothing on it, rather than dropping it
  silently and showing more than the view asked for.
- **Reading over MCP, writing in the browser.** `project_get` lists the views the caller sees and `ticket_list` runs
  one. Saving and changing views stays in the board: an agent states its filters in the call, and a writing field on
  `project_update` would need `projects:write` for something a reader may save. A view's count
  moves with the board's tickets.
- **A change sends `ticket_view.changed`** (amended; views first sent nothing, so another open tab kept a deleted or
  renamed one). It names the view, never its name or filter, and a private view's frame reaches its owner alone.

The cost: one table, one statement per `ticket_list` call with a view, and about 180 characters of tool text, paid for
by dropping the filter list `ticket_list`'s description repeated from its parameters and a sentence `project_get`
repeated from its `id`, so `advertisedBudget` stays at 205,800.

Rejected: storing the matching ticket ids, which goes stale and would show a ticket to someone who lost access to it; a
text query language, left for later; workspace-wide views, which have no board to open on; and a `ticket_view_*` tool
family, which costs every session text for what an agent states in the call.

Decided 2026-12-10.
