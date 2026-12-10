# A resolved error group regresses once per deploy after its fix

Amends ADR 0226.

ADR 0226 left a resolved group counting events and nothing more, so a fixed error that came back after a deploy looked
the same as one still draining from the old build. The person on call then guessed which deploy brought it back.
Nexul already holds each stack's deploys, with the commit each one built and when it went healthy.

Decision: error tracking names deploys only from the server's own records and clock. The deploy live at a moment is the
stack's newest deploy that had gone healthy by then. The release or commit an SDK sends is never used to pick it.

- **First seen.** A new group records the deploy live when its first event arrived, and its ticket says so with that
  deploy's commit. The lookup runs only on the path that already inserts a group.
- **Regressed.** A resolved group records when it was resolved. Its next event, under a deploy that went healthy after
  that, regresses it: the group reopens and records that deploy, `error.regressed` goes out with the deploy and its
  commit, and its ticket moves from a done column back to the project's first column. The move is made as the "Error
  tracking" automation, into the column new tickets land in. A comment names the deploy and its commit as the suspect.
  An event under the deploy the group was resolved in only counts, as the fix isn't live yet.
- **Once per deploy per group.** The reopen is one conditional update, on a resolved group not already regressed under
  that deploy, so racing events reopen it once. A group resolved again under the same deploy waits for the next one. A
  regression opens no ticket and writes nothing on a plain repeat. The only added per-event work is one read of the
  stack's healthy deploys, for an event on a resolved group, served by `idx_deploys_stack_healthy`. The bounds of ADR
  0226 are unchanged, so at most one reopen per group per deploy, and the groups are capped already.
- **The suspect is a commit, not a range.** Nexul stores the commit a deploy built, not the commits between it and the
  deploy before, nor their authors. The comment says so and points to the stack's deploy list to compare the two. Crash
  and error-rate tickets end with the same line: the last deploy live before the episode started, and its commit.
- **No separate cap on reopens.** A reopen only hits a group a member resolved, at most once per group per deploy a
  person made, and rides on the ingest limit of 120 events a minute per DSN, so 500 reopens take at least about four
  minutes.
- **A live time that stays put.** A deploy's `updated_at` marks when it went healthy, so a redelivered
  `deploy.status_changed` for a deploy already in that status no longer rewrites its commit and address, which moved it.
- **Upgrade.** Groups already resolved are stamped resolved at the upgrade, so only a later deploy regresses them.

The cost: a reopened ticket notifies its developer and tester, as any move does, and an auto play waiting on the
first column's stage can start; a DSN holder can cause that at most once per group per deploy someone made.

Rejected: a new ticket per regression, which would let a DSN open tickets past the hourly cap; reading the SDK's
`release` as the deploy, which anyone holding the DSN can claim; and asking GitHub for the commit's author on every
regression, which needs the repository's connector on the ingest path and maps GitHub logins to members. That is left
for later.

Decided 2026-12-10.
