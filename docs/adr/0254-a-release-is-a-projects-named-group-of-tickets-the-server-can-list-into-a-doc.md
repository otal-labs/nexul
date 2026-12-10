# A release is a project's named group of tickets, which the server can list into a doc

A team that merges many small pull requests a day cuts a version by reading the closed tickets and merged pull requests
by hand. Tickets already link their pull requests and know whether those merged, and docs already hold edited,
versioned text, but nothing grouped tickets into a release.

Decision: a release is a row a project owns (`releases`: name, an optional day, a state of planned or shipped, an
archived flag, and the id of the doc its tickets were listed into). Tickets join through `release_tickets`, keyed by
the ticket, so a ticket is in at most one release. It lives in the tickets domain, beside saved views, because it is a
way of grouping tickets and its rules are ticket rules. This is part of the feature: the play that drafts the notes
themselves, its button, and deleting a release are not built yet.

- **Who.** Reading a release needs `tickets:read` in its project; creating, changing, shipping, archiving it, adding a
  ticket, and listing it into a doc need `tickets:write` there. Adding a ticket also needs `tickets:write` on the
  ticket; taking one out needs only that, so a ticket's writers are never stuck in a release hidden from them, whose
  rail reads as no release. No new permission: a release is only as private as its project's tickets.
- **Across projects, one workspace.** A team often ships several projects together, so a ticket of any project in the
  release's workspace may join. The release's ticket list is the ordinary paged ticket list (`TicketFilter.ReleaseID`),
  filtered by the reader's projects in SQL, so a reader who cannot open one of those projects sees their own subset and
  a total that counts only it. `ticket_list` takes the same `release_id`. A ticket moved to another workspace leaves
  its release in the move's own transaction.
- **A join table, not a column.** A `release_id` column would have widened every ticket query and every ticket payload,
  naming a release to readers of tickets whose release they cannot read. The table deletes with the ticket and with the
  release's project.
- **A list, not notes.** "List in a doc" has the server write a new doc in the release's project, as the caller and
  through the docs use-case (`docs:write`): each ticket as a link to it with its pull requests that merged or are still
  open, for a person to write the notes from. It spends no agent turns, and nothing is published, posted or sent. The
  doc is created first with no ticket in it, then every member of the workspace who can read that doc (folder rules
  included) is checked, and only the tickets whose projects all of them may open are listed; the rest are counted in the
  doc's first line and in the response. A workspace past the runbooks' check limit lists nothing, failing closed as
  runbooks do (ADR 0230). A second list is refused while the doc exists (archived counts, read whoever asks), so a
  person's edits are never overwritten; deleting the doc allows a fresh one.
- **Shipping is a person's act.** Setting the state to shipped publishes `release.shipped` once, beside
  `release.updated`; every other change, a ticket joining or leaving included (with its `ticket_id`), publishes
  `release.updated`. The live frame reaches whoever may read the project's tickets, and one naming a ticket only those
  who may also open it.
- **The way out.** Archive and restore; an archived release takes no new tickets and keeps the ones it has.
- **Agents.** `project_get` returns a project's newest live releases, `release_update` creates one when given no id (as
  `role_update` does) and changes, ships, archives or lists one otherwise (`draft_notes`), and `ticket_update` and
  `ticket_list` take `release_id`. One new tool, because a `tickets:write` holder changes releases where
  `project_update` needs `projects:write`. The MCP text budget rises by 1,740 characters for it, to 218,732.

Rejected: a release as a saved filter (membership would change as tickets change, and a list needs a fixed set), notes
as a field on the release (a second editor beside docs), listing what the drafter can open (the doc would show those
titles to its other readers), tickets in several releases for backports, an auto draft when the last ticket closes, and
publishing anything outside the doc; each can follow on this model.

Decided 2026-12-10.
