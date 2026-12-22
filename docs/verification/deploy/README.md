# Deploy lifecycle

A TLA+ model of one deploy from its `deploy.requested` outbox row to the status it ends in: the runner handler
(`internal/runner/handler.go`: `handleRequest`, `dispatchPending`, `dispatchOne`, `Cancel`, `readLoop`), the
runner client's frames (`internal/runner/client.go`), the cancel use-case and `HandleStatusChanged`
(`internal/deploy/usecase.go`), and what a server restart leaves behind. Each SQLite transaction is one atomic step.
Each read or lock section that the Go code acts on later is a separate step.

## What is modelled

- One deploy of a stack, pending, with its request row in the outbox. The relay is the fixed one
  (`docs/verification/outbox/`): a row stays unpublished until its handler returned.
- Two starters: `handleRequest` (it picks an idle runner or queues the deploy) and `dispatchPending` on a runner
  that connects. Each claims the job (`setJob`), sends the assign frame, and on a failed send drops the job and
  queues the deploy again. A build whose clone credential is refused fails at the frame.
- A person pressing Cancel: the use-case reads the deploy, then writes `deploy.cancel_requested`. The cancel
  subscriber's `Cancel`: one lock section that drops the queued deploy, takes the job off its connection or finds
  nothing, then the cancel frame, then a failed status.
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
| `StoppedNeverHealthy`: a deploy its runner stopped on a cancel never ends healthy | holds | holds |
| `TerminalStays` (a property): healthy or failed never changes | holds | holds |
| One active deploy per stack | not modelled | the partial unique index `idx_deploys_one_active`, guarded by `TestIntegration_OneActivePerStack` |

The model is small: 1,848 distinct states before the fixes, 3,701 after, where every rule and the deadlock check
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
  it under the handler's lock and drop the deploy. The cancel itself reports it failed, so a cancel also ends a deploy
  whose end was lost.
- **A failed deploy runs anyway** (`FailedNeverLeftRunning`, 11 steps). A disconnect between `setJob` and the send
  reported the deploy failed, then the failed send queued it again, and the next runner ran it. Fix: `readLoop` clears
  the job it fails, and a failed send queues the deploy only while the job was still its own. A cancel that clears the
  job while its assign frame is going out may write its cancel frame first; the sender now checks after the send and
  writes a second cancel.

Reading the boot order for the restart fix found a fifth path, outside the model: the relay handed out
`deploy.requested` at boot before the runner handler had subscribed, so the event reached nobody and was marked published. Fix: the handler subscribes in
`startBackgroundWorkers`, and the relay starts last, after every subscription (`startOutboxRelay`).

`internal/runner/handler_test.go` (a refused build, an early cancel), `server/cmd/boot_order_test.go` (boot order) and
`TestIntegration_RecoverAfterRestart` in `internal/deploy/integration_test.go` (real SQLite) replay the paths.

## Left out

- More than one deploy, stack or runner, and the runner's choice among several. Two deploys handed to one runner at
  once are covered by `internal/runner/dispatch_test.go`: `claim` looks at the runner again under the handler's lock,
  and puts the deploy back in the queue when the runner took other work. Placement by target and secret managers.
- The env lookup failing (it queues, as no runner does), build phases and logs, and a runner reporting a result for a
  job the server no longer tracks.
- A status event that fails to save and is dead-lettered (the outbox model covers dead letters).
- A deploy left pending on a runner that stays connected but never reports: the heartbeat watchdog ends the
  connection, which the disconnect step covers; a runner that keeps beating while its job hangs is not modelled.
- Retry and rollback, which start a new deploy through the same path.

## Rerun

```sh
# S is the statechart checker; plain TLC also checks the rules: java -cp tla2tools.jar tlc2.TLC -config fixed.cfg Deploy.tla
S=statechart
$S Deploy.tla --config current.cfg --view view.ts --out /tmp/deploy-current
$S Deploy.tla --config fixed.cfg --view view.ts --out /tmp/deploy-fixed
```

Each run takes a few seconds with one TLC worker. The output folder must be new or empty.
