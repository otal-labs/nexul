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

Not covered: a doc frame still reads the doc's rule chain once per connected person, because that one read mixes
where the doc lives with what the person holds.

Rejected: a time-based memo, which would let a person keep receiving frames for a while after losing access.

Decided 2026-12-10.
