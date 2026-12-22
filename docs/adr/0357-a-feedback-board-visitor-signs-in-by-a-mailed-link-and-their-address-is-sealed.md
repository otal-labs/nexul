# A feedback board visitor signs in by a mailed link, and their address is sealed

ADR 0287 shipped an anonymous board and left out signing in with an email link and mail to those who asked for a request
when it ships. Both need a stranger's email address, the first personal data Nexul would keep about someone with no
account.

Decision: two switches on a board, both off until someone holding `tickets:publish` (no shipped role; the Owner's) turns
them on from their own device, and only while the instance's mail is on and its address is set.

## Signing in

- **A link, one use, 30 minutes.** It carries the address sealed under the instance key, so asking stores no address;
  only its id is kept, to spend it once. Opening the link shows a button; the press signs in, so a mail scanner spends
  nothing. Links are built from the instance's configured address, never from the request's host, which a stranger writes.
- **Bounded inside the write**, as every stranger's write is: 5 links a day per network address, 3 per mailbox, 100 per
  board and 300 for the instance. A `+tag` doesn't make another mailbox for this limit alone: some providers give a `+` no
  meaning, so a visitor is still their whole address.
- **The answer never says an address asked today.** Past a mailbox's own limit the page still says to check the mail, and
  none goes; the ask counts for its network, or the count would tell. The network's, the board's and the instance's limits
  refuse openly.
- **Mailed by a loop**, not inside the request, which holds one of the four places all public pages share. An ask turned
  away because the queue is full counts for nothing.
- **A session cookie**, sealed, `HttpOnly`, `SameSite=Lax`, scoped to the board's path, 30 days. It names the visitor's
  row, so it signs nobody in once that row is gone. It opens nothing but the board.
- **One vote per address.** A signed-in write counts against a keyed hash of the email address where an anonymous one
  counts against a hash of the network address, in the same column, so every cap and the one-vote rule hold unchanged.
  Someone who voted anonymously and then signs in can vote once more: linking the two would tie an address to a network.

## The address

| | |
| --- | --- |
| Stored | `feedback_visitors` (migration 0318), sealed with a key derived from the instance key, only once the link is used |
| Read by | the visitor, on the board. No route, tool, event, log line or export carries it, the Owner's included. Whoever runs the server holds the database and the key |
| Sent to | the instance's own mail server, whose answer to a refused mail can quote it: that part is cut out of the `mail.failed` event, the log and the Email connector |
| Goes | at once: *Delete my address*, the link in every mail, sign-in switched off, the project deleted. By itself: a year after the last sign-in |

Neither the ticket nor its doc says the team may read visitors' addresses, so nobody may. Showing them would be a choice
for the instance Owner, made on purpose, and the page visitors sign in on promises otherwise.

The board's own retention, for requests, votes and comments, is still NEXUL-408: it deletes rows that exist today. These
addresses don't wait for it.

## Mail on ship

A ticket reaching a done stage, itself or by the ticket it was merged into, marks its request and queues one mail for each
signed-in visitor who posted or voted, in one transaction, so a reopened ticket mails nobody twice. A request that ships
while the instance's mail, the board or its switch is off is marked all the same, so it never goes out later as news. A
loop sends them,
waiting on the commit that queued them. A mail the server refuses for good is dropped, one it wants later is tried ten
times over about two days, and a server that can't be used holds the queue.

Each mail is read again just before it goes. One whose visitor stopped the mails, whose request was archived or reopened,
or whose board, switch or workspace went off since it was queued is dropped. A stop that lands while its own mail is with
the mail server comes too late for that one.

What became of a mail is written down even while the server is stopping, within ten seconds. A server killed outright
between the send and that write sends that one mail again when it is back, with the same Message-ID, made from the request
and the visitor.

With the instance's mail off nothing is
queued, and what was queued is dropped: turned on again months later it must not tell old news. The mail holds the
request's title, which an Owner promoted, and nothing of the ticket. Its unsubscribe link deletes the address, and works
after the board has moved or closed.

## The gate's referrer policy

Every public page was sent with `Referrer-Policy: no-referrer`, under which a browser posts even a page's own form with
`Origin: null`. The board read that as another site's post and refused it, so nobody could post, vote or comment from a
browser. The shared gate now sends `same-origin`: a link to another site still carries no referrer, and a form carries its
origin.

`mail.failed` for the other kinds (test, invitation, missed, booking) still carries the mail server's answer as it came,
which can quote the address, to whoever holds `accounts:read` and, for a missed-item mail, its own person, and to their
automations. That is unchanged here.

Amended on 22 December 2026: every kind loses the address now. No page or tool shows it to anyone but the person who typed
it, who still gets the server's whole answer to their own request.

Rejected: showing addresses to the team (nobody asked, and it can be added), a password or an account (a stranger's
password to guard), keeping the asked-for address before it is proven, and one-click unsubscribe on opening the link (mail
scanners open links).

Decided 2026-12-22.
