# Merging a duplicate closes its GitHub issue, and un-merging opens only what the merge closed

A merge (ADR 0265) closed the duplicate with no status change, so its synced GitHub issue (ADR 0200) stayed open, and new
comments on it landed in an emptied thread.

Decision: merging a ticket whose issue syncs leaves a comment on that issue and closes it as a duplicate. Un-merging
opens it again, but only when Nexul closed it and nobody has changed its state since. Comments are not copied across.

- **What the comment may name.** Who reads an issue is not who reads a ticket. The comment names the kept ticket's issue
  only in the same repository, or in one attached to the same project that GitHub says is public. In every other case,
  including when GitHub doesn't answer, it reads "Closed as a duplicate." It never names a ticket.
- **Once.** `github_issue_merges` holds one row per merged ticket with an issue, kept until the un-merge is done. It
  records that a comment and a close were tried before each is sent. A retry looks for the comment by its hidden marker,
  and knows a close whose answer was lost by the App being who closed the issue. An issue open again counts as
  reopened by someone only if GitHub didn't call it reopened when the close was first sent, since it goes on saying so. The event only wakes the work, which
  reads whether the ticket is merged now, so a redelivered or late event writes nothing. In a chain of merges each ticket
  closes its own issue once, naming the ticket it went into.
- **Whose close it is.** The row keeps GitHub's `closed_at`. The same time on un-merge means the state is as Nexul left
  it. Any other leaves the issue closed with a note on the ticket. New comments or labels are not a change of state.
- **Edits leave the state alone.** An edit of a ticket writes all its fields to the issue, open or closed included. While
  the row exists that write leaves the state out; otherwise renaming an un-merged ticket would reopen an issue someone
  closed on purpose. It ends when the ticket is done or the issue is open again.
- **Permission.** The right to merge is what counts: the App writes, as all of issue sync does. Nothing is written where
  the sync is off or the issue paused, and an issue closed before the merge gets no comment.
- **Refusals.** A rate limit or an outage is retried as other issue writes are. On a refusal the merge holds and the
  duplicate's thread says the issue is still open. An un-merge that can't be written leaves the issue's state alone from then
  on, since nobody could look whether someone had changed it. GitHub also says "not found" of a repository the App was taken off, so that
  keeps the issue's link too: the sync goes on once access is back.
- **A done ticket keeps its issue closed.** When the ticket is done by the time an un-merge is carried out, the issue stays
  closed.

Tickets merged before this have no row, so their issues stay as they are and un-merging them writes nothing.

Rejected: closing inside the merge's own write, which would make a merge wait on GitHub; and comparing `updated_at` to
tell whether anyone touched the issue, which a single "thanks" would change.

Decided 2026-12-22.
