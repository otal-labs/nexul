# A split goal's pieces run only for the person who agreed to each

ADR 0274 files a goal's pieces and starts nothing, because a run lands on someone's computer and spends their agent
tokens. One approval that queued them all would let a single press fan out into runs on machines whose owners never
pressed. People still want an approved plan to run in its blocked-by order without a press per piece.

Decision: approving a goal and agreeing to run a piece are two things. **The approval says what may run; an agreement says
who pays.** A run is queued only where both stand.

- **The approval** (`goal_runs`) names a ticket play and how many runs may go at once on the goal's pieces, 1 to 10. It
  takes `tickets:write` in the project and `plays:run` on the play.
- **An agreement** (`goal_run_pieces`) is one person's yes to one piece with one play, on their own computer. A piece with
  a developer takes only that person's; one with none takes the first given. It is spent on one run, so a failed run is
  not tried again until someone agrees again. The approver may agree in the same step, for themselves alone.
- **A standing yes** (`goal_run_opt_ins`) is a person's, per play: "always run this play on the sub-tickets I develop". No
  row, the default, is no. It names the play, so an approver cannot point it at another. It covers only pieces nothing has
  run on. No press stands behind such a run, so a computer switched off for auto plays does not take it.
- **All three take the person's own session** (`identity.OwnDevice`, ADR 0309), never a token, an agent or an automation.
- **Never a shared computer.** A computer shared under Run agents is its owner's to pay for, who agreed to nothing here, so
  placement passes it over for these runs.

How it runs:

- **The queue that exists** (ADR 0132, ADR 0281). A due piece becomes an assigned run of the person who agreed, so one agent
  per ticket, claims, the monthly cap, the loop breaker, computers' room and cancelling are what they already were.
- **What is due is one SQL statement**, read before each dispatcher pass: approved, unblocked, not done, agreed, nothing
  waiting or going. Nothing is remembered about what freed a piece, so a restart or a missed event loses nothing. The
  write reads it again in its transaction, so a yes taken back meanwhile queues nothing.
- **The limit is checked where runs start.** One dispatcher starts every queued run, so counting the runs going on the
  goal's pieces there holds it however many come free at once. A run started by hand counts, and is never refused.
- **A failed or stuck piece pauses what it blocks** by leaving it blocked: a blocker clears when its pull request merges or
  it is done, never because its run ended. The goal's read names the piece that holds the others up.
- **Everything is taken back**: the approval (cancelling what is queued under it), one yes, the standing yes, one queued
  run. A run going is its starter's to stop. A queued run is checked again at the front: approval, agreement, developer,
  blockers.
- **The goal's state is one read** for any number of pieces, on the ticket's Sub-tickets section and, for agents, on
  `trail_list` with `queue`.

Rejected: the approver choosing whose computer runs a piece, which is the thing the ticket forbids; making whoever agrees
the developer, a side effect nobody asked for; a standing yes to any play, which an approver could aim; and a runner of its
own beside the queue, which would need its own caps, room and cancel.

Left for later: replanning when a piece fails, goals across projects, and the phone, which shows none of this.

Decided 2026-12-22.
