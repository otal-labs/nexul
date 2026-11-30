# Outbox, bus and dead letters

A TLA+ model of the transactional outbox and what carries its rows to the handlers: the relay
(`internal/platform/eventbus/outbox/relay.go`), the in-process bus and each subscriber's chain
(`internal/platform/eventbus/inprocess/`), dead letters and `dead_letter_replay`
(`internal/platform/eventbus/deadletter/`, `internal/platform/storage/dead_letters_repo.go`), and the commit
broadcast that wakes the relay (`internal/platform/storage/serializer.go`, `internal/platform/wake/`). Each SQLite
transaction is one atomic step. Each read that the Go code acts on later is a separate step.

## What is modelled

- A writer whose transaction commits a domain change with its outbox row, or rolls back, for two events.
- The relay goroutine: it takes the broadcast's next channel, reads the unpublished rows, hands each to the bus,
  marks it (before the fix, right after the hand-off), sleeps, and wakes on a commit to the outbox or on its
  fallback poll at any time.
- Two subscribers, each a goroutine with its own channel: one deduped through `processed_events`, one subscribed
  `WithoutDedupe`. The chain is the real one, step by step: the seen check, the handler (it succeeds, fails retryably
  up to two attempts, or fails fatally), the receipt, and the dead-letter write.
- One failed dead-letter write (the database refuses it).
- One `dead_letter_replay`: before the fix it reads the row, publishes the event, then deletes the row; after it, one
  transaction deletes the row and marks the outbox row unpublished, refused while that row is still unpublished.
- One crash at any point. It loses every channel, every goroutine and the relay's memory; the database stays.

`Fixed = FALSE` models the code before the fixes. `Fixed = TRUE` models the code after them. `Crashes` and `PutFails`
(0 or 1) turn the crash and the failed dead-letter write on and off.

## Rules

| Rule | Before the fix | After |
|---|---|---|
| `NoLostEvent`: every committed event reaches each subscriber's handler, or waits in a dead letter | broken | holds |
| `RolledBackPublishesNothing`: a rolled-back write puts nothing in the outbox, a channel or a handler | holds | holds |
| `DedupedRunsOnce`: a deduped subscriber runs once per event, unless a crash fell between the handler and its receipt | holds | holds |
| `RedeliveredOnlyWithCause`: a subscriber without dedupe sees an event again only after a crash, a failed delivery or a replay | holds | holds |
| `NoLostWakeup`: the relay never sleeps through a committed row; asleep with no commit pending, each unpublished row is being delivered or waits for the poll after a failed delivery | holds | holds |

Before the fixes, the rules that hold were checked in full with `current-rest.cfg`, which leaves `NoLostEvent` out: 4,657,043
distinct states. After the fixes every rule and the deadlock check hold: 5,117,874 distinct states. `current/`,
`current-put-fails/` and `current-replay/` hold the three bug paths and their charts. `fixed/` holds the report.

Rules from the brief that the model does not need: a retryable error is retried and a fatal one is dead-lettered at
once is the retry middleware's loop, covered by `inprocess/retry_test.go` and `deadletter_test.go`; per-entity order
is not promised by the code (a dead letter and its replay reorder by design), so there is no rule for it.

## The bugs and their fixes

- **A crash loses an event that was already marked.** The relay marked a row published as soon as the event was in
  each subscriber's channel (`current/`, 6 steps). A crash, a shutdown that stopped the subscribers with events still
  buffered, or a drain timeout lost it; nothing sent it again. Fix: `inprocess.Bus.PublishTracked` calls back once
  every subscriber's chain returned, and the relay marks the row only then and only if none failed. Until then the
  relay skips the row; a settled row is forgotten before the next read, so a stale read cannot hand it out twice.
- **A failed dead-letter write loses the event** (`current-put-fails/`, 8 steps). The chain returned the error and the
  row was already marked. Fix: the same; the failure leaves the row unpublished and the relay sends it again.
- **A replay that fails again loses its dead letter** (`current-replay/`, 14 steps). Replay published the event, then
  deleted the row; the event failing again in between wrote nothing new (the insert hit the old row) and the delete
  then removed the only record. Fix: a dead letter is an upsert, and a replayed outbox event goes back through the
  outbox in the transaction that deletes the dead letter. An event that never went through the outbox (published
  straight onto the bus) is deleted first, then published, and put back if the publish fails.

`internal/platform/eventbus/outbox/relay_test.go` and `internal/platform/eventbus/deadletter/replay_test.go` replay
each bug path against real SQLite.

## Left out

- Events published straight onto the bus (`Publish`), which are at most once by design; their replay is the delete,
  publish, put-back path, not modelled.
- A failed `MarkPublished` and a failed outbox read, which leave the row for the fallback poll as a failed delivery does.
- Retention deleting old published rows, the automations' cursor over the outbox, and `Enqueue`/`Consume`.
- More than one consumer label per subscriber, panics (the recover middleware turns them into retryable errors), and
  the backoff's timing.
- The order of rows within one batch: the relay reads them in a fixed order.

## Rerun

```sh
# S is the statechart checker; plain TLC also checks the rules: java -cp tla2tools.jar tlc2.TLC -config fixed.cfg Outbox.tla
S=statechart
$S Outbox.tla --config current.cfg --view view.ts --out /tmp/outbox-current
$S Outbox.tla --config current-put-fails.cfg --view view.ts --out /tmp/outbox-put-fails
$S Outbox.tla --config current-replay.cfg --view view.ts --out /tmp/outbox-replay
$S Outbox.tla --config fixed.cfg --view view.ts --out /tmp/outbox-fixed
```

The fixed run takes about a minute and a half with one TLC worker. The output folder must be new or empty.
