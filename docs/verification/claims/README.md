# A ticket's claim, its assignments and what starts on it

A TLA+ model of one ticket as agents reach it (ADRs 0132, 0260, 0281, 0298): the claim with its lease
(`internal/tickets/claims.go`), a play assigned by a token or by a mention that names it (`internal/plays/assign.go`,
`mention.go`), an auto play's queued run, and the dispatcher's start (`queue_dispatch.go`). `run-queue/` models the
start itself in detail (locks, the computer's room); this model takes that as one step and looks at who may be on the
ticket.

## What is modelled

- Two outside agents taking, losing and releasing the claim. A lapse ends the lease and keeps the holder as the
  stall mark.
- A run an auto play queued and a run a token assigned (`play_run` with `queue`, or a mention); neither was queued by
  a person at their own browser.
- A person pressing a play, a cancel, runs ending, a server restart (a row left dispatching goes back to queued).
- A person merging a stranger's ticket into this one, which makes its text a stranger's from then on (ADR 0265).

## Rules

| Rule | As it was | Now |
|---|---|---|
| `OneRun`: at most one run goes on the ticket | holds | holds |
| `CancelledStays`: a cancelled run never starts | holds | holds |
| `LapseFreesClaim`: a lease that is not renewed frees the ticket for another agent's claim | holds | holds |
| `NoRefusalBypass`: nothing a token or an auto play queued starts on a stranger's text | broken (4 steps) | holds |

With both fixes every rule in `fixed.cfg` holds: 1,902 distinct states.

## The bug and its fixes

- **A run queued before the stranger's text arrived.** The refusal was asked only when the run was queued. The run
  waits, a person merges a mailed ticket into its ticket, and the dispatcher starts it on text no member wrote.
  - `recheck`: the check at the front of the queue (`stillMatches`) asks again and skips the run, except an assignment
    a person made from their own browser session, marked on its row (`play_queue.own_device`, migration 0273). Test:
    `TestDispatch_ATicketThatBecameAStrangersSinceItsRunWasQueued_StartsOnlyAPersonsOwnAssignment`.
  - `inInsert`: that check runs before the start, which may wait on a computer for up to the dispatch timeout, and a
    merge in that window still started the run (4 steps without it, found in review with this model). The trail's
    insert now asks in its own transaction, with the predicate ready and prompts use. Test:
    `TestDispatch_AStrangersTicketMergedInWhileTheRunStarts_StartsOnlyAPersonsOwnAssignment`.

  `inInsert` alone holds the rule; `recheck` stays because it skips the run before a computer is picked for it.

## Found, decided rather than fixed

Two more rules are in the model and left out of the configs, because an ADR chose what breaks them:

- `LapseFreesAssign` (2 steps): after a lapse the ticket takes another agent's claim but still refuses an assignment
  until someone releases the stale claim. ADR 0281 says so in words ("live or lapsed").
- `NoRunOverClaim` (4 steps): a queued auto run starts on a ticket another agent holds a live claim on. Claims stop a
  second claim and an assignment; the dispatcher does not look at them (ADR 0260: runs never claim).

Both are in one ticket with the change each would take. Check them with `invariant=<rule>`.

## Left out

- Renewing a claim, and the claim id that tells two holders of one person apart.
- Who the run lands on, the caps and the loop breaker, sweeps, and pull request moments.
- Docs and stacks as targets.

## Rerun

```sh
docs/verification/check.sh claims
docs/verification/check.sh claims cfg=current
docs/verification/check.sh claims invariant=LapseFreesAssign
docs/verification/check.sh claims invariant=NoRunOverClaim
```
