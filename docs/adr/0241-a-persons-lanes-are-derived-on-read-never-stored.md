# A person's lanes are derived on read, never stored

Builds on ADR 0215, ADR 0218 and ADR 0223.

With several plays running, a person could not tell what waited on them: a question sat on a play's trail, a requested
change on a pull request's review record, a red check in its mirrored runs, and a ticket in testing on the board. Each
record already said whose move it was; nothing read them together.

Decision: a ticket stands in at most one of four lanes for one person, **Needs you**, **Working**, **In review** and
**Ready to merge**, computed by one SQL expression over the records that already hold the work's state. No table, no
column, no event of its own.

- **Whose tickets.** A person's open tickets (stage not done) whose next move is theirs as ADR 0215 reads it (the
  tester's while testing, else the developer's), plus any ticket carrying a run they started (the asker). The two people
  of a ticket never share a lane: a ticket in testing is its tester's, not its developer's.
- **The reason, first that holds.** A run waiting on this person's answer is Needs you; every waiting run has a
  starter, an auto run its run-as person. Any other run going or waiting on its own starter is Working, so a person's lane never asks them to answer someone else's question, and a ticket an agent is
  fixing is not also Needs you. Then: yours to test, a requested change, a failing check (Needs you); a check still
  running (Working); every open linked pull request approved with at least one passing check and nothing failing or
  running (Ready to merge); an open
  pull request waiting on review, or a review column with none (In review). A ticket in none of these (backlog, in
  progress with nothing in motion, a merged pull request) is in no lane and stays in **Your tickets**.
- **Checks as the review record adds them up.** A failing check is any completed run on the newest commit whose
  conclusion is not success, neutral or skipped, pending any run not completed, as `codereview.checkState` reads them.
- **Approval and a passing check.** Ready to merge needs each open pull request approved on GitHub and at least one of
  its checks concluded success. Checks that all ended skipped or neutral, or none at all, read as "no checks" on the
  ticket's Evidence block (ADR 0225), so such a pull request stays In review rather than say "to merge" one click away
  from "no checks ran". A closed pull request counts for nothing either way. The ticket's proven mark is not read: its
  staleness is decided in Go against each pull request's head, and folding it in would duplicate that rule in SQL.
- **One read, bounded.** `tickets.Service.PageLane` pages one lane through the same paged, access-filtered query as
  every ticket list (`TicketFilter.Lane`), with no count of its own, then reads the page's reasons in one statement and
  every lane's count, the page's total among them, in one more: 11 statements however many tickets or runs there are
  (`TestStatements_LaneCostsTheSameAtAnyLength`). The browser's inbox section and board filter each make one request.
- **Two adapters.** `GET /api/tickets/lanes` (a project's or a workspace's) and `ticket_list`'s `lane` (with
  `next_move`, default the caller) call it; each MCP row gains `why`, naming whose answer or move it is when
  `next_move` is someone else. The tool's description dropped the result fields
  it repeated and `next_move` the order its results show, so `advertisedBudget` stays where it was.
- **Live without a new event.** A lane moves when a run's state, a ticket's column or people, a linked pull request's
  checks, link or review move. The first three already reached the browser; a review moving now announces each linked
  ticket as `ticket.evidence_changed` with cause `review`, the frame checks already used. The browser refetches only the
  lanes of the frame's project and its workspace, a deletion's included, since a deleted ticket can sit past the rows
  shown and still change the count. A question's row opens the ticket's Thread tab, where the run asks it.
- **Nothing to mute.** Leaving a lane means acting on the work. A snoozed or muted item would be state to store and to
  explain; left for later.

Rejected: storing a lane per ticket and person, which every run, check and review would have to keep current and
which goes stale the moment access or a column's stage changes; filtering the board's loaded tickets in the browser,
which cannot see runs started by the person on tickets they do not build, and ignores pull request state; and a new
`lanes_*` tool, which would cost every session text for a filter on a list that exists.

Decided 2026-12-10.
