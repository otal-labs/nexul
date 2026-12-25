# An episode page reads its sources, and a person acknowledges it

An outage (`service_outages`) or an error-rate episode (`error_rate_episodes`) is already a record, and what happened
during it is already held elsewhere: the stack's deploys, its crash ticket and that ticket's thread, play runs on the
stack, error groups, a memory proposal drawn from the ticket, and notification sends. People read those one by one,
and nobody could say "I'm on it".

ADR 0601 adds a third record, a container that runs unhealthy (`degraded_episodes`), read the same way and never acknowledged.

Decision: the episode page is a read over those records, not a new incident object. `deploy.Service.EpisodeTimeline`
is the one use-case behind `GET /api/stacks/{id}/episodes/{episode_id}` and `stack_get`'s `episode`, and the one a
retrospective should build on. The only thing stored is an acknowledgement, on the episode's own row.

## The read

- **Window.** From the episode's start until an hour after it ended (until now while open). The suspect is the stack's
  newest deploy healthy by the start, as on crash tickets (ADR 0237). The crash ticket is the subject's linked ticket,
  unless it was filed after the window, which makes it a later episode's.
- **Access per source, not per page.** Stack lines need `stacks:read`, and its deploys, the
  suspect included, `deploys:read` too: without it the page says they are hidden (`deploys_hidden`), whether or not there
  were any, and so do the stack's stats, its errors, the catalog and a retrospective. The ticket and its comments need `tickets:read`
  in the project the ticket is in now, which may not be the stack's once it was moved. Sends need `destinations:read`.
  The lesson needs `memories:write` in the proposal's project, as the proposal list asks, and a person in the web app,
  since no agent reads a proposal until a person accepts it (ADR 0238). A run takes whatever the stack's trail list
  asks. The header shows to whoever reads the stack or the ticket, since the ticket's body and recovery comment carry
  the same facts. Someone who may open none gets not found. A send never names its destination or address.
- **Bounded.** One statement per source per page, each keyset-paged by (time, id) and cut at 51 rows, merged in Go to
  50 lines with a cursor. Statements do not grow with the episode, and each list's plan is pinned to its index in a
  test; error groups force `idx_error_groups_stack_seen`, since this database keeps no fresh statistics.
- **Runs are filtered after paging.** Run visibility turns on the play's rules, which no project set expresses, so a
  page can come back short, even empty with a cursor. When the page ends on a run the caller can't read, the cursor
  holds only its second, so its id never reaches them, at the cost of any other line in that same second.
- **Live.** The page refetches on the outage, error-rate and acknowledgement frames that name its episode. A deploy
  frame for its stack refetches it only while open, and only when a listed deploy changed status or the deploy started
  during the episode and is not listed yet. `deploy.updated` gains `created_at` for that.

## Acknowledging

- **What it is.** Who and when, on the episode's row (migration 0227). It holds for 30 minutes, the doc's number, or
  until the episode ends. A second press while it holds changes nothing. Withdrawing is the way back. An episode that
  recovers and opens again is a new row, so the old acknowledgement does not carry over. Only an open episode takes
  one, and it needs `stacks:write` on the stack, checked in the use-case.
- **A person's act.** It takes a browser session: never a personal access token, an agent's sign-in, a run's token,
  an automation or a view-as. An agent that acknowledged would hide an outage from the people it pages. That is the
  rule approval decisions (ADR 0236) and memory accepts (ADR 0238) follow. `stack_get` shows who acknowledged and until
  when, and no MCP tool sets it.
- **What it silences, per source.** Only what repeats while the episode is open, at the one place that decides to
  send it:
  - Watcher notifications, destination sends (ADR 0227), crash notices in a channel and crash tickets fire once when the
    episode opens and once when it recovers. A container crashing again inside one outage adds to the outage and
    announces nothing. Nothing to silence.
  - Missed-item mail (ADR 0224) repeats an unread notice by email 15 minutes later. That is the one repeat. Its query
    marks a stack's `service.container_stopped` notice (matched to the outage by the service its title leads with) or
    `stack.error_rate_crossed` notice whose open episode holds a live acknowledgement. The mail stops before it and the
    existing loop wakes when the hold ends; acknowledging, withdrawing or the episode ending writes the episode's row,
    which wakes the loop too. No new loop. Once the hold ends, the notice is mailed if still unread.
    The hold is on the episode, so it holds that notice's mail for everyone who got it, not only the person who
    pressed. Each recipient's mail queue stops at it, so while it holds their later unread items wait with it, whatever
    their subject, up to 30 minutes past the acknowledgement. Accepted: the Inbox shows everything at once, and only the
    follow-up mail lags; cutting around the held notice would need a cursor per item.
  - A machine's disk alert and a stack check's failing stretch also fire once per stretch. They live on their machine's
    or check's row only while open, with nothing left once they close, so they have no page and no acknowledgement yet.
- **Events.** `stack.episode_acknowledged` and `stack.episode_unacknowledged`, written with the change and only when it
  changed something, reach whoever reads the stack; the episode's own page refetches on them.

## MCP

`stack_get` takes `episode` (`id`, `before`), and its open outage and episode carry their `id`. Most of the added schema
text was paid for by trimming `stack_get`'s own descriptions; `advertisedBudget` rises by the remaining 128 characters.

Rejected: an `incidents` table copying the timeline, which goes stale and has to re-check access on every copied line;
an acknowledgement table of its own, which would outlive the episode it belongs to; and silencing at each sender, which
would put the same check in four places for notices that never repeat.
