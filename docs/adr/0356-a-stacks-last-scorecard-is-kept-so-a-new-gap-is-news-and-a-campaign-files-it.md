# A stack's last scorecard is kept, so a new gap is news and a campaign files it

ADR 0292 derives a stack's scorecard on every read and stores nothing. That left out three things: an event when a rule
starts failing, which needs to know that it passed before; campaigns, which file a ticket per failing stack; and paging,
since the filters ran in Go and in the browser.

Decision: keep only **what each stack failed at its last look** (`stack_scorecards`, migration 0317). The score a person
reads is still derived; this row exists to compare with.

- **When it looks.** On each event that can turn a rule (a stack made or changed, its ownership, runbooks or checks, a
  status page, a doc edited, trashed, restored or moved, a role changed), over the stacks that event names, and once as
  the server starts. A role's event names no stack, so it looks at them all in one statement. Nothing runs on a schedule.
- **What it says.** `stack.rule_failing`, once per rule that passed at the last look and fails now, written in the
  transaction that records the new state, on the condition that the old one still stands; a look that another one overtook
  starts over, so a rule only it saw fail is not lost. A stack's first look says
  nothing, so an upgrade and a new stack announce no gap that was always there.
- **Not backups.** They are one switch for the instance: an event per stack would be noise, and whether they are on is
  `instance:read`'s to know. The runbook rule here counts any live linked doc, not one reader's.
- **A campaign** is a project's switch for one rule, off until someone with `stacks:write` and `tickets:write` turns it
  on, which filing such a ticket by hand takes too, so no new permission. By hand a person files only for stacks they can
  open, and a rule can hide a stack from people who read the project's tickets, so a campaign files **only for stacks that
  everyone who reads those tickets can open**, asked per member as a runbook doc's link is (ADR 0230) and failing closed
  past 200 members. The page counts the ones left out among the stacks its viewer reads: a count over all would tell them
  that hidden ones exist. The switch and `stack.rule_failing` each wake a
  consumer that files a ticket for every failing stack in scope without an open one. The instance files it, so no auto
  play starts (ADR 0250). The play picked is named in the ticket's body for a person to press: a ticket carries no play
  of its own, and one that started runs by itself would spend the starter's tokens on every stack at once.
- **Paging.** The catalog and `stack_list` filter and page in SQL (ADR 0140), access in the statement. Which runbook docs
  the reader may open is read first, one row a project, and bound into the runbook rule. The filter's conditions and the
  row's facts are two statements over the same records; `TestCatalog_FiltersInSQLAsTheScorecardsRead` holds them to one
  answer. `GET /api/stacks/catalog` pages when asked with `limit` or `offset`; the phone reads it whole. `GET /api/stacks`
  stays whole for the topology canvas and the pickers.

Left out: closing a ticket when its stack passes (a person says it is done), a cap on a campaign's first tickets (the page
says how many before the switch), a score column on a stack list the web doesn't have, and campaigns on the phone.

Rejected: a schedule that looks at every stack (it is a poll), and storing the score for history (nobody asked to see one).

`campaign_update` is a new tool, mostly paid for by shortening the stack tools' text; `advertisedBudget` rises by the 520
characters left.

Decided 2026-12-22.
