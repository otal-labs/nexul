# A pull request's checks are mirrored on its review record

Amends ADR 0034.

A run that builds a ticket counted as finished when the agent said it ran the tests. Nexul received nothing from the
repository's own CI: the webhook did not subscribe to check runs, and a review record held only its review state. So a
play could not wait on the checks, a person could not see them on the ticket, and nothing could count how often a run's
pull request went green.

Decision: the repository webhook subscribes to `check_run`, and each delivery becomes `git.check_run`, carrying the run's
id, name, commit, status, conclusion, link and the numbers of the pull requests GitHub matched to it. The review record
of each of those pull requests keeps the newest run of each name on the newest commit, in `code_review_checks`, and
reads one state from them: `none` with no runs, `pending` while any run has not completed, `failing` when any completed
run failed, was cancelled, timed out or needs action, otherwise `passing`. A change of that state publishes
`review.checks_changed` with the review in the same transaction. `ticket_get` and `/api/reviews` return the state and the
runs, and the ticket's Reviews section shows them.

- **Newest commit wins by run id.** GitHub's run ids only grow, so the run with the highest id names the newest commit;
  runs on any other commit drop out, and a late delivery for an older run or commit changes nothing.
- **Only `created` and `completed`.** A repository webhook receives no other check run actions, so a run's in-progress
  step reads as pending until it completes.
- **The App asks for Checks: Read.** A new App gets it from its manifest; an older one is given it on GitHub, and each
  installation lists `checks` among its missing permissions until its owner accepts, as ADR 0199 did for Issues.

The cost: a row per check name per open pull request, rewritten on every delivery for it, and an outbox row per check
run delivery. A pull request from a fork gets no checks, since GitHub matches no pull request to a fork's run; commit
statuses (the older status API some CI services use) are not read.

Rejected: reading the checks from GitHub on each `ticket_get`, which costs a provider call per pull request on every
read and gives no event for a play or automation to wait on; and keeping check suites instead of runs, whose repository
webhook sends only `completed`, so nothing could read as pending.

Decided 2026-12-09.
