# An uploaded picture is a row of its own, and a migration that moves much checks the disk first

A picture a person uploads was a column of their row in `users`, as a data URI of up to a few megabytes. Every signed-in
request reads that row. The columns stored after the picture, the account status among them, are reached only by walking
through every page of it: 516 pages for a 2 MB picture. Leaving the picture out of the query does not help, because
SQLite stores a row in column order.

The picture is now a row of `user_pictures`, and the column is gone. A person is read with 7 pages, whatever they
uploaded. Migration 0553 moves the pictures there. An empty picture moves too: it means the person chose to have none,
which is not the same as never having chosen.

Such a migration writes much of the database a second time, and that needs disk an ordinary one doesn't. The new copy goes
to SQLite's log, and from there into the file, while the old copy still holds its pages. So it takes twice what it moves.
A disk that fills half-way leaves the database between two releases, where neither opens it. So:

- `bulkMoves` (`internal/platform/storage/migrate_bulk.go`) lists each migration that moves much, with the query that
  measures it. A start adds up the pending ones and the snapshot it is about to take, and refuses before the snapshot when
  the disk has no room. The error says what is moved, what it takes and what is free. Nothing has changed then, so the
  release from before still starts. A rehearsal (ADR 0326) checks the same for its copy. Where the free space can't be
  read, or reads as none, as on some mounts, the start says so in the log and goes on.
- From 64 MB on, a move is named in the log and on the page a starting server shows (ADR 0327), before it runs.
- It stays one migration in one transaction, like every other. A kill at any moment leaves the pictures all in one place or
  all in the other, and the next start carries on.

Rejected: keeping the column, emptied, for an older release. An older release refuses a newer schema anyway, and a second
place for the picture would sooner or later be read. Going back means the snapshot, as for every migration (ADR 0326).

Rejected: storing pictures as attachments. An attachment belongs to a doc, ticket, conversation or memory and is read with
the rights to it, and a picture has none of these.

Rejected: moving the rows in batches after the server is up. Every read of a person would have to look in two places until
the last batch, to save a start well under a second for the pictures of a few hundred people.

Decided: 2026-12-22
