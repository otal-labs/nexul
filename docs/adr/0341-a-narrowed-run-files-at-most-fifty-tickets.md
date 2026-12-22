# A narrowed run files at most fifty tickets

ADR 0274 bounds the sub-tickets a narrowed run may leave under one ticket. Nothing bounded what it files in all: a run
talked round by a ticket's text (Split, Triage, Plan tests, Investigate a crash) could fill a board with tickets, a
hundred per `ticket_create` call.

Decision: a play run held to a narrowed toolset files at most 50 tickets, sub-tickets included. The one after is refused
with the reason, whether it comes alone, in a batch or in a parallel call.

- **Counted on the run's trail, inside the ticket's own write.** The run's token already names its trail (ADR 0257). The
  write raises `play_trails.tickets_filed` only while it is under the cap, so parallel calls cannot pass it together and
  a create that fails for another reason counts nothing.
- **Per run, not per turn.** An answer to the run's question or a continued run works on the same trail, so it keeps the
  count. Pressing the play again is a new run.
- **Deleting makes no room.** The count is what was filed, not what is left, or a run could file and delete without end.
- **A batch files what fits.** `ticket_create` stops at the first refused ticket and names those it created, as for any
  other failure part way.
- **Fifty** leaves room for a full split (20 sub-tickets) and for a person's own narrowed play that turns a long doc into
  tickets, and is still few enough to read and clean up by hand.
- **Nobody else is capped**: a person, a run with every tool, an import, or the server's own intake.

Rejected: counting tickets by their reporter and time, which cannot tell one run's tickets from its person's other
agent's; and a column on the ticket naming its run, which deleting a ticket would lower.

Decided 2026-12-22.
