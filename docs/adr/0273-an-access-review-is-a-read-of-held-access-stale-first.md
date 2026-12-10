# An access review is a read of held access, stale first

Builds on ADRs 0083, 0087 and 0249.

People leave, roles creep and tokens stay live, and nobody looks at the whole list until something goes wrong. Each
piece is stored already: accounts and their status, the roles each holds per workspace, sessions with their last
activity, and personal access tokens with their scope and last use. What was missing is one place that reads them
together and puts the ones nobody uses on top.

Decision: **Settings → Team → Review** and `GET /api/auth/access-review` page every account that isn't removed,
with its roles, its last sign-in and its live tokens, stale first.

- **Stale** is an active account with no sign-in for N days (one that never signed in counts from when it was
  made), or one holding a live token unused for N days (a never-used token counts from when it was made). N is 30 by
  default, the span of a monthly review; the page offers 30, 60 and 90, and the route takes 1 to 365. A disabled
  account can't sign in, so it is never stale.
- **A read for `accounts:read`**, the permission that already lists every account (the Owner, plus the
  Administrator template role), checked in the use-case. No new permission.
- **No secret.** A token shows its name, its kind (personal, computer, or an MCP client's sign-in), its projects
  and its times, never its value or prefix. A run's own token is left out: it is revoked when its run ends (ADR 0228).
- **Removal stays with what exists.** Each row carries the existing Disable and Remove account actions. Nothing is
  revoked because it looks stale. Revoking one token stays its owner's act in their own Settings → Security, since no
  use-case lets anyone else revoke a person's token, and disabling the account stops all of them.
- **Fixed cost.** A page is four statements (people, their count, their roles, their tokens) whatever the number
  of people or tokens, sorted and cut in SQL; a guard test counts them.
- **No MCP tool yet.** The MCP text budget is at its cap and agents already have `account_list`; reading another
  person's tokens over MCP would be new text and a new exposure, so it waits for a budget decision.

This is the first part of the doc's first version. It isn't a scheduled play that writes a review doc. Not covered
yet: a stored sign-off with reviewer and date, a monthly reminder to Owners, export, and these credential kinds:
integration tokens, automation tokens, doc share links, published folders, calendar feeds, notification
destinations, CI report tokens and email bots.
