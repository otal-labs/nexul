# CI sends test reports with a project's token, and a ticket shows them as evidence

Builds on ADRs 0218, 0225 and 0251.

A ticket showed its pull requests' check runs as passing or failing (ADR 0218), but not what ran: a tester or agent
could not tell how many tests passed, which ones failed, or whether a green check hid a suite that skipped everything.
The counts live in CI's own output.

Decision: a project can take test reports from its CI. A report is a CTRF JSON file (the common format Playwright,
Vitest, Jest and Go reporters emit), sent to `POST /api/ci-reports` with the project's report token as a bearer token
and query fields naming the `repository` (owner/name), the full `commit` SHA, and optionally the `branch`, the `suite`
and a `run_url`. The server keeps each suite's counts and
its failed tests, and a ticket's evidence block shows each suite's newest report on its live pull requests' heads and
on its linked branches.

- **Uploaded, not read from check runs.** The webhook's check run output is free text in whatever shape each reporter
  writes, with no fixed counts, and its annotations cost a call to GitHub per run. A CTRF report has the counts in a
  fixed place, and any CI can send one, not only GitHub's.
- **Off until a person turns it on.** A project starts with no token and the route answers 401 for it. Someone with
  projects:write turns reports on under the project's Settings → Repositories, which mints the token and shows it once;
  only its SHA-256 is kept, and its `nxci_` prefix is one the trail mask hides (ADR 0267). Turning them off deletes it, so off and on again gives a new one. As with a heartbeat's URL
  (ADR 0240), minting is refused to a personal access token, an app's grant, an automation and someone viewing as
  another member: the token outlives any of their access. Turning off is open to any of them on the HTTP API. No MCP
  tool sees or switches it: the tools' text is at its budget, and an agent needs only to read the reports.
- **One token per project.** A report names its repository; a project with several repositories sends them all with
  the one token. A report lands only on tickets of the token's project, so a token never reaches another project's.
- **Counts and failures only.** Per report: tests, passed, failed, skipped, pending, other, the run's duration, and up to
  50 failed tests' names (300 characters) and messages (1,000). Passes, traces, logs, stdout and attachments are never
  kept. A report that is not one JSON document, lacks a count, or names no repository, full commit SHA or suite is
  refused whole with the reason.
- **A report costs one test's memory.** A body is at most 10 MiB, read as a stream: `results.tests` is walked token by
  token into one reused element, and every field Nexul never reads is skipped token by token, never held whole. A 10
  MiB report of 3.5 million empty tests allocates about 64 KiB in all; the guard test fails above 4 MiB. The server
  parses two reports at once, and the next waits up to five seconds, then gets 429. Before its token is read, each
  client address may send one report a second with a burst of 20, so a stranger's 401s are bounded too; past its token,
  a project takes two a second with a burst of 10.
- **Where it lands comes from the workflow, never the report.** The repository, commit, branch and run link come from
  the query alone. The report file is written by the tests, and a pull request can change its tests, so a field in the
  file could aim the report at another ticket of the project or the link at another site. A request without a
  repository and commit is refused before its body is read, and the ticket shows the run link's host beside it.
- **Stranger-written text, shown as such.** A test's name and message come from code any contributor wrote, forks
  included. They are stored with control and format characters stripped (direction overrides and zero-width spaces
  among them), shown as escaped plain text, never as markdown, never put in a prompt Nexul writes, and they notify and
  mention nobody. `ticket_get` returns them as data in its evidence, cut for an agent's context: at most ten reports,
  each with its counts, its first five failed tests and `more_failed` counting the rest, as the web shows.
- **Evidence, never proof.** A report shows; it never counts toward `proven`, never moves the ticket and never starts a
  play. The check run's conclusion stays what proves CI passed (ADR 0225).
- **Newest per suite, stale by head.** A later report for the same repository, commit and suite replaces the earlier
  one. A ticket shows, for each repository and suite, the newest report on one of its live pull requests' heads, and
  only when there is none the newest on one of its linked branches, so an older commit's run that finished later never
  hides the head's own. One whose commit is not a head now reads as on an older commit; a branch with no pull request
  yet shows its newest report as current.
- **Bounded rows.** A project keeps its newest 500 reports, the oldest deleted with each new one; deleting the project
  deletes them. A ticket's read is one statement of at most 100 rows beside the evidence block's own, and the board
  reads none.
- **Live.** A report publishes `ticket.evidence_changed` with cause `report` for each ticket of the project it lands on:
  those with a live pull request whose head is its commit (its mirrored check runs' commit, else the one it was linked
  at), matched exactly in SQL so no cap on a busy repository drops one, and those with its branch linked. The web
  refetches only that ticket's evidence for it: a report moves no lane and changes no proven mark.

Answers to the feature's open questions: summaries and failed tests only, no row per test; a report on a branch with no
pull request reaches the tickets that have the branch linked; one token per project; a failing report only shows; and
no attachments, so no retention for them, while reports are pruned by count rather than by a setting.

Left for later: a mark on the board card, the report on `pull_request_get` and as a check on the pull request, traces
and screenshots, searching failed test names, matching a report by stack, and a phone view.

The cost: two tables, a row per suite per commit up to 500 per project, and an evidence event per matching ticket per
report. `ticket_get`'s description grows by a few words, within the MCP budget.

Rejected: reading check run output and annotations from GitHub, which gives no fixed counts and costs a provider call per
run; JUnit XML, which needs an XML parser on a public route and reads the same counts CTRF already carries; and a
personal access token for CI, which would carry a person's whole access into every CI job.

Decided 2026-12-10.
