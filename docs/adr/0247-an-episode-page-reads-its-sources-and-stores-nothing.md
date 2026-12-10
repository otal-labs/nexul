# An episode page reads its sources and stores nothing

An outage (`service_outages`) or an error-rate episode (`error_rate_episodes`) is already a record, and what happened
during it is already held elsewhere: the stack's deploys, its crash ticket and that ticket's thread, play runs on the
stack, error groups, a memory proposal drawn from the ticket, and notification sends. People read those one by one.

Decision: the episode page is a read over those records, not a new incident object. `deploy.Service.EpisodeTimeline`
is the one use-case behind `GET /api/stacks/{id}/episodes/{episode_id}` and `stack_get`'s `episode`, and the one a
retrospective should build on.

- **Window.** From the episode's start until an hour after it ended (until now while open). The suspect is the stack's
  newest deploy healthy by the start, as on crash tickets (ADR 0237). The crash ticket is the subject's linked ticket,
  unless it was filed after the window, which makes it a later episode's.
- **Access per source, not per page.** Stack lines need `stacks:read`, the ticket and its comments `tickets:read`, sends
  `destinations:read`, the lesson `memories:write` (as the proposal list asks), and a run whatever the stack's trail
  list asks. The header shows to whoever reads the stack or the ticket, since the ticket's body and recovery comment
  carry the same facts. Someone who may open none gets not found. A send never names its destination or address.
- **Bounded.** One statement per source per page, each keyset-paged by (time, id) and cut at 51 rows, merged in Go to
  50 lines with a cursor. Statements do not grow with the episode, and each list's plan is pinned to its index in a
  test; error groups force `idx_error_groups_stack_seen`, since this database keeps no fresh statistics.
- **Runs are filtered after paging.** Run visibility turns on the play's rules, which no project set expresses, so a
  page can come back short. A stack's runs in one episode's window are few.
- **Live.** The page refetches on the outage and error-rate frames that name its episode, and on a deploy frame for its
  stack only while open and only when that deploy is new to it or changed status.
- **MCP.** `stack_get` takes `episode` (`id`, `before`), and its open outage and episode carry their `id`. Most of the
  added schema text was paid for by trimming `stack_get`'s own descriptions; `advertisedBudget` rises by the remaining
  87 characters, to 216,682.

Left out, and why: acknowledging an episode (who, and a 30-minute silence on repeats) is the doc's first version too,
but no record carries an acknowledgement, so it needs a new table and a change to how crash notices and notifications
repeat; it is its own change. A machine's disk alert and a stack check's failing stretch live on their machine's or
check's row only while open, with nothing left once they close, so they are not episodes here yet.

Rejected: an `incidents` table copying the timeline, which goes stale and has to re-check access on every copied line.
