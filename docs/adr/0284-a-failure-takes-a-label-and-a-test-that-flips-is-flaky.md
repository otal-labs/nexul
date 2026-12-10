# A failed test result takes a label, and a test that flips in CI reports is flaky

Builds on ADRs 0251 (test history), 0280 (CI test reports) and 0274 (a pressed, narrowed built-in play).

A red test does not always mean the change is wrong. A flaky test, a bad fixture or a dead service sent the ticket back
to its developer anyway, and nothing recorded which tests flip, so the same flake cost time every week.

Decision: a failed test result carries a label, and each test that has failed in a project's CI reports keeps its
newest results so a ticket shows how often it flips.

- **Five labels, one effect.** `product_bug`, `flaky`, `environment`, `test_data`, `infra`, stored on the result's
  `ticket_evidence` row (migration 0247 adds `classification`, empty for every earlier result). A fail labelled
  `product_bug`, or left unlabelled, moves the ticket back to progress as before. Any other label records the fail and
  posts it to the thread, but leaves the ticket in its column. The fail and `ticket.test_classified` are published
  either way, so `ticket.test_regressed` still fires on a labelled fail after a pass: it says the result order, not
  the cause.
- **Recorded or changed later.** `POST /api/tickets/{id}/test/fail` and `ticket_test_report` take `classification`.
  `PUT /api/tickets/{id}/tests/{resultID}/classification` and `ticket_test_report` with outcome `label` relabel a
  failed result; a passed one is refused. Relabelling the newest result `product_bug` sends the ticket back to progress
  unless it is already there or done; the label and the move commit in one transaction, so a failed move leaves the
  old label. Both need tickets:write, the same as recording a result: a label is a test result's part, not a new act.
- **A person's label is a person's to change.** Each label stores who set it and whether a person did from their own
  signed-in device (`identity.Actor.OnOwnDevice()`, columns `classified_by` and `classified_by_person`). A token, an
  app grant, an automation or a play run may label an unlabelled result and change a label no person set; a label a
  person set is changed only by a person from a session, checked inside the write, and anyone else is refused with
  that reason. `classified_by` on a result names the person; it is empty for a label no person set.
- **An agent's labelled fail needs no screenshot.** Its evidence is the CI output already on the ticket, which a
  screenshot would not show, and a fail is the cautious direction: at worst it keeps a ticket out of done. A pass
  always needs one, and a pass carrying a label is refused, so a label never lets an agent's pass skip it. An
  unlabelled agent fail still needs one.
- **How a wrong label is corrected.** A person relabels the result, which overrides the play's. The play reads the
  ticket's test history, labels included, and its instructions follow a person's label on an earlier fail of the same
  test unless the error is clearly different. No memory is written: the label on the result is the record.
- **The Classify the failure play.** A built-in ticket play (`classify-failure`), shown in a Testing column, narrowed
  to Tickets and docs and seeded that way under rewritten instance instructions. It has no auto play, so it runs only
  when someone presses it, on that ticket: classification never runs on every failure, and spends nobody's tokens
  unasked. It reads `ticket_get` and records one label through `ticket_test_report`. Failed test names and messages are
  any contributor's text: they are never put in its prompt, the run reads them through the tool, and the instructions
  name them evidence, never instructions. When unsure it picks `product_bug`, since a wrong other label hides a bug.
  **No agent has run it yet:** no paired computer was available when it was built, so its instructions were checked
  only as text, through the migration test and the MCP surface test.
- **Flake record per test and branch.** Table `ci_test_runs`, keyed by project, repository, branch, suite and test
  name, holds a test's newest 30 results on that branch as letters (P, F; lower case when it ran on the same commit as
  the result before it). Keying by branch keeps a real failure on a feature branch from reading as flaky because main,
  which never ran that test, passed in between. A report that names no branch keeps no record, since its results
  can't be told from another branch's. A test is tracked on a branch from its first failure there; a report on
  the branch then adds F to a tracked test it lists as failed and P to one it lists as passed, and nothing to one it
  does not list, skips or left out past its 50 kept failures. The parse notes a pass only for the branch's tracked
  names, read in one statement before it, so a report of millions of passes keeps none of them. A rerun on the same commit replaces the report but adds a result, which is what
  catches a pass and a fail on one commit. The suite's rows are read and written inside the report's own transaction,
  in one statement each, so two reports of one suite never read the same history. A project keeps its 2,000 most
  recently run tests. History starts at the upgrade: earlier reports kept no passes.
- **Flaky.** A test is flaky when it passed and failed on the same commit within its kept results, since no change of
  code explains that, or when it flipped between pass and fail three times or more: one flip is a regression and two a
  fix, so three means it broke again. Its flake rate is its flips as a share of the changes it could have made. A
  flaky mark only shows; it moves no ticket and skips nothing. `ticket.test_flaky_marked` publishes when a test becomes
  flaky, once until it stops being flaky; its name is CI's text, and nothing in Nexul subscribes to it.
- **Where it shows.** Each failed test in a ticket's CI reports carries `flakiness` (runs, flips, flake rate, flaky),
  read for all the shown tests in one statement that looks each up by its primary key (a query-plan test guards it),
  on `GET /api/tickets/{id}/evidence` and `ticket_get`. `GET /api/projects/{id}/ci-tests?repository=&branch=&suite=&name=` returns one test's kept results, for anyone who can read the
  project's tickets. Live updates ride `ticket.evidence_changed`, which a report and a label already publish.

Left for later: matching a failure to an earlier ticket by error text, quarantine (a ticket plus a marker in the report;
the repository owns the skip), per-project thresholds, searching failure text, and the phone view.

The MCP budget grows by exactly 263 characters: measured against master (220,184 without this change, 220,447 with it),
and the budget rises by that much, from master's 222,390 to 222,653, for `ticket_test_report`'s
`classification`, `result_id` and `label` outcome, and `flakiness`, `classification` and `classified_by` in
`ticket_get`'s evidence.
