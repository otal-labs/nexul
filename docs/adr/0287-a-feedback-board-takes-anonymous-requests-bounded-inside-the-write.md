# A feedback board takes anonymous requests, bounded inside the write

A team that ships a product gets requests by mail, chat and calls and loses track of who asked for what. A public board
where users post and vote is how most teams collect and rank them. Nexul has no guests and no outbound sign-in mail
flow yet, so who may write, and how much, is the design.

Decision: a project can have one **feedback board** at `/pub/feedback/<address>`. It is a part of the doc's first
version: visitors are anonymous, and sign-in with an email link and mail on ship are left for later.

- **Anonymous, bounded by address.** Nobody signs in. A visitor is their client address as the public gate counts it
  (an IPv6 client by its /64, behind `NEXUL_TRUSTED_PROXIES` the forwarded one), stored only as an HMAC of the project
  and that address under the instance key, so the table names nobody and one visitor cannot be matched across boards.
  Each address gets one vote per request; per day it may post 3 requests, cast 50 votes and write 10 comments, and a
  board takes at most 100 requests, 1,000 votes and 300 comments a day. Every bound is counted in the same statement as the insert
  (`INSERT … SELECT … WHERE count < bound`) inside the serialized write, so parallel posts cannot pass it. A honeypot
  field drops naive bots as if they had posted. A post whose `Sec-Fetch-Site` is present and not `same-origin`, or
  whose `Origin` is present and not the board's own host, is refused, so one page cannot make each of its visitors
  post or vote; a client that sends neither header (a script, an old browser) is held by the caps alone. Titles,
  details and comments holding a format character (zero-width, bidirectional override, tag) are refused, as a
  memory's text is, since a reader would not see what an agent reading a promoted ticket is told. The settings card
  warns when the instance sits behind a proxy it does not trust, where every visitor shares one address. A visitor's posts spend the same per-address budget and the same
  ceiling of public requests as doc sites and status pages, behind the shared gate (ADR 0270), with a 16 KB form cap.
- **Only what the board holds.** Strangers read the board's title and its requests' titles, details, votes, comment
  counts and a state: open, then planned, in progress or shipped from the promoted ticket's stage (ADR 0022). Never the
  ticket's key, column name, people or any other project data. Archived requests read as ones that never existed.
- **An Owner's act, signed in on the web or the phone.** Saving the board, archiving or restoring a request and promoting one take
  `tickets:publish`, a new verb on tickets that no shipped role holds and that widens no stored role, and a person's own
  device session (`Actor.OnOwnDevice`); a token, an app's grant, an automation and a view-as are refused. No MCP tool
  changes or reads the board: what strangers read is a person's choice, and a request's text is a stranger's. Reading
  the requests in the web app takes `tickets:read`.
- **A stranger's text.** A promoted request becomes a ticket with a `public` reporter. The one predicate that decides
  stranger-written tickets (`strangerWrote` in the tickets repo, which `StrangerWritten` and `ticket_list`'s ready both
  read; the sqlc copy of it is gone) now counts that reporter, and marks a survivor while any stranger's ticket stays
  merged into it (ADR 0265), whatever kind made it a stranger's, so
  prompts fence its title with a per-prompt marker and auto plays and `ticket_list`'s ready pass it by; the ticket is
  filed quiet as well. A request is promoted once; deleting its ticket sends it back to open.
- **Off at once.** Every request reads the board's row by address, joined to its workspace; a board switched off or in
  an archived workspace answers as an address that never existed. Switching it on mints a new 128-bit address.
- **Events.** Every change writes `ticket.feedback_changed` naming the project, the request and what changed, never a
  stranger's text, so an open settings page refetches and the audit log records it.

- **A board keeps what it needs for as long as its Owner says** (added 2026-12-27). `feedback_boards.keep_days` is 90 on a new
  board and 0, for good, on every board from before, so an upgrade deletes nothing. An Owner picks 30 days to ten years or
  for good. Once an hour a pass deletes the requests archived longer ago than that, with their votes and comments, and
  takes the visitor's hash off older posts and drops older votes, whose count stays on the request. A visitor who signed
  in keeps theirs until their address goes, because the mail on ship is sent by it. An open request is never deleted.
  After its vote is let go, an address can vote on the same request again. Each board a pass
  changed gets one `ticket.feedback_changed` event, `expired`.

Sign-in with an email link and mail on ship came with ADR 0357. Left for later: the public
roadmap page, merging duplicates, vote counts on tickets, search over requests and a custom domain.

Rejected: unbounded anonymous votes (one script ranks the board), storing the visitor's address (personal data for a
count), a CAPTCHA (a third party in every visitor's page; the instance's Turnstile can be added later), and an MCP tool to
publish (a token is not a person deciding).

Decided 2026-12-10.
