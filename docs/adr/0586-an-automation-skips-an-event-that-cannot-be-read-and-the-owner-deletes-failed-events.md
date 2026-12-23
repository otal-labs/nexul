# An automation skips an event that cannot be read, and the Owner deletes failed events

An automation is handed the event log in order and waits at an event the server can't decide about (ADR 0095), so that a
database that is away for a moment loses nothing. An event whose own content can't be read never becomes readable, and
one of those stopped its automation for good with only a line in the log. The list of failed events could be replayed
and never emptied.

## Skipping

- **Only what no later try can change.** `automations.ErrUnreadable` is returned where an event's own payload fails to
  decode, and nowhere else. A failed read of anything else, a closing connection or a stopping server returns another
  error and the event waits, however often. A handler that throws has handled its event (ADR 0046).
- **After three tries, in one write.** The failed run, the failed event and the cursor past it are one transaction, so an
  event is never passed without being kept. When that write fails the automation waits.
- **A failed event of that automation's alone.** Several automations may skip the same event, and the bus may have
  failed it too, so the entry has an id of its own and names the event and the automation (`dead_letters.event_id`,
  `automation_id`).
- **A replay reaches only it.** The bus never delivered the event to the automation, so republishing would run every
  other handler and not the automation. A replay queues the event in `automation_replays` instead, which the
  automation reads before the log. The row goes when the event is handled or skipped again. A replay the
  automation doesn't hear, since it follows other kinds now or its creator may not read the subject, is a failed event
  again with that reason, and one for an automation that is switched off is refused: a press never ends in nothing.
- **What the access check can't decode is not skipped.** Its rules answer "not theirs" for a payload they can't make out,
  as for a live frame, so such an event passes an automation somebody made without a run or an entry.
- **One notice a streak**, to the workspace's people who hold `automations:write`. `automation_cursors.skipping` is set by
  the first skip and cleared by the next event handled. A run shows as failed rather than under an outcome of its own,
  which phones in use would not know.
- The event's row in the log is kept while its entry or its replay needs it, for up to 180 days, as any failed event's.

## Deleting

- **The Owner's own act.** A failed event is the last trace of work that was never done, so deleting takes the instance's
  Owner on their own device. No tool does it.
- **What was listed.** One, several, or everything from the newest entry listed down, so one that failed since the page
  was read stays.
- **Said in the audit log**, with how many and which kinds. `instance.failed_events_changed` tells open pages.
- Listing, replaying and deleting are one use-case (`deadletter.Service`) behind `/api/instance/failed-events` and the
  two tools; the web app had no list before.

Rejected: skipping whatever failed three times, which drops events while a disk is full; and moving the cursor back to
replay, which hands the automation everything since a second time.
