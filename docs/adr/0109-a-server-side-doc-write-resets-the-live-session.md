# A server-side doc write resets the live session, and one editor seeds an empty room

A doc open in the editor lives in two places: the canonical body on the doc, and the room's Y.js state (the
update log in `collab_updates`) that editors replay and merge. A body written outside the room, by `doc_update`, a
play, or `PUT /api/docs/{id}`, only reached the first. Open editors kept showing the room's state, later joiners
replayed it, and the next browser commit wrote it back over the new body, so the write was silently lost.

Decision: a write that changes a doc's body wins over the live session. The docs use-case runs the write through
the collab hub (`docs.LiveSessions`, wired in `server/cmd`), which holds the room's write lock across the write, then
drops the room's stored state, raises its seq past everything the room held, and sends every participant a `reset`
frame. Participants that joined before the reset are stale: the relay drops their updates and commits, and drops any
commit whose `base_seq` predates the reset. A browser answering `reset` reloads the doc and opens a fresh session. A
browser that was offline during the reset names the last seq it saw when it rejoins (`since`), and is answered with
`reset` instead of a replay it would merge its old state into. A title-only change does not reset the room.

An empty room is seeded once: the hub sends a `seed` frame to the first editor that joins it, and passes the seed to
another editor if that one leaves before seeding. Every other joiner waits for the seeded state, since two clients
loading the same body into the room would show it twice. Seeding is relayed like an edit but never committed, so
merely opening a doc writes nothing back.

The trade-off: whatever an editor typed between its last relayed update and the reset is discarded, because the
server write is the newer intent and merging two unrelated Y.js histories would duplicate the doc. The hub keeps the
last reset seq per room in memory, so a browser that is offline across both a reset and a server restart rejoins
with its old state; the amendment below closes that.

The same reset is keyed on the room id, not on docs, so another live-edited body can reuse it.

Rooms written over before this decision never got their reset, so migration 0065 drops every room whose newest
update is no newer than its doc's last unnamed version row; the next editor seeds it from the body.

Decided 2026-10-02.

Amended 2026-12-25: opening a doc writes one thing back, the words a crash of the server left in the room and not in the saved
text. The browser finds them, since only it can merge Y.js: the stored updates after the last commit, or after the seed, add
something (a blank text sends no seed, and `init` says so). It sends them in a commit marked `leftover`, within the five
seconds of the commit loop. The hub takes the first one of a room nobody has edited since it opened, and writes it as the
person who typed last, with a version crediting everyone who typed; whoever opened the doc is not named. A reader's browser
joins no room and saves nothing, so the words wait for the next person who may edit. Saving at server start instead would have
needed a second Y.js implementation in Go, and one mistake in it would rewrite docs nobody was looking at.

What makes that safe:

- A commit writes the text first and stores its snapshot after, so a stored snapshot never holds words the saved text lacks.
  A refused save (ADR 0604) stores none. A body save from outside drops the room's stored updates in its own transaction.
- A commit based below another person's stored snapshot is refused, since its text lacks what they typed; its title is saved.
  Its author has heard everything by the time it reads the answer and commits again. Each refusal is another's save, so they
  end with the typing, and a commit that holds the refused words spares its author the second one.
- The hub forgets its resets when it restarts, so a returning browser tells for itself. `init` and every commit name the saved
  text by a hash. A room that no longer holds what the browser knows was in it was reset or lost, and is never merged with. If
  the saved text changed since, it wins and the browser offers its own as a copy. If not, the browser fills the empty room with
  its text when it is told to seed, or puts its words into the room somebody else filled, as one edit.

Amended 2026-12-28: the text goes into an empty room before anything else, and once. The `seed` frame carries the saved text,
since the copy a browser fetched may be from before a write it has not heard of. Until the seed is stored, the hub takes no
edit from anybody but the seeder, and a rename is saved without a snapshot. `init` tells every page to wait, the seeder's own
until its `seed` frame is there, so each shows the saved text read-only instead of a blank editor. A page from before this
that types all the same is sent a `reset`: it starts afresh and offers its words as a copy. A seeder that has sent nothing
for ten seconds, such as a sleeping tab, is hung up on once another editor is there to take over, since its page may hold its
own copy by then and would merge the other's into it. Each time doubles the wait, up to five minutes, so two slow lines get
the text in all the same.
