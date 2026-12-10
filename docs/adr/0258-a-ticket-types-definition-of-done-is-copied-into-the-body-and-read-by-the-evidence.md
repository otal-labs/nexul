# A ticket type's definition of done is copied into the body and read by the evidence

Builds on ADRs 0103 and 0225.

Teams repeat the same closing steps on every ticket (tests added, the guide page updated, a changelog line) and rely
on memory, or on an agent that forgot one. A body template can carry such a list, but nothing tells whether it was
done, and the template is only applied where a person or agent starts from it.

Decision: a ticket type carries a definition of done, a list of lines (`ticket_types.done_checklist`, migration
0226), set through `PUT /api/ticket-types/{id}/done-checklist` and `done_checklist` on a type in `project_update`,
under projects:write like the body template. Creating a ticket of the type appends a `## Definition of done` section
with one `- [ ]` line per item to its body, from every path but an import and an issue sync, which keep the body they
brought. The ticket's evidence (ADR 0225) counts the task lines under that heading, outside fenced code, as
`checklist {done, total}`, and a block with open lines is not proven, on the ticket and on the board's marker. A body write that changes the count publishes `ticket.evidence_changed` with cause
`checklist`, so an open page and board reread it.

- **Copied once, not live.** A change to the type never rewrites a ticket already filed; its body history is the way
  back. A body that already carries a Definition of done heading, written by a person or an agent, keeps its own.
- **Fenced text is never the team's.** A heading or tick inside a fenced block, such as a mail's or a crash report's
  text, is skipped both when looking for the section and when counting. So a mailed, crash, error-tracking or doc
  feedback ticket gets the team's lines after its body, since a person works those tickets too.
- **An issue sync keeps the issue's body.** A ticket filed from a GitHub issue mirrors its body back to the issue, so
  the team's lines would leave the instance for a possibly public repository and drop out on the author's next edit.
- **Lines in the body, not a table.** The body is already ticked by the editor and by `ticket_update` edits, indexed
  for search, versioned and live; a table buys per-line results, which wait for test cases as rows.
- **Built on the evidence read.** Done-ness is one read, the evidence block, not a second status beside it: proven
  now also needs every line in the body's Definition of done section ticked. The ticks are self-reported and advisory:
  anyone with ticket write ticks them, the run being judged included, and who ticked shows only in the body's history.
  Deleting or renaming the section drops the condition with no trace in the evidence. A ticket without the section
  reads as before, so every existing ticket and type keeps its behaviour after the upgrade.
- **No gate.** Moving a ticket to Done with open lines is neither refused nor warned about yet. When a gate comes it
  refuses with the reason and the way out, an Owner switches it per project, it ships off, and overriding it needs a
  browser session.
- **Who ticks.** Anyone who may write the ticket, as for any body edit.
- **One list per type.** Up to 30 lines of 200 characters; pasted list markers and blank lines are dropped.
- **Bounded reads.** A board's proven set reads no extra statement: its candidate read returns a ticket's body only
  where it mentions a definition of done, so a project with no checklists reads what it did before.

The cost: one column, and the `done_checklist` description on `project_update`, which fits the MCP budget as it stood.

Rejected: a live checklist read from the type on every ticket, which rewrites what an agent already ticked when the
type changes; and a separate done flag beside proven, which would give a reviewer two answers to one question.

Decided 2026-12-10.
