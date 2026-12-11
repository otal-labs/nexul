# Durable automation steps

A TLA+ model of ADR 0291: a handler's steps are stored on the server against the event, and a later delivery of that
event hands them back so a finished step is not run again (`internal/automations/dialin.go`, `sdk/src/step.ts`,
`sdk/src/client.ts`).

## What is modelled

- One automation, one event, a handler of three steps: work, a sleep, work.
- Two hosts that may both dial in with the automation's token. The server keeps one connection per automation: a new
  one drops the old one.
- The server per connection: the frames a host sent that are not yet read, the one frame its reader is handling, the
  run in flight, and the reader unwinding after the connection was dropped (a frame already read is handled to the
  end, then a run still in flight is recorded as a crash).
- The event going out with the steps stored so far, a `step_finished` frame storing a step, a `run_finished` frame
  writing the run row and moving the cursor.
- A host process dying, the server restarting (connections, the frame in hand and the runs in flight are gone, the
  rows are not), and the server dropping a connection.
- `SilentDrops`: whether a host can go on working on a connection the server already dropped. `FALSE` is a network
  that delivers the close.

## Rules

| Rule | Breaks without |
|---|---|
| `FinishedNeverReruns`: a step the server stored as done never runs its side effect again | `handoff` (9 steps) |
| `EventSettlesOnce`: one run settles the event, and it is not delivered again | `handoff`, `atomicEnd` |
| `RunEndsOnce`: a run has at most one run row | holds either way |

With both fixes every rule holds: 543,704 distinct states, depth 44 (3 connections, 3 runs, 1 crash).

## The bugs and their fixes

- **A step stored a moment too late runs again** (`handoff`). A second host dials in while the first one's
  `step_finished` frame is being stored. The server dropped the old connection and handed the event to the new one at
  once, with the steps stored so far; the old reader then finished storing its frame. The new host never saw that
  step and ran it again. The same gap delivered the event a second time when the frame in hand was the run's own
  report. Fix: a connection starts delivering only after the one it replaced has stored its last frame and recorded
  its run (`deliverAfter`). Test: `TestDialinHandler_AStepStillBeingStoredIsHandedToTheConnectionThatReplacesIt`.
- **A restart between the run row and the cursor** (`atomicEnd`). A finished run was two writes; a server that
  stopped between them had a success stored and the cursor unmoved, so the event was delivered and settled again.
  Fix: `RunsRepo.Settle` writes both in one transaction. Test:
  `TestAutomationRunsRepo_Settle_StoresTheRunAndMovesTheCursorTogetherOrNotAtAll`.

## Found, not fixed

With `SilentDrops = TRUE` `FinishedNeverReruns` breaks with only the two fixes above (10 steps): a host whose
connection died without it noticing, during a sleep for instance, wakes and runs a step another host has since
finished and stored. Nothing pings on either side, and the SDK reports a step without waiting for an answer (ADR
0291, "reported, not acknowledged"). NEXUL-422 asks for a decision.

`silent.cfg` checks the change that closes it (`goAhead`): before a step's side effect the SDK asks the server, which
answers only on the connection it holds open for the run in flight, for a step not stored done and not leased to
another run, and the answer is a lease. A host whose connection died silently gets no answer, so it starts nothing;
a lease whose run is gone runs out before the step is leased again, and a host does not start an effect past its
lease's deadline. With it every rule holds with silent drops: 40,262 distinct states. The lease rests on bounded
clock drift between server and host, which the model takes as given. It costs one round trip per step and a change
to the wire protocol and the published SDK, so it is not built here.

## Left out

- Retries and backoff inside a step, the step and result caps, the run length cap, and logs.
- More than one event: delivery is one at a time, so a second event waits for the first.
- A handler whose code changed between deliveries (steps match by name).
- The automation being switched off or archived mid-run, which drops the connection like any other drop.

## Rerun

```sh
docs/verification/check.sh durable-steps
docs/verification/check.sh durable-steps without=handoff
docs/verification/check.sh durable-steps without=atomicEnd
docs/verification/check.sh durable-steps set=SilentDrops=TRUE
docs/verification/check.sh durable-steps cfg=silent
```
