# A file's bytes are its table's last column, and the table was copied once to put them there

An attachment's bytes live in SQLite (ADR 0027), in the same row as its name, type and size. SQLite reaches a column by
walking through the ones stored before it. `uploaded_by` and `created_at` were stored after the bytes, so listing a
ticket's files walked through every byte of every file: 9,252 pages for a ticket with 256 files of 36 MB, for a list that
shows none of them.

`data` is now the last column, and the same list reads 36 pages. The rule for later: **no column goes after `data`.** A new
one that a list reads belongs in a table of its own, or in another copy of this one.

SQLite can't reorder columns in place, so migration 0554 copies the table, drops the old one and renames the copy, as
earlier rebuilds did (0032, 0077). The table's indexes and the triggers that keep notes searchable are made again in the
same transaction. A kill at any moment leaves the old table whole or the new one whole.

It takes free disk for twice the files, beside the copy every upgrade makes first: the log holds one copy, and the file
grows by another before the old one's pages are free. The start checks for it before it changes anything (ADR 0581). For
365 MB of files in a 1.4 GB database it took 3 seconds and 0.7 GB. A 1.4 GB
database of nothing but files took 17 seconds and 14 more to compact. The old copy's pages stay in the file for later writes to
use. When they are a quarter of it, the same start compacts the file (ADR 0326) if the disk has room for that too.

Rejected: an index on the listed columns. Each kind of owner needs one of its own, and a query of its own to use it, and
the next column a list shows would need all four again.

Rejected: the bytes in a table of their own. It gives the same list, but every read of a file, and the triggers, exports
and merges that name `attachments.data`, would have to change with it, for nothing more.

Rejected: files outside the database, for the reasons ADR 0027 gives.

Decided: 2026-12-22
