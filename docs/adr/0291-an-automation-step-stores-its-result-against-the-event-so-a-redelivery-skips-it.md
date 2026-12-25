# An automation step stores its result against the event, so a redelivery skips it

Builds on ADRs 0046 and 0173.

A run whose host restarted or lost its connection mid-handler is recorded as a crash with the cursor unmoved, so the
event is delivered again (ADR 0046). That much was already true; what was missing is that the handler started over, so
every side effect before the restart ran twice, and a handler had no way to wait or retry without its own state.

Decision: the SDK's handler context gains `ctx.step.run(name, fn, { retries, backoffMs })` and
`ctx.step.sleep(name, ms)`. A step's result is stored on the server against the automation, the event and the step's
name, and handed back on the event frame of every later delivery of that event, where a finished step returns it
without calling `fn`.

- **Keyed by event, not by run.** Each delivery is a new run id; the event id is what a redelivery shares. Every run of
  an event shows the same steps, and a step another run finished says so.
- **Started on a go-ahead.** Before it calls `fn`, each try included, the SDK sends `step_started` and waits for the
  server's `step_go`, which only the run in flight on a live connection gets. A connection can die without either side
  hearing of it, and the event then goes to another host while this one sleeps: without the answer it woke and ran a
  step the other had finished. It costs one round trip for each step that runs. A server that answers lists `"step_go"`
  in its hello's `features`; against an older one the SDK starts steps at once, and only the silence of its pings ends
  the run.
- **Its end is reported, not acknowledged.** The SDK sends a `step_finished` frame and carries on; the server writes frames in the
  order they arrive on the connection, so a recorded step implies every step before it was recorded. A process killed
  between the side effect and the frame repeats that one step, the same at-least-once the run itself has.
- **A done step is never overwritten.** The upsert skips a row whose status is done, so a stray or late frame can't
  replace a result a side effect already depends on. A failed step is overwritten when it runs again.
- **A failed read delivers nothing.** If the server can't read an event's steps it leaves the event for the next pass
  instead of sending it without them, which would repeat their side effects.
- **Sleep is a step plus a wait.** `step.sleep` stores its wake-up time as a step result and waits what is left of it,
  in process; the wait and the backoff between retries extend the handler's timeout instead of counting against it.
  One sleep is capped at an hour because delivery stays strictly sequential, so a sleeping handler holds back the
  automation's next events.
- **Caps.** A result is JSON of at most 32 KB, a handler runs at most 100 steps per event, a step's error text keeps
  4 KB. The SDK refuses past a cap before sending; the server refuses the same caps. The first wait between retries is
  at most an hour, and one run's sleeps and retry waits add up to at most 6 hours; past that the SDK fails the run.
  The server, which knows when each run started, fails a run still going after 7 hours (the 6 hours of waiting plus an
  hour of work), moves past its event and drops the connection.
- **Bounded per automation (NEXUL-404).** An automation keeps at most 1,000 steps of its earlier events besides the
  current event's; saving a step past that deletes the oldest first. Delivery is strictly sequential, so every earlier
  event is settled and its steps only show in its run's read. The retention pass deletes runs and steps 500 rows at a
  time. A result is stored as the code sent it, since a redelivery hands it back, and masked of secrets when a run is
  read; logs and error text are masked before they are stored. An agent reads all of it between fresh markers.
- **A run belongs to its connection.** When the connection closes (the automation switched off, a revoked token, a
  restart, a network blip, another host connecting), the server records the run and may deliver the event again, so
  the SDK aborts the run: a wait rejects, no step starts, and nothing is sent on the dead socket. Without this a
  handler woke from a sleep after being switched off, or two copies of it ran the same later step.
- **A run that timed out has stopped.** The SDK aborts it the same way and also refuses its `ctx.api` requests, then
  holds the next event until the handler has ended. Only ending its thread stops code that ignores this, so after 5
  seconds the host's worker exits and the supervisor starts a new one. Otherwise a run shown as failed went on to do
  its work, and a person who ran it by hand did that work twice.
- **A thrown error settles its event.** A handler that throws, a step out of retries included, is a failed run with the
  error, and the event is not delivered again; only a run whose connection died without a report is. Delivering it
  again let a handler that writes something and then throws wake itself with its own write, over and over, and whether
  an event was tried again or passed over hung on what arrived behind it. A run that sends a frame the server can't take,
  over 2 MB or not a report, is a failure and settles its event too: every delivery would send the same one.
- **A call that fails in passing is sent again by the client, not the event.** `ctx.api` repeats a call answered 429, 500,
  502, 503 or 504, or never answered, up to three times over 3 seconds, and stops with the run. It sits in the host's
  client so that automations already running have it without a new version. A POST is repeated only after 429, or a 503
  whose code is not `RETRYABLE`: that code can come from halfway through the work (a tunnel's credentials changed and its
  old connections not dropped), and a reply lost after the work would make it twice. The crash intake, whose repeat files
  no second ticket, answers its own failures with a 503 coded `SEND_AGAIN`. No other method's route does its work twice:
  each sets a value, and the few that name what they read (a ticket's `expected_updated_at`, a memory's
  `expected_version`, one occurrence of a meeting) or take a ticket's claim refuse the repeat, whose error then also
  carries the first failure. Known limit: a repeated change of a ticket's title or position, a doc, a memory or a
  message whose first reply was lost is stored once more as it is, so its event goes out twice.
- **A new connection waits for the one it replaces.** The event goes to the new connection only after the old one
  has stored the frame it was handling and recorded its run. Otherwise a step saved a moment later is missing from the
  steps handed over and runs again, and a run that had just finished is delivered a second time. A finished run and
  the cursor move past its event are one write, so a restart never finds one without the other.
- **Same access and retention as runs.** Steps are read only through a single run's read (`GET
  /api/automations/{id}/runs/{runID}` and `automation_list` with `run_id`), behind automations:read on the automation,
  and the run retention pass deletes them after the same 30 days. A result may hold what the step fetched, so it is
  never shown in a list.
- **Compatible.** Handlers without steps are unchanged, and an older SDK ignores the hello's `features` and the event
  frame's `steps`. A server that stores steps lists `"steps"` in its hello's `features`; against one that doesn't, the
  SDK throws from `ctx.step.run` and `ctx.step.sleep` before calling `fn`, naming the server version it needs. An older
  server would reject `step_finished` and close the connection, and the redelivered event would run its first step
  again on every reconnect.
- **A merged version mid-event matches by name.** The new code's steps with a kept name reuse their results and
  renamed ones run.
- **No bus events or live push for steps.** Run reports publish none today, and an automation subscribed to its own
  step events would feed the log it consumes; the run dialog reads steps when it opens.
- **MCP text.** `automation_list` gains `run_id`, and its last run carries its `id` to pass there; the advertised
  text grew by 120 characters for it, which fit under the advertised budget once master had cut its own text, so the budget did not rise.

Left for later: waiting for an event, fan-out of parallel steps, replaying a finished run from a step, and durable
timers past an hour.
