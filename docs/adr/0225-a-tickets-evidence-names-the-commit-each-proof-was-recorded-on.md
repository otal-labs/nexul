# A ticket's evidence names the commit each proof was recorded on

Builds on ADRs 0218 and 0219.

Amended 2026-12-25: a push moves the head by itself, so evidence no longer waits for a check run to go stale. GitHub's
`synchronize` delivery, and a connected host's, becomes `git.pr_synchronized`; the review record drops the checks of any other
commit, every ticket link takes the new head, and `review.checks_changed` goes out with `none`. A move counts only when the
host's time of it is later than the one kept, or, in the same second, when it goes on from the head kept, so a repeated or late
delivery changes nothing. A check run on another commit than the head asks the host which one is current. When a repository is
attached and when the server starts, the open linked pull requests on GitHub are read for pushes no webhook brought. After a
forced push back to an older commit its earlier checks are not read again, so it shows none until one runs.

A reviewer deciding whether an agent's pull request deserves a merge had to gather the proof by hand: the checks on
GitHub, the test result and its screenshot in the ticket's thread, the agent's note in the Notes tab. Nothing said
whether that proof was about the code now on the pull request or about a commit pushed over since.

Decision: a ticket reads one evidence block, through the tickets use-case and its read rule: each live linked pull
request's check state on its newest commit (ADR 0218), the newest test result, and the newest note an agent left on its
thread. A test result and a note are recorded in `ticket_evidence` when they happen, by a tickets consumer of
`ticket.test_passed`, `ticket.test_failed` and `chat.message.created`, with the heads of the ticket's pull requests at
that moment. Reading compares those heads with the heads now: a result or note recorded on other heads is stale. The
block is proven when every live pull request's checks pass and the newest test passed and the newest note were both
recorded on the current heads. `GET /api/tickets/{id}/evidence` and `evidence` on `ticket_get` return it; `GET
/api/tickets/evidence?project_id=` names a board's proven tickets for the card marker. A recorded result or note, and
every `review.checks_changed`, publish `ticket.evidence_changed` naming the ticket, which the browser follows.

- **Required for proven: all three.** Checks passing on every live pull request, a passed newest test, and a note, all
  on the current heads. A pull request with no checks is never proven, nor one whose runs all finished skipped or
  neutral: GitHub merges it, but nothing ran, so the block reads it as no checks.
- **A test result carries its heads.** `TestPass` and `TestFail` read the heads when the result is made and put them on
  `ticket.test_*` as `heads`, so a retried or replayed event never lands on a later commit. A note's event carries none,
  so a note is recorded on the heads when its event is handled.
- **Evidence ages by commit, not by time.** A pull request's head is the commit of its mirrored check runs, or the one its
  ticket link holds when it has none, which each push moves.
- **The stale signal is the checks event.** `review.checks_changed` now also publishes when the head moves with the
  state unchanged, such as pending to pending on a new commit, and carries the new head. The tickets consumer turns it
  into `ticket.evidence_changed` for each linked ticket. So does a pull request linked, unlinked or closed, and a
  message deleted on a ticket's thread, since each changes what the block reads.
- **On the ticket, not the pull request.** A ticket can have several pull requests, and the test result and note are
  about the ticket. The checks shown under a ticket are read under the ticket's rule, as its pull request links are.
- **Who attaches evidence: what already exists.** A test result from anyone who may test the ticket (with the
  screenshots it carries, as attachments of the ticket), and a note from an agent run. No new upload path, so the
  attachment limits that already hold apply.
- **Backfill.** Test results and notes already on ticket threads are recorded from their messages, with no heads, so
  they show as stale on a ticket that has a pull request. A result is matched case-sensitively on its first line against
  every heading the testing step has written for the message's author: a person's `Passed by alice` (with ` on` and its
  address) and `Test failed`, and an agent's `Passed by Nexul · from alice` and `Test failed by Nexul · from alice`
  (`· for` in older ones), with or without the Verified by AI mark.
- **Bounded reads.** A ticket's evidence is the ticket, its pull request links, its review records and their runs, and
  its newest test and note: the same statements however many pull requests and notes it has; a board's proven set is
  one read of the project's newest evidence plus the same three reads for its candidates.

Known limit: one agent run can supply all three proofs.

The cost: a row per test result and per note, and an evidence event per check state or head change on a linked pull
request. `ticket_get`'s description fits the MCP budget without raising it.

Rejected: reading the thread's messages for the newest result on each read, which cannot say which commit it was made
on; ageing evidence by time since the last push, which no event records without a provider call; and a card marker read
per card, which would cost a request per ticket on a big board.

Decided 2026-12-10.
