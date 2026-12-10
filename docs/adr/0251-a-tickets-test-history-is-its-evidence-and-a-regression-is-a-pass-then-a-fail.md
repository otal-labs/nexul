# A ticket's test history is its evidence rows, and a regression is a pass followed by a fail

Extends ADR 0225 (proof of work) and ADR 0234 (a result names its deploy).

A ticket can go through Testing several times, and only its newest result showed. Every Pass and Fail was already kept
as a `ticket_evidence` row with who recorded it, the result, the pull request heads it was made on and the deploy it ran
against, so the history needs no second store.

Decision:

- **The history is the test rows.** `Evidence` gains `tests`, the ticket's newest hundred test results newest first,
  each marked `stale` by the rule the newest one already uses: its heads are not the ticket's heads now. There is one
  notion of staleness. It is read by `GET /api/tickets/{id}/evidence` and `ticket_get`'s `evidence`, so whoever may
  read the ticket may read it, and `ticket.evidence_changed` already refreshes it live.
- **A result keeps its note.** `ticket_evidence.note` holds what the tester wrote (checked lines, steps, expected and
  actual), without the heading, deploy line or screenshots, which the row and the thread already carry. Results read
  from their thread message before the column existed take the rest of that message. A note outlives the deletion of
  the thread message it came from, as a result's summary and screenshots already do.
- **Results are append-only.** Nothing edits or deletes one; a ticket's delete takes them with it.
- **Stale only warns.** A pass whose heads moved shows a banner on the ticket. It blocks nothing and moves nothing;
  moving the ticket back to Testing on a stale pass is later work behind a per-project switch.
- **A regression is a fail right after a pass in the rows' order, `(created_at, id)`.** The two topics' handlers run
  apart, so a pass can be recorded after the fail that followed it: the transaction that inserts a result reads its
  neighbours, and a fail announces when the row before it is a pass, a pass when the row after it is already a fail.
  `ticket.test_regressed` carries both rows and is written only when the result's row is new, so a redelivered event
  announces nothing. A fail after a fail publishes nothing, whatever its cause, so nothing listening is flooded by one
  broken ticket. In the event, `pass.stale` says whether the pass was recorded on other heads than the fail, and
  `fail.stale` is always false. The topic
  is named under `ticket.` like the domain's other topics. Nothing subscribes to it in Nexul itself; an automation
  can, scoped to the ticket's project.
- **The deploy is never taken from the caller.** `ticket_test_report` does not take a deploy id: the server reads it from
  the ticket's test target when the result is recorded (ADR 0234), and a test by hand with no healthy preview names
  none.

Consequences: `ticket_get`'s description grew by its `tests` mention and paid for it by shortening its own text, so the
advertised budget is unchanged. A ticket tested more than a hundred times lists its newest hundred.
