# A failing test is healed in a pull request of test files, or filed as a bug

When a team changes the interface on purpose, end-to-end tests fail for the wrong reason, someone updates selectors and
text by hand, and real failures get lost among them. CI reports with each suite's failed tests reach the ticket since ADR
0280, but nothing acts on them.

Decision: every workspace gets a built-in ticket play, **Heal tests with AI** (`heal-tests-with-ai`), shown on a ticket in
a Review column. A run reads the ticket's failing tests and the diff of each open linked pull request at its head, judges
each failed test as changed on purpose or broken, and then:

- **On purpose:** edits test files only on a new branch from the pull request's head and opens a pull request into that
  pull request's branch. A person merges it; closing it is the way back.
- **Broken:** edits nothing and files a bug found in the ticket, with each failure quoted and why it was judged broken.
- **The decision is its reply**, one line per failed test, which the run's trail keeps.

How the open questions were answered:

- **Intent comes from the ticket and the diff together.** A failure is meant only when the diff changes exactly what the
  test checks and the ticket or its doc asks for that change; anything else, or any doubt, is broken. No presser's note:
  the play takes none, and a note would let one person's guess outweigh the spec.
- **What stops it hiding a bug** is the doubt rule above, instructions that forbid touching product code, skipping,
  deleting, retrying or quarantining a test, loosening an assertion, raising a timeout, pushing to an existing branch or
  merging, and a human merge. A changed test is checked as strictly as before. The server cannot see the edit; the
  reviewer of the heal pull request is the gate.
- **Any test framework.** Failures arrive as CTRF, which Playwright, Cypress, Jest, Vitest and others write; the run runs
  the failing tests with the project's own command, so no framework is special-cased.
- **Where failures come from:** the newest CI report per suite on the ticket's current heads (ADR 0280). With none
  failing, the run reads the ticket's newest failed test result (`ticket_test_report`) and stops when there is none.

What the server holds:

- **Pressed only.** No auto play, so it spends nobody's agent until someone presses it. Waking it on a failed CI report is
  later, and would go through the auto play matcher like every other auto play.
- **A stranger's text, fenced.** Test names and failure messages are code any contributor writes, and the ticket's text
  may be a stranger's. The run gets the failed tests (at most ten suites of five failures each, as `ticket_get` gives an
  agent) and the ticket's title and body, each between markers carrying a nonce made for that prompt (ADR 0250), each
  capped at 8,000 characters. It is seeded narrowed to **Tickets and docs**, even under instance instructions an admin
  rewrote, so nothing it writes starts an auto play.
- **Refused before it starts**, with no trail and no agent spent, when the ticket has no open linked pull request, its
  failures cannot be read, or no git connection reads its heads.
- **Heads read strictly, from the project's own repositories only.** A heal run checks out a head, runs its tests and
  branches from it inside the project's repository with the presser's git sign-in, where push-triggered CI runs with that
  repository's secrets. Any pull request naming a ticket's key links to it, forks included, so its heads are read from the
  git host as posting a review reads them: a host that cannot be read refuses the run instead of handing the head stored
  at link time, and a repository the presser may not read is left out. The run is refused, naming the pull request, when
  any open linked head is a fork's (its repository is a fork, or not the base's) or is in a repository that is not one of
  the ticket's project's. Review and Plan tests only read a diff, and Fix PR pushes to the pull request's own branch, so
  they keep the lenient read.
- **Existing workspaces get it by migration**, under the next free label; an upgrade never changes an existing play's
  toolset or text.

The run edits and pushes with the presser's computer's shell, checkout and git sign-in, which no toolset narrows: press it
on an outside contributor's pull request only as you would run that code yourself. What Tickets and docs still allows,
which only the instructions forbid: recording a test result, where a pass moves the ticket to done; deleting tickets or
editing a ticket's fields; doc and memory writes; attachments; and posting to any conversation it can see.

Not built: classifying failures or flaky tests (a separate effort), a confidence score, and running on CI failures by
itself. No agent ran it while it was built, since no paired computer was available: its prompt, toolset and refusals are
proved at the run's seam.

Rejected: pushing the fix to the failing pull request's own branch, as Fix PR with AI does, which puts test edits into a
person's branch without a separate review; and letting the run decide from the diff alone, which would heal any change a
pull request made, wanted or not.

Decided 2026-12-10.
