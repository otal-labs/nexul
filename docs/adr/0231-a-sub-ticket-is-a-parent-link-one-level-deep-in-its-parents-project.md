# A sub-ticket is a parent link, one level deep, in its parent's project

Real work has structure, an epic and its pieces, and Nexul held it only as blockers or as a "Subtask of" line an
import wrote into the body. Neither an agent nor the board could read it.

Decision: a parent is a third kind of ticket-to-ticket link, `parent`, in the `ticket_links` table beside `found_in` and
`blocked_by`, held by the sub-ticket and pointing at its parent. A unique partial index keeps one per ticket. The link
set a ticket page and `ticket_get` read gains `parent` and `children`, `ticket.link_created` and `ticket.link_deleted`
carry it with kind `parent`, and the HTTP gateway sets and clears it at `PUT` and `DELETE /api/tickets/{id}/parent`.

- **A link, not a column.** The link table already filters each end by what the reader may open (a link is data, never
  a grant, ADR 0023), already publishes its own events and live frames, and already deletes with either ticket. A
  `parent_id` column on tickets would have put the parent in every ticket payload, including to readers who cannot open
  it, and widened every ticket query.
- **One level, one project.** A parent is never a sub-ticket and a sub-ticket never a parent, so no cycle can form and
  no walk is needed; the use-case refuses a second level with a conflict that says so, and the insert itself refuses
  one inside the write (`INSERT … WHERE NOT EXISTS`), so two saves at one instant cannot make one either. Both ends sit in one project, so
  whoever can open one can open the other, and the board's counts need no access check of their own beyond the
  project. Several levels and cross-project parents wait until someone needs them.
- **Neither end moves the other.** A sub-ticket keeps its own column, people and blockers. Nothing here changes a
  status, so no parent or child is ever moved into a column that starts a run as a side effect, and a parent can close
  with open sub-tickets; its "2 of 5 done" is the signal.
- **The way out.** Detaching is the same `DELETE`, or an empty `parent_id` on `ticket_update`. Deleting a parent drops
  its children's links with it (the foreign key) and leaves them as top-level tickets. Moving a ticket to another
  project detaches it from its parent and its sub-tickets: tickets consumes `ticket.project_changed` and deletes the
  links that now cross projects, with their events and history. Until that runs, a crossing link shows neither end to a
  reader of one side and counts for nobody. Tickets have no archive, so there is none to decide.
- **Counts in one statement.** `GET /api/tickets/sub-progress` maps each parent the caller may read to its done and
  total sub-tickets, counted in SQL over the caller's projects and only where child and parent share a project, one
  query for the whole board, beside the board's blockers. It names the parent index with `INDEXED BY`, since nothing
  runs ANALYZE and the planner would otherwise scan every link of every kind. A guard in `server/cmd` fails when its statements grow with
  the number of parents. A live stage move refetches it only while some parent is on show, as it does the blockers.
- **Imports.** GitHub sub-issues (from `parent_issue_url`, same repository only), Linear sub-issues and Asana subtasks
  come in as sub-tickets instead of a body line: the sink makes the link once both ends are in, whichever comes second,
  as it does blockers. A sub-ticket filed before its parent waits in the import's report (`waiting_children`, saved
  with each record's progress), so a pause, a rate limit or a restart between the two ends still links them, and an
  entry left at the end names a parent that never came in. A GitHub sub-issue names its parent by number, so an
  issue this run has not listed is read once for its id. A deeper level, refused, leaves that ticket top-level with
  its line back to the source.
- **New sub-ticket.** The ticket page's **+** opens the ordinary New ticket dialog with the parent filled in, since
  splitting a ticket is the commonest way in; `POST /api/tickets` already takes `parent_id`.
- **Agents.** `parent_id` on `ticket_create`, `ticket_update` and `ticket_list`, and `parent` and `children` on
  `ticket_get`; no new tool. The MCP text budget rises by 368 characters for them.

Rejected: a status for a parent that follows its children (moving one card would move others, and one of those moves
could start a run), blocking a parent's close on open children (a signal beats a hard block), and carrying the parent on
the ticket payload (it would name a ticket some readers cannot open).

Decided 2026-12-10.
