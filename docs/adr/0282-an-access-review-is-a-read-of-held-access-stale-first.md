# An access review is a read of held access, stale first

Builds on ADRs 0083, 0087 and 0249.

People leave, roles creep and tokens stay live, and nobody looks at the whole list until something goes wrong. Each
piece is stored already: accounts and their status, the roles each holds per workspace, sessions with their last
activity, and personal access tokens with their scope and last use. What was missing is one place that reads them
together and puts the ones nobody uses on top.

Decision: **Settings → Team → Review** and `GET /api/auth/access-review` page every account that isn't removed,
with its roles, its last sign-in and its live tokens, stale first.

- **Stale** is an active account with no sign-in and no token used for N days (one never seen counts from when
  it was made), or one holding a live token unused for N days (a never-used token counts from when it was made). An
  account used only through a token is not stale while that token is in use. N is 30 by default, the span of a monthly
  review; the page offers 30, 60 and 90, and the route takes 1 to 365. A disabled account can't sign in, so it is
  never stale. Signing out deletes a person's sessions, so a trigger keeps the last activity of each session that ends on
  the account (NEXUL-361): whichever path ends it, a person who signed out yesterday is not stale. Nothing older was
  kept, so an account signed out before that shows **No sign-in recorded** and counts from when it was made, as one that
  never signed in does.
- **A token is live** until it is revoked or expires. An MCP client's sign-in keeps an access token for an hour but its
  refresh token mints new ones for 30 days of idleness, so its grant counts as live while that refresh token would
  still be accepted: an idle app sign-in is exactly what a review must show.
- **A read for `accounts:read`**, the Owner, plus anyone given the Administrator template role in any workspace,
  checked in the use-case. No new permission. This widens who sees tokens: before, only a token's owner saw it; now
  every holder of `accounts:read` sees every person's token names, kinds, projects and last use across the instance,
  which is the point of a review. A token's name may name a machine or a client.
- **No secret.** A token shows its name, its kind (personal, computer, or an MCP client's sign-in), its project keys
  and its times, never its value or prefix. A run's own token is left out: it is revoked when its run ends (ADR 0228).
- **Removal stays with what exists.** Each row carries the existing Disable and Remove account actions. Nothing is
  revoked because it looks stale. Revoking one token stays its owner's act in their own Settings → Security, since no
  use-case lets anyone else revoke a person's token, and disabling the account stops all of them.
- **Fixed cost.** A page is five statements (people, their count, their roles, their tokens, the keys of the
  projects those tokens hold) whatever the number of people, tokens or projects, sorted and cut in SQL; a guard test counts them.
- **No MCP tool yet.** The MCP text budget is at its cap and agents already have `account_list`; reading another
  person's tokens over MCP would be new text and a new exposure, so it waits for a budget decision.

- **Other credentials, for the Owner alone (NEXUL-377).** `GET /api/auth/access-review/credentials` pages every live
  credential no person signs in with: integration tokens, automation tokens, unexpired doc share links on docs not in
  the trash, published folders, calendar feeds, notification destinations, CI report tokens, email bots and status
  pages, each with its place, its maker (a status page's last editor) and its last use where the instance records one
  (integration tokens, share links, CI reports, email bot posts). Stale is recorded use, or the making when never used,
  older than the window; a kind whose use isn't recorded is never stale. It is one statement, a union cut and counted
  in SQL. Unlike the people, it answers the instance Owner only: it names docs, folders, projects and channels of
  every workspace, which an Administrator of one workspace may not read. Each row links to the page that already
  removes its kind; nothing new removes anything.

- **What a closed account stops.** A credential that acts for a person works only while the account that made it is
  active: sessions, personal tokens, calendar feeds, bots and mail replies, and also integration and automation tokens,
  a project's CI report token, invitations and enrollment codes. Each is checked in the one query that looks the
  credential up, so no caller can skip it, and none is revoked, so it works again once the account is active. Public
  pages (share links, published folders, status pages) act for nobody and stay. What the account does by itself waits
  too: its scheduled messages (ADR 0207) and its booking page (ADR 0217). A guard test lists every credential
  column and fails on a new one until someone says which it is.

This is the first part of the doc's first version. It isn't a scheduled play that writes a review doc. Not covered
yet: a stored sign-off with reviewer and date, a monthly reminder to Owners, and export.
