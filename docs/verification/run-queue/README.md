# Run queue and its starts

A TLA+ model of the play run queue (`internal/plays/queue_dispatch.go`) and of the starts that land a run on a
computer (`launch` and `resume` in `internal/plays/run_launch.go`, the room count in `internal/pairing/placement.go`).
Each SQLite transaction is one atomic step. Each read that the Go code acts on later is a separate step.

## What is modelled

- The one dispatcher goroutine, step by step: it reads a due item, checks whether the ticket is busy, checks the
  one-at-a-time lock, checks the auto play again, claims the item (`queued -> dispatching` with a new trail id), takes
  the starter lock, counts the computer's room, runs `refuseIfActive`, inserts the trail and marks the item `started`.
  When the computer is full or the ticket is busy, the item goes back to `queued`.
- Two queued items from one run-as-person auto play with a one-at-a-time lock, on tickets T1 and T2.
- Two people pressing Run (RoomPreferred). A presses on T1, the queued run's own ticket. B presses on T3, on A's
  computer, which is shared with B.
- A Continue of an ended earlier run on T1 (`mayContinue`, then the save that sets the trail running again).
- Cancels, runs ending, the auto play's person changing from A to B, and `HandleAutoPlayPersonChanged`: one list of
  the queued items, then one `RepointQueueItem` per item.
- One server crash at any point. The crash loses the in-memory locks and the in-flight starts, and the outbox delivers
  the person change again. `RecoverDispatchingPlayQueue` runs at boot.
- One computer with room for one run. Each item can be dispatched at most twice.

`Fixed = FALSE` models the code before the fixes. `Fixed = TRUE` models the code after them.

## Rules

| Rule | Before the fix | After |
|---|---|---|
| `OneRunPerTicket`: one run at a time on a ticket | broken | holds |
| `QueuedRunWaitsForRoom`: a queued run never lands on a full computer | broken | holds |
| `RunsAsItsPerson`: a started run runs as the person on its queue row | broken | holds |
| `PersonChangeDropsNoRun`: changing an auto play's person moves its waiting runs and skips none of them | broken | holds |
| `OneRunPerItem`: a queued item starts at most one run, crash included | holds | holds |
| `DecidedNeverRuns`: a cancelled or skipped run never starts | holds | holds |
| `StartedHasItsTrail`: a started item points at its own trail | holds | holds |
| `NoOrphanRun`: no run is left behind an item that went back to waiting | holds | holds |
| `OneAtATime`: a one-at-a-time auto play never has two runs going | holds | holds |
| `NoStuckDispatching`: an item is dispatching only while the dispatcher starts it, or while the server is down | holds | holds |

On the model before the fixes, the rules that hold were checked in full: 7,137,344 distinct states, with the rules
that break left out of the config. After the fixes, every rule and the deadlock check hold: 5,033,627 distinct
states. `current/` holds the bug paths and their chart. `fixed/` holds the report.

## The bugs and their fixes

- **Two runs on one ticket.** `refuseIfActive` and the trail insert were separate steps. The starter lock covered the
  gap only for one person's starts. A press by someone else could fall into that gap, and a Continue took no lock at
  all. Fix: a lock per target, held from the busy check to the insert in `launch` and to the save in `resume`, which
  now checks again.
- **A queued run on a full computer.** Placement counted the room before the insert. Another person's start on a
  shared computer, or a Continue, could fill the computer in between. Fix: `CreateTrail` counts the computer's runs in
  the insert's own transaction for a queued run (`Trail.RoomFor`). A full computer refuses the run as
  `no_computer_ready` and the run waits for room.
- **A run started as the wrong person.** The claim `queued -> dispatching` compared only the status. A handler that
  moved the run to the new person between the dispatcher's read and its claim still let the run start as the old
  person. Fix: every queue move also requires the `person_id` that the mover read.
- **A run skipped on a person change.** The dispatcher skipped a run ("it runs as someone else now") when it reached the
  run before the person-changed handler moved it. Fix: the dispatcher moves the run itself, as the handler would.

`internal/plays/queue_races_test.go` replays each bug path against real SQLite, plus one race on a rule that holds
(a cancel during the check).

## Left out

- Runs on other computers, a person's order of several computers, spread placement, and needs, labels and computer
  rules. Placement is one room count on one computer.
- Sweeps, start-by windows, priorities and the order of items. The dispatcher may pick any queued item at any time,
  which is a superset of what it does.
- Switching off and deleting an auto play (the same compare-and-set as a cancel), automations' queued runs, and the
  failures after the trail exists (post message, doc lock).
- The observer, the run's own states past running, and the "already ran" check.
- Time and `not_before`. Retries happen whenever the dispatcher passes again.
- A second server process. The locks are in-process, as the starter lock already was.

## Rerun

```sh
# S is the statechart checker; plain TLC also checks the rules: java -cp tla2tools.jar tlc2.TLC -config current.cfg RunQueue.tla
S=statechart
$S RunQueue.tla --config current.cfg --view view.ts --out /tmp/run-queue-current
$S RunQueue.tla --config fixed.cfg --view view.ts --out /tmp/run-queue-fixed
```

Each run takes about two minutes with one TLC worker. The output folder must be new or empty.
