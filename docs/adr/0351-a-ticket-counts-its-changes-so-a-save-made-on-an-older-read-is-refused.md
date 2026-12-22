# A ticket counts its changes, so a save made on an older read is refused

Builds on ADR 0269.

`expected_updated_at` compares whole seconds. Create, read, Bob saves, and an agent's save from the read: when all of it
falls in one second, the agent's stale save lands over Bob's. Agents work at that speed. Description versions cannot
stand in, since live-room commits and title-only saves write none.

Decision: `tickets.revision` starts at 1, goes up with each change, is returned on the ticket, and comes back as
`expected_revision` on `PATCH /api/tickets/{id}` and `ticket_update`. Any other stored revision refuses title, body and
`edits` with a conflict, compared inside the write's transaction.

- **What counts** is a change to what the ticket says: title and body, a live room's commit, column, place, people,
  labels, priority, due date, type, category, source doc, project, and a merge into it or undone.
- **What doesn't**: a claim, since an agent claims a ticket and then saves it, and its own claim would refuse its save; the
  finished stamp, which its pull requests set; and a neighbour's drop that pushes the card down. Links to pull requests,
  branches and other tickets are stored beside the ticket and don't count either.
- **Counted in each query, not by a trigger.** The search index follows `tickets` with an update trigger of its own.
  SQLite does not promise the order of two triggers, and an update made inside one would have the index drop words it
  never held. A guard test reads every query and fails on one that updates a ticket and neither counts nor says why.
- **An answer carries the revision after the caller's own change**, one past the one it read, not the stored one. When
  another write landed between the two, the caller never saw it, and its next save is refused instead of hiding it.
  `ticket_update` reads the ticket again at its end and answers with that body and its revision together.
- **Opt in, as before.** A client that sends neither field saves as it did. `expected_updated_at` stays for the clients
  that send it, the phone app among them.

Rejected: `updated_at` in finer units, which changes what every client reads and still ties.

Decided 2026-12-22.
