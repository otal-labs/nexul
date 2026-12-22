# Deploy lifecycle

A TLA+ model of one deploy from its `deploy.requested` outbox row to the status it ends in: the runner handler
(`internal/runner/handler.go`: `handleRequest`, `dispatchPending`, `dispatchOne`, `Cancel`, `readLoop`), the
runner client's frames (`internal/runner/client.go`), the cancel use-case and `HandleStatusChanged`
(`internal/deploy/usecase.go`), and what a server restart leaves behind. Each SQLite transaction is one atomic step.
Each read or lock section that the Go code acts on later is a separate step.

## What is modelled

- One deploy of a stack, pending, with its request row in the outbox. The relay is the fixed one
  (`docs/verification/outbox/`): a row stays unpublished until its handler returned.
- Two starters that can hand the deploy over at once: one from the request itself, as before the fixes, and
  `dispatchPending` on a runner that connects, goes idle or sends a heartbeat. The code now queues the request and wakes
  the runners, and one of them prepares a deploy at a time, which is less than the model allows. Each builds the frame, which reads a clone token over the network,
  claims the job (`setJob`), sends the assign frame, and on a failed send drops the job and queues the deploy again.
  Every other step can come between the pick and the claim, as during a slow token read. The read can fail for now,
  and the deploy is tried again, or for good, and the deploy fails.
- A person pressing Cancel: the use-case reads the deploy, then writes `deploy.cancel_requested`. The cancel
  subscriber's `Cancel`: one lock section that drops the queued deploy, marks the job as asked to stop or finds
  nothing. A queued deploy fails there. For a running one the cancel frame goes out, and the runner's result ends it:
  failed when the runner stopped it, or as it ends when the old version was already down.
- One runner and its websocket: frames arrive in the order they were written; a cancel for a job it is not running
  is ignored; its job ends with the connection; its result is read by `readLoop`, which clears the job and publishes
  `deploy.status_changed`. One disconnect and reconnect, a send on the old connection fails.
