# A review play posts one advisory comment per pull request head

The run that builds a ticket also decides its pull request is fine. A second run that did not write it catches some of
what a person otherwise catches late, but nothing pinned such a run to the commit it read or let it write back to the
pull request.

Decision: a built-in ticket play, Review with AI (`review-with-ai`), shows on tickets in a review column. Its run is told
each open pull request linked to the ticket with the head commit and base branch its git host reports at launch, and
posts its review with `ticket_review_report` (MCP) or `POST /api/tickets/{id}/reviews` (HTTP), both over
`tickets.Service.ReviewPR`. The use-case reads each linked pull request whose repository the caller may read from its
git host again, finds the open one whose head is the `head_sha` the review names, and posts the body as one issue
comment through Nexul's own git connection, the GitHub App when it has a key and the connector otherwise, never the
caller's computer sign-in. Before posting it reserves the head in `ticket_pr_reviews`, keyed by the pull request and the
head, in its own transaction; a failed comment releases the reservation, and a posted one fills in the comment's URL
and publishes `ticket.review_posted` in one transaction.

- **Refused once the head moved.** A `head_sha` that names no open linked pull request's current head, a closed or
  merged pull request, and a head already in the ledger are conflicts and post nothing. A host that cannot be read
  refuses too: the head stored at link time is whatever the linker sent, so posting never trusts it, though the run's
  prompt falls back to it. A newer commit is reviewed only by starting the play again, by hand or from its auto play.
- **Reserved before posting.** Two reviews of one head at once, or a retry after a write that failed, would otherwise
  both post. If recording the posted comment fails, the reservation stays and the head reads as reviewed.
- **Advisory.** The comment opens with "Advisory review" and the commit it read; it is never a required check, a
  GitHub review state, or an approval, so it cannot block or unblock a merge.
- **Read-only by instruction.** The run uses the person's computer, whose git credentials Nexul does not hold, so "never
  push, merge or move the ticket" is in its instructions; the only write Nexul gives it is the one comment.
- **Who may post.** `tickets:write` on the ticket, since its run speaks for the ticket, and `repos:read` on the
  repository, so a person who cannot read the code cannot have Nexul comment on it.
- **Auto play off.** It is seeded switched off: a ticket entering review with a linked pull request runs it on the
  computer of whoever moved the card. That is the moment Fix with AI reaches after it links its pull request.
- **Same model.** The run uses the play's own computer and model settings; a different model than the author's is
  left for later.

The cost: a provider read per open linked pull request when a review run starts and again when it posts, one comment
per head, and 760 characters of tool text, which raises the `advertisedBudget` from 204,200 to 205,000.

Rejected: posting with `gh` from the run's computer, which signs the review as the same person whose run opened the
pull request and leaves the head check to the agent; a `review_pr` field on `ticket_update`, which would take that
tool's "only touches Nexul" hint away from every ticket update; and keeping the review on the code review record,
whose only writer is the git provider's webhook (ADR 0034).

Decided 2026-12-09.
