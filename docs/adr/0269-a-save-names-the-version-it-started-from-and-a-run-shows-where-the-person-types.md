# A save names the version it started from, and a run shows where the person types

Builds on ADRs 0049 and 0109.

Two people, or a person and an agent, change the same ticket or memory at once, and the second save replaced the first
without a word. A ticket's and a doc's title and body are already edited live in a shared room, with the avatars of
everyone in it in the page header (ADR 0109); a server-side write, such as an agent's `ticket_update`, wins over the
room and resets it. A memory is saved whole, and its page kept the text it loaded, so a Save after someone else's
newer version wrote the old text back.

Decision: a save may name what it started from, and is refused with a conflict (409) when the record has moved on.

- **Memories: `expected_version`** on `PUT /api/memories/{id}` and `memory_update`, the `version` the caller read.
  The memory page always sends it. Its draft remembers the version the edit started from; a newer version that
  arrives while the person has no unsaved changes simply shows, and one that arrives over unsaved changes raises a
  notice naming who saved which version and when, with **Load theirs** and **Save mine**. Save mine sends the
  version the notice names, not none, so a save made after the notice drew is refused and moves the notice on
  instead of being overwritten: the warning informs, the person decides, and only over what they were shown. The
  version is compared inside the repository's write transaction, so saves made at once from one read leave exactly
  one landing.
- **Tickets: `expected_updated_at`** on `PATCH /api/tickets/{id}` and `ticket_update`, the `updated_at` the
  caller read. It guards title, body and `edits`, and is compared inside the write's own transaction, so saves made
  at once from one read leave exactly one landing whether or not anyone has the ticket open; `ticket_update` also
  checks it once before its first step, so a stale call takes no claim either. A live edit counts once the editor
  has sent it: the room's commits write the ticket. Typing the editor has not sent yet is not seen, and the reset that
  follows the write drops it, as before (ADR 0109). Tickets have no revision counter and `updated_at` is whole
  seconds, so when the ticket's previous save fell in the same second as the read, a save made after the read gets
  through. A revision counter bumped by every ticket write is the follow-up; description versions cannot stand in,
  since live-room commits and title-only saves write none.
- **Opt in, never required.** Without the field a save behaves as before, so the phone app, imports, issue sync and
  every existing agent keep working. `edits` already fail when their find text no longer matches; the version check
  is the stronger guard for an agent that resends a whole body.
- **A run shows where the person types.** While a play run is active on a ticket or doc, a line above the body names
  the play, its starter and how long ago it started, and opens the run. It reads the same cached trail list as the
  page's runs section and moves with the run's live frames, so it adds no request, no polling and no new frame. With
  no run, a ticket's live claim (ADR 0260) takes the line, since an agent on a paired computer holds a ticket
  without one.
- **Presence stays the room.** Avatars show the writers who joined the live room, and drop on disconnect; nothing is
  stored. A reader never joins, so a reader neither sees nor shows in them. An agent shows through its run line, not
  as an avatar. A doc, edited live, gets the run line but no version check.

The cost: two optional request fields and two MCP parameters, within the advertised budget as it stood.
