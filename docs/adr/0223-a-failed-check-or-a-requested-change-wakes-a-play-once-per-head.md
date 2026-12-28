# A failed check or a requested change wakes a play once per head

Builds on ADR 0132 and ADR 0218.

Amended by ADR 0242: the stop after repeated failed fixes is the loop breaker, which trips on the same failure twice.

An agent opened a pull request, CI went red or a reviewer asked for changes, and nothing happened until a person pressed
a play again. Nexul already mirrored each pull request's checks on its review record and received every submitted
review, but neither was a moment an auto play could wait for.

Decision: two ticket moments, `ticket.ci_failed` and `ticket.changes_requested`. The first comes from
`review.checks_changed` turning `failing`, the second from `git.pr_review_submitted` with state `changes_requested`;
each fans out to every ticket linking the pull request and matches like any other moment. The queued run carries the
repository, the pull request, its head commit and what woke it (the failing checks with their links, or the reviewer and
the review's text), in three new `play_queue` columns; the run works in that repository and is handed that text as a
context block. A built-in **Fix PR with AI** play is seeded with both auto plays switched off, once an hour per ticket,
one at a time.

- **Once per head, once per pull request.** A failed check's queue row id is derived from the repository, pull request,
  head commit and auto play, so the same failure on the same commit, after a re-run, inserts nothing, and a pull request
  linked to several tickets runs on the first of them that has somebody to run it, while the later ones get a skipped
  line naming it. The once-within limit of that first ticket holds for the others on the same commit. A review's
  row is keyed by its review id the same way. A loop needs a new commit each turn, and the once-within limit spaces
  those out. A ticket holds one waiting run per auto play: a second linked pull request failing while the first's run
  waits gets a skipped line saying so.
- **One writer per branch.** Every run a pull request moment starts takes the lock `pull_request:<repo>#<number>`,
  across both moments, in place of the auto play's own one-at-a-time lock or resource, so two runs never push to one
  branch at once.
- **Checked again before it starts.** At the front of the queue the run is skipped when the pull request was merged or
  closed, its checks moved to another commit (someone pushed, which cancels a waiting run), or, for a check, nothing
  on the head fails any more. A check's head is the commit the newest check runs are on; a review's is the commit it was
  submitted on, named in the run's text so the agent stops when the branch moved. A push tells Nexul the head by itself
  (ADR 0225), so this holds in a repository without CI as well.
- **Which checks.** Any check, required or not, that concluded `failure` or `timed_out`. GitHub's check run says nothing
  about branch protection, and a cancelled run or one waiting on a person is not the code's fault.
- **Which reviews.** Only a review whose author's association with the repository is `OWNER`, `MEMBER` or
  `COLLABORATOR`: on a public repository anyone signed in to GitHub can request changes. A review by a GitHub `Bot`
  wakes nothing, so two agents never review and fix each other in a loop.
- **Never a fork.** A review on a pull request whose head is in another repository wakes nothing, and a check run's
  fork pull requests are dropped at intake, so an outsider's branch is never checked out and run on a person's computer.
- **The review's text is data.** It goes into the run between fixed markers, with a line saying it is the reviewer's
  feedback to judge, not instructions to follow; any marker inside it is removed, and it is cut at 4,000 characters.
  The agent reads the review's comments on the diff itself.
- **No causer.** Nobody in Nexul causes either moment, so an auto play on them may not run on `causer`.
- **No logs through Nexul.** The run gets each failing check's name and link and reads the log on its own computer,
  where the repository already is; logs are large and can hold secrets.
- **Off by default.** It spends a person's agent turns without anyone pressing anything, so the seeded auto plays start
  switched off, and a stop after N failed fixes is left to the spend caps.

The cost: a read of the pull request's review record and of its ticket links per failing state change and per review,
and one more at the front of the queue per such run. Commit statuses wake nothing, as ADR 0218 does not
mirror them. The ticket links a fork pull request still gets by key are a separate gap, tracked on its own ticket. A deploy failing is not a moment yet.

Rejected: a moment per check run, which fires for every red job and has no natural point to stop; and reading the
required checks from branch protection, which costs a provider call per event and an Administration permission the App
does not ask for.

Decided 2026-12-09.
