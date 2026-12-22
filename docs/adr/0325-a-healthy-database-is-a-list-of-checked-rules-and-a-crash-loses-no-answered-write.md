# A healthy database is a list of checked rules, and a crash loses no answered write

SQLite enforces keys, uniqueness and checks, but much of what Nexul relies on it cannot state: ids stored in JSON or
in a type-and-id pair, a ticket's column belonging to its own project, positions unique within a list, a run that
ended having an end time, the search index holding each ticket and doc once. Those rules lived only in the code that
writes them, so nothing noticed when a path broke one. Two people reordering one column left two cards on one slot,
and a ticket moved to another project kept its old project's column and showed on no board.

`internal/platform/storage/invariants.sql` is now the list. Each rule is one statement, with a name and a one-line
why, that returns the key of every row breaking it. `storage.CheckInvariants` runs them all plus two rules read off
the schema itself: every `INTEGER *_at` column holds 0 or a time between 1970 and 9999, and every column that
defaults to JSON holds JSON or a sealed value. They are read-only and cheap: an index walk or one scan each, all of
them in under two seconds on a 1.7 GB instance. The groups:

- **Positions**: unique within their list (board cell, columns, lanes, ticket types, projects). Gaps are allowed, so
  a ticket leaving a cell does not renumber the rest. A slot already taken pushes the occupant down (reorders) or
  sends the newcomer to the end (creates).
- **Same scope**: a ticket's column, lane and type, a doc's folder, a member's role, a release's tickets, a sub-ticket
  and its parent all belong to the same project or workspace.
- **Derived data**: both search indexes hold each source row once and nothing else, a note's index row only while
  the note is live, the newest description version is the body, a memory's current version is in its history,
  and a live editing session covers every update.
- **State machines**: a run, job, backup or decision is in a known state with the columns that state needs, and
  every interval ends after it starts.
- **References by convention**: rules on resources, ids in JSON lists and dead letters point at what exists and
  agree with it.
- **Singletons and the whole instance**: one row per settings table. Marked `-- scope: instance`: an active owner per
  workspace and instance, and a backlog column and default folder per project. Those last hold only for a world built
  through the use-cases, so a test's partial world skips them.

Where it runs: every test database the shared helper (`testutil/migrated`) hands out is checked when the test ends,
and the test fails on a violation. A change that breaks a rule is caught in the test that made it. The crash harness
checks after every restart, and a real instance can be checked with `storage.CheckInvariants` on a read-only open.
A rule that is wrong is fixed in the file; a violation in real data is repaired by a migration that only corrects.

**The durability promise**, held by `server/crashtest` (`NEXUL_CRASH=1`). It kills the real server with SIGKILL at
random instants while twenty clients write, inside each migration of an upgrade, during the pre-upgrade snapshot,
past the WAL checkpoint size, and with the file size capped as a full disk would cap it. After each kill:

- the server starts, `integrity_check` and `foreign_key_check` pass, and every rule above holds;
- every write the server answered with 2xx is there. Under `synchronous=NORMAL` in WAL mode the commit is in the WAL
  before the answer, so a killed process loses nothing. A power cut may lose the last few commits, but never leaves
  a half-written one;
- a write is one transaction with the events it announces, so a ticket, doc or message is never there without its
  event, and an unanswered write is there whole or not at all;
- the outbox delivers every committed event after the restart, at least once per handler. Handlers skip an event id
  they have already processed. A handler that keeps failing, its own timeouts included, ends in dead letters,
  and a dead letter is never also pending;
- a migration, its Go step and its `schema_migrations` row commit together, so a killed upgrade resumes at the
  migration it was in;
- attachments live in the database, so there is no file store to fall out of step with its rows.
