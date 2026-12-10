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
- **Reported, not acknowledged.** The SDK sends a `step_finished` frame and carries on; the server writes frames in the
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
  4 KB. The SDK refuses past a cap before sending; the server refuses the same caps.
- **Same access and retention as runs.** Steps are read only through a single run's read (`GET
  /api/automations/{id}/runs/{runID}` and `automation_list` with `run_id`), behind automations:read on the automation,
  and the run retention pass deletes them after the same 30 days. A result may hold what the step fetched, so it is
  never shown in a list.
- **Compatible.** Handlers without steps are unchanged, and an older SDK ignores the event frame's `steps` field. A
  handler that uses steps needs a server that knows the `step_finished` frame; an older one closes the connection.
- **A merged version mid-event matches by name.** The new code's steps with a kept name reuse their results and
  renamed ones run.
- **No bus events or live push for steps.** Run reports publish none today, and an automation subscribed to its own
  step events would feed the log it consumes; the run dialog reads steps when it opens.
- **MCP text.** `automation_list` gains `run_id`, and its last run carries its `id` to pass there; the advertised
  budget rose by 98 characters for it.

Left for later: waiting for an event, fan-out of parallel steps, replaying a finished run from a step, and durable
timers past an hour.
