# Machine metrics live in SQLite, one row a minute for seven days

A full disk is the commonest outage on a one-server team, and Nexul showed nothing about the machine itself: request
counts and the error-rate rule watch a stack's answers, not the server under it. The runner already runs on every machine
and holds a connection to the instance, so a machine's disk and memory are one frame away.

Decision: a machine's runner reads its root file system (used of what a person can use, as `df` reads it) and, on
Linux, its memory (total less available) once a minute and sends a `machine_metrics` frame, starting only once the
server sends `metrics_wanted` on connect. A server that predates the frame never asks, so a runner newer than its server
(after a rollback) never sends a frame that server would refuse; and the handler now skips a frame type it does not know
instead of closing the connection, so the next new frame cannot cut a runner off either. The handler takes one sample a
minute per connection and drops the rest. The socket handler hands it
to the runner use-case over `runner.machine_metrics`, an internal topic outside the catalog, which upserts it into
`machine_metrics` under the current minute and deletes the machine's rows older than seven days in the same
transaction, then publishes `machine.metrics_sampled` for the live chart.

- **SQLite, not the log store.** Samples are read for one chart and one rule, a day at a time; the log store is optional
  and a query there costs an HTTP round trip. Sending them there instead stays possible later.
- **Bounded by its key.** `(machine_id, minute)` is the primary key, so a second runner on the machine replaces the minute
  rather than adding a row, and the prune runs with each insert, so no loop is needed and a machine holds at most 10,080
  rows. A deleted machine takes its rows by foreign key. A read past a day folds minutes into wider slots, each its worst
  minute, so a chart never gets more than 1,440 points.
- **One disk rule per machine, off by default.** Over 85% for ten minutes in a row opens an episode, ten minutes at or
  under closes it, and a window with a missing minute does neither, the way a stack's error-rate rule reads its windows.
  The rule is checked as each sample arrives, so it needs no schedule. The episode is a column on the
  machine, `disk_alert_since`, since a machine holds at most one and nothing reads past ones. Opening and closing write
  `machine.threshold_crossed` and `machine.threshold_recovered` to the outbox with the change.
- **Managers are told.** A machine belongs to no workspace and has no watchers, so a notice goes to whoever holds Manage
  on it, found by the machine's id (a rename between the episode and its delivery must not tell another machine's
  people), in the first workspace they joined, as a rejected runner token's does.
- **One patch, one write.** `UpdateMachine` takes a patch (name, stack root, disk alert) that the HTTP gateway and
  `machine_update` both send and the repo writes in one transaction, so a refused name leaves the switch beside it as it
  was; name, stack root and the commands switch can join the tool later as optional fields.
- **Only machines report.** A person's computer is their laptop or desktop; its disk is theirs to watch.
- **A new tool for the switch.** No existing tool changes a machine, so `machine_update` takes `disk_alert`; reading
  rides on `machine_list` with `metrics`. The MCP text budget rises by 800 characters for the two.

The cost: a write a minute per machine, the sample upsert and its prune in one transaction, with no dedupe receipt (the
upsert makes a redelivery harmless), and a refetch of an open chart a minute.

Rejected: rolling minutes up into hourly rows after a day (a second table and a job for a chart nobody reads past a
week yet), a threshold on by default (a rule that runs on a schedule and can push to phones starts off, as every alert
here does), per-machine limits and a quiet period (later, once a fixed rule has been lived with), and sampling CPU and
network now (a percent of CPU needs two reads a minute apart, and neither has a rule to feed).

Decided 2026-12-09.
