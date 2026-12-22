# What a person holds stays memoised until a commit writes it

Amends ADR 0135.

ADR 0135 drops every memoised access answer at the next commit anywhere, and names the cost: a busy instance clears
the live hub's memo often and pays the reads again. Every live frame follows the commit that caused it, so on an
instance with any writes the hub's memo was empty for every frame, and each frame read the roles and rules of every
connected person again: three statements a person for a ticket frame. With 500 people connected and a steady mix of
writes, frames queued behind those reads, reached their sockets more than ten seconds late, and sockets that fell 64
frames behind were dropped.

Decision: the memo keeps two kinds of answer under two fences.

- **What a person holds** (their memberships, their roles and those roles' permissions, the rules naming them or a
  role) is dropped only by a commit that writes one of the tables it is read from, `storage.AccessPeopleWrites`:
  `workspace_members`, `member_roles`, `roles`, `permission_overwrites` and `workspaces`. The storage serializer
  already records the tables each transaction writes, rows changed by triggers and foreign-key cascades included, so
  no write path has to remember to invalidate anything.
- **Where things live** (a doc's project and folder chain with the rules on it, a channel's, stack's or project's
  workspace, the machine list) is still dropped at the next commit anywhere.

A change to a grant, role, membership or project listing still takes effect on the very next check, as before. A
ticket, message or doc edit no longer makes the next frame read everyone's roles again: two frames after an edit cost
the same statements for one reader as for twenty.

A guard holds the table list to the queries: every read kept under the people fence runs against a database that
records the tables its statements read, and a table outside the list fails the test.

Three things follow from an answer now outliving most commits.

- **No write may commit past the serializer.** The store's own `Queries` refuse a statement run with `ExecContext`
  outside a transaction, so a generated write can only run in one of the serializer's. A generated statement that
  returns rows runs as a query, which is let through, so a test compiles every generated statement under SQLite's
  authorizer and fails if one that returns rows writes a membership, a role or a rule, by itself, by a trigger or by
  a foreign key's cascade. Hand-written statements run with `Exec` only inside a transaction, in a migration (which
  runs before the server serves) or as one of two named file copies. A restore replaces the database file at the next
  start, when no memo exists.
- **A commit reaches the checks before any loop.** What an access check keeps or holds waits on `Store.Commits` or
  `Store.FenceOn`, which wake before every `Store.CommitsTo`, so the outbox relay never sends a commit's live frame
  against an answer from before it because it happened to wake first.
- **The live hub's memo is bounded.** It drops a person's answers when their last socket closes, so it holds only the
  people connected, and drops every answer about people past 200,000 of them.
- **A sign-in that ended closes its live socket.** A socket is checked when it opens, and the audience's rules never
  read the account's state, the session or the token, so a disabled account's open socket, a signed-out session's and
  a revoked token's kept receiving every frame their roles allowed. Before each frame the hub now asks, after a commit
  that updated or deleted a row of `users`, `sessions` or `personal_access_tokens` and only then, which of the open
  sockets' sessions and tokens still sign their person in (one statement for all of them), and closes the rest before
  the frame is sent. A read that fails closes every socket: a browser reconnects and signs in again.

Not covered: a doc frame still reads the doc's rule chain once per connected person, because that one read mixes
where the doc lives with what the person holds.

Amended by ADR 0331: every open socket, not only the live one, is asked again, and one whose session runs out is closed
at that moment.

Rejected: a time-based memo, which would let a person keep receiving frames for a while after losing access; and
checking the account, session and token on every frame for every socket, which is the cost this decision removes.

Decided 2026-12-10.
