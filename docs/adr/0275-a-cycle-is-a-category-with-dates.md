# A cycle is a category with dates

Teams already use categories as sprints: the board lays each one out as a swimlane with a done count, `ticket_list`
filters by it, and saved views keep it. What a sprint lacked was a start, an end and a way to see it finishing.

Decision: a cycle is a category whose `starts_on` and `ends_on` (YYYY-MM-DD) are both set; both empty is a plain
category. Two columns on `categories`, set with the name and color in one write and one `category.updated` by
`workspace.Service.CreateCategory` and `UpdateCategory`, which the HTTP routes and `project_update`'s categories call, so a
refused name, color or day saves none of them. This is the first version: no burn-down, no roll-over, no
cycle report on the digest.

- **Why not a second kind of release.** A release (ADR 0254) is the set of tickets that ship together, from any project
  in a workspace, read through its own table and tool. A cycle is a span of time on one project's board, and a ticket
  is already in one category at a time. Building it on releases would have copied the board grouping, the filter, the
  saved-view field, the move between lanes and the permissions that categories already have; building it on categories
  copies nothing. A ticket is in one release and one cycle with no new rule. The cost: a project that uses categories
  for areas cannot also use them for cycles. A cycle of its own can follow if that bites.
- **At most one current.** A project's cycles may not overlap (`ErrConflict`, naming the other cycle), checked inside
  the write that sets the days, so two saves at once cannot both land; the current one, whose days hold today, is one
  or none. Today is the UTC day on the server, in SQL (`date('now')`) and on the
  board, so `ticket_list` and the board agree on which cycle is current.
- **Current as a filter.** `category_id: "current"` on `ticket_list`, `GET /api/tickets` and a saved view keeps the
  tickets of each project's current cycle, filtered in SQL through `idx_categories_cycle`. A saved view holding it
  moves on to the next cycle by itself. It combines with `ready`, so an agent asks for the next ticket of this cycle in
  one call.
- **Progress.** Done tickets against all of them, by stage, not by size. `GET /api/projects/{id}/ticket-counts` gains
  `done_tickets_by_category` from the same grouped read it already made, refreshed live by the ticket frames that
  already refresh it. `project_get` returns each category's days, whether it is current, and a cycle's `done` and
  `total`, reading the counts only when the project has a cycle. The board keeps computing its lane's done count from
  the cards it holds.
- **Who.** Setting or clearing the days is a project settings change (`projects:write`), as renaming a category is;
  reading them is reading the category. No new permission or event: `category.updated` carries the days.
- **Nothing moves by itself.** A cycle that ended keeps its open tickets; a person drags them into the next. No job runs
  on a schedule. Clearing both days is the way back out, and the category and its tickets stay.
- **Agents.** No new tool: `project_update` takes `starts_on` and `ends_on` on a category it creates or updates,
  `project_get` reads them, `ticket_list` takes `current`. The new text was cut from 393 to 305 characters,
  and the MCP text budget rises by 234 for it, to 219,342, since the tool list already sat 72 under the old cap.

Rejected: a cycles table with its own membership (a second grouping beside categories), tickets in two cycles at once,
roll-over on a timer, and progress by size (tickets carry no size).

Decided 2026-12-10.