- `HandleStatusChanged`: pending takes the first terminal status, a second is refused.
- One server crash: its memory (the queue, jobs, status events, the cancel's work) goes, unpublished rows stay, and
  the runner's job dies with its connection. Then boot.

`Fixed = FALSE` models the code before the fixes. `Fixed = TRUE` models the code after them.

## Rules

| Rule | Before the fix | After |
|---|---|---|
| `NoStuckPending`: a deploy never stays pending with nothing left to finish it | broken | holds |
| `CancelledBeforeStartNeverRuns`: a cancel that reaches the handler before the deploy reaches its runner keeps it from running | broken | holds |
| `FailedNeverLeftRunning`: a deploy already reported failed is never left running without a cancel on its way | broken | holds |
| `EndedNeverQueued`: a deploy that has ended no longer waits for a runner | broken | holds |
| `OneEnd`: nothing about a deploy is published after the end that landed | broken | holds |
| `LiveNeverFailed`: a deploy the runner brought up is never recorded as failed, unless a lost connection or a crash took its result | broken | holds |
| `StoppedNeverHealthy`: a deploy its runner stopped on a cancel never ends healthy | holds | holds |
| `TerminalStays` (a property): healthy or failed never changes | holds | holds |
| One active deploy per stack | not modelled | the partial unique index `idx_deploys_one_active`, guarded by `TestIntegration_OneActivePerStack` |

The model is small: 1,848 distinct states before the fixes, 7,437 after, where every rule and the deadlock check
hold. `current/` holds the bug paths and their chart. `fixed/` holds the report.

## The bugs and their fixes

- **A refused build stays pending for good** (`NoStuckPending`, 3 steps). `failDeniedBuild` published only
  `deploy.build_completed`, which nothing turns into a status, and the unique index then refused every later deploy
  of the stack. Fix: it also publishes a failed `deploy.status_changed`.
- **A restart strands a deploy** (`NoDeadlock`, 7 steps). The queue and the runner's job are memory; once the request
  row was marked, nothing ever ended the deploy, and a cancel found nothing. Fix: `RecoverAfterRestart` runs at boot,
  before the relay: it fails each pending deploy whose request was already handed out, or that someone cancelled, and
  marks published the request and cancel rows still waiting for a deploy that has ended.
- **A cancel that arrives early is lost** (`CancelledBeforeStartNeverRuns`, 8 steps). Request and cancel are separate
  subscribers, so the cancel can run first, or between `idleConnected` and `setJob`, or between `popFitting` and
  `setJob`; it found nothing and the deploy then ran. Fix: such a cancel leaves a mark, and `setJob` and queueing check
  it under the handler's lock and drop the deploy; the cancel itself reports it failed.
- **A failed deploy runs anyway** (`FailedNeverLeftRunning`, 11 steps). A disconnect between `setJob` and the send
  reported the deploy failed, then the failed send queued it again, and the next runner ran it. Fix: `readLoop` clears
  the job it fails, and a failed send queues the deploy only while the job was still its own. A cancel that clears the
  job while its assign frame is going out may write its cancel frame first; the sender now looks at the job again
  under the connection's write lock and leaves out a frame whose job is gone.
- **A cancelled deploy returns to the queue** (`EndedNeverQueued`). A cancel during the token read found nothing, and
  the failed read then put the ended deploy back. Fix: a deploy stays in the queue until `claim` moves it to a runner
  that is still free, so a cancel finds it there and nothing puts it back.
- **A cancelled version serves** (`LiveNeverFailed`). The server reported a cancelled deploy failed at once, while its
  runner was past the point of stopping and brought the new version up. Fix: the deploy stays the runner's job until the
  runner answers. An older runner does not answer, so its cancelled deploy still ends at once; the model has only new ones.
- **A deploy ends twice** (`OneEnd`). A cancel just after the result published a second, failed end, which automations
  hear. Fix: the handler publishes the first end only.

Reading the boot order for the restart fix found a fifth path, outside the model: the relay handed out
`deploy.requested` at boot before the runner handler had subscribed, so the event reached nobody and was marked published. Fix: the handler subscribes in
`startBackgroundWorkers`, and the relay starts last, after every subscription (`startOutboxRelay`).

`internal/runner/handler_test.go` (a refused build, an early cancel), `server/cmd/boot_order_test.go` (boot order) and
`TestIntegration_RecoverAfterRestart` in `internal/deploy/integration_test.go` (real SQLite) replay the paths.

## Left out

- More than one deploy, stack or runner, and the runner's choice among several. Two deploys handed to one runner at
  once are covered by `internal/runner/dispatch_test.go`. Placement by target and secret managers.
- Time. A slow token read is a step others run beside, so the model does not show that it must stay off the
  connection's read loop, whose heartbeats keep the connection; `TestHandler_Heartbeat_IsAnsweredWhileACloneTokenIsRead`
  does. The handler remembers an end for a minute, the model for good, and a deploy it cannot prepare ends after
  15 minutes, which the model shows as a refusal.
- The env lookup failing (it queues, as no runner does), build phases and logs, and a runner reporting a result for a
  job the server no longer tracks.
- A status event that fails to save and is dead-lettered (the outbox model covers dead letters).
- A deploy left pending on a runner that stays connected but never reports: the heartbeat watchdog ends the
  connection, which the disconnect step covers; a runner that keeps beating while its job hangs is not modelled. The runner
  bounds each command once the old version is down, and a second cancel ends the job; both are the failed result of
  `RunnerFinishes`.
- Retry and rollback, which start a new deploy through the same path.

## Rerun

```sh
# S is the statechart checker; plain TLC also checks the rules: java -cp tla2tools.jar tlc2.TLC -config fixed.cfg Deploy.tla
S=statechart
$S Deploy.tla --config current.cfg --view view.ts --out /tmp/deploy-current
$S Deploy.tla --config fixed.cfg --view view.ts --out /tmp/deploy-fixed
```

Each run takes a few seconds with one TLC worker. The output folder must be new or empty.
