# A claim is a lease on the ticket, and it lapses on its own

Builds on ADR 0241 and ADR 0246.

Agents working through a queue had nothing to stop two of them picking the same ticket, a run that died kept looking
busy, and a run that went quiet failed with the same notice as one that hit an error. The feature doc asked for a
claim with a lease, a `next` read and a stall alert; project, play and state limits, retries and a watchdog page wait.

Decision: a claim is three columns on the ticket, a lease its holder renews, and a lapse that a timer loop records once.

- **On the ticket, not a row or a run.** A ticket has at most one claim: `claim_id`, `claimed_by` (a login, as ticket
  people are stored) and `claimed_until`. A run cannot carry it, because the agents that need it are often outside
  Nexul's plays, and a row of its own would only ever hold one live entry per ticket.
- **A lease, not a lock.** `ticket_update`'s `claim_minutes` (1 to 1440; HTTP `PUT /api/tickets/{id}/claim`, 30 by
  default) takes the ticket for the caller. Another live claim refuses it with the holder and the time it ends, a
  conflict the agent recovers from by asking for the next ticket. The holder renews by claiming again with the
  `claim_id` the claim returned; that id, not the person, is what tells two holders apart, because the agents of one
  person all act as that person. The id is a secret of the holder's: the server mints it, only the claim call's own
  response carries it (`ticket_update`'s result, the `PUT` body), no ticket read, event or live frame does, and a
  renewal needs both the id the ticket's claim holds and that claim's holder. An id that is not the ticket's claim is
  refused, never adopted. The check and the write are one conditional statement, so two racing claims never
  both land. A claim needs `tickets:write`; so does a release, by anyone who has it, so a person can free a ticket a
  stopped agent kept (`claim_minutes: 0`, HTTP `DELETE`, or **Release claim** on the ticket's rail). Claims write no
  history: renewals would bury the changes people read.
- **It lapses by itself.** `RunClaimExpiry` sleeps until the earliest `claimed_until` and wakes early on a commit to
  `tickets`, which may have taken or renewed one; it never polls. A pass lapses every due claim in one transaction of a
  fixed number of statements and publishes `ticket.claim_expired` once per claim, since the lapse clears
  `claimed_until` and a later pass finds nothing. A lapse changes nothing else on the ticket and publishes no other
  topic, so no auto play starts or restarts from it. The next-deadline read, made on every ticket commit, walks a
  partial index of live claims only.
- **A lapsed claim keeps its holder.** That is the stall: the ticket sits in its holder's **Needs you** lane (reason
  `claim_lapsed`) until someone releases or retakes it, and a live claim puts it in **Working** (`claimed`), each
  below every run and pull request reason. The lanes stay the one read of what is stuck (ADR 0241). The board marks a
  live claim with a lock and a lapsed one with an open lock in the warning hue.
- **Ready is a filter, not a tool.** `ticket_list`'s `ready` (HTTP `?ready=true`) keeps open tickets with no blocker the
  caller can read, no live claim and no play run going on them (runs never claim), highest priority then oldest unless
  another filter orders the list, in SQL like every ticket list. It skips, rather than marks, only tickets positively
  known to be filed from text nobody on the team wrote: a mailed ticket (ADR 0243), a filing by Nexul itself (an
  automation reporter with no automation behind it), and a stack crash's or an error group's ticket by their link rows.
  It never skips "not known to be a person": every ticket filed before migration 0006 recorded reporters reads as a
  person with no login, and those are ready like any other. An old crash ticket that carries no mark is offered, the
  smaller harm than an empty queue. A person can still claim a skipped one by key. Its first item is the next ticket to claim; labels and columns narrow it through `view_id` and
  `status_id`.
- **A stall says so.** A run its silence window failed publishes `play.run_finished` with `stalled: true`, and its
  starter's notice reads "stalled" instead of "failed". This rewords a notice that already went out, so nothing new is
  sent and no switch is needed. The resumed rewording looks for both titles, as `play.run_resumed` cannot tell them
  apart. The run's thread already carried the note.
- **Surfaces.** Topics `ticket.claimed` (each claim and renewal), `ticket.claim_released` and `ticket.claim_expired`,
  each with the ticket and the claim, reach the browser as ticket frames and automations by the ticket's project. The
  MCP text grew by nothing: the new fields were paid for by cutting repeated words from the ticket tools' parameters.

Rejected: renewing a lease on a run's activity, which would tie the tickets domain to plays and leave every agent
outside a play without one; claims keyed by person, which leaves two agents of one owner both holding the ticket; and
limits, retries and a watchdog page, which the doc leaves for later.

A run that goes quiet right after its question was answered stalls after 2 minutes, not 15: an answered agent
carries on within seconds, and on its first real run a provider's own "stop here" answer left the turn open and
silent, holding its computer's slot for the whole window. The first sign of life gives it the usual window back.

A run whose starter has a call waiting on their approval (ADR 0236) does not stall while it waits: `approval.requested`
for the starter holds every live run of theirs open for the 30 minutes an approval stays open plus the usual window,
and the last `approval.decided` gives the usual window back. The event names a token, not a run, so all the starter's
runs are held; an unrelated approval only delays a stall, never fails a run, and an expiry publishes nothing, which is
why the hold is bounded.

Amended 2026-12-24: a live claim keeps an auto play that waits for tickets to enter progress off the ticket, both when it
enters and when a waiting run reaches the front of the queue; the thread's skipped line names the holder. An agent that
claimed a ticket and moved it to In progress used to start a second run of its own work. The mover is not what decides: agents
also move tickets there to hand them to the play, and those moves carry no claim. Only progress is held, since entering review
or testing hands the ticket on while its builder may still hold the claim.

Decided 2026-12-10.
