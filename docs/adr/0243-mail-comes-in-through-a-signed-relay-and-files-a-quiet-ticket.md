# Mail comes in through a signed relay and files a quiet ticket

Status: accepted.

Amended by ADR 0253: mail a machine sent is dropped, no auto play runs on a mailed ticket at any moment, and an agent's prompt
fences a mailed ticket's title and says a stranger wrote it.

A project can file mail as tickets without Nexul running a mail server. A relay the admin runs, a Cloudflare Email Worker on day
one, receives the mail and posts it raw (RFC 5322) to the public `POST /api/inbound-email`. Postmark and Resend adapters, IMAP
polling and replies wait for a need.

The door. The route is open to the internet, so every mail is untrusted. The relay signs each post with HMAC-SHA256 over its
timestamp, the envelope recipient and the raw mail; a timestamp more than 5 minutes off is refused, so a captured post goes stale.
The secret and the relay's address live with the outgoing mail on the Email connector's settings (`PATCH /api/email`,
`instance_update`), not a second place, and need no SMTP server. The secret is sealed with the instance key like the audit stream's,
never returned or logged. Nothing is accepted until someone holding `connectors:write` on Email sets both and turns inbound mail on.
The route reads nothing it does not have to: the switch, then the timestamp and the signature's form from the headers, and only
then the body, bounded at 10 MB (413 past it) with a read deadline; the HMAC is checked over the exact bytes read, before any
parsing. There is no shared rate limit at the door: one spent before the signature holds lets forged posts crowd out real mail,
and signed mail is already bounded by the caps below. A forged post costs one bounded read, as on the other public routes. The
guide's Worker rejects a mail whose last answer is not 200, so a failure reaches its sender instead of vanishing.

The allow rule. Who may file is the address, never the sender: a project's address is the relay's address plus `+` and a random
80-bit token (`tickets+k3x9…@example.com`), made when someone with `projects:write` turns it on. Turning it off and on makes a new
token, so a leaked address can be stopped. Matching the From header to a member is left out: From is forged in one line, so it is
shown as the mail's claim and decides nothing. The address is the only secret a stranger needs, which is the point.

Bounds. A post over 10 MB is refused; a mail keeps 10 attachments and 64 KB of text, and says on the ticket what it left out. A
sender files 10 tickets an hour, a project takes 60 and the instance 200, so turning on more addresses never multiplies what mail
can file; all three are read in one statement over the last hour's record of filed mail. One mail files one ticket: its
Message-ID (a hash of the mail when it has none) is claimed in the same transaction that checks the caps, so a mail sent twice or
to two projects files once. A mail whose ticket was not written is released and answered 503, so the relay posts it again; the
try still counts towards the caps for 5 minutes, and a mail over them only because of tries is answered 503 too, not dropped. A relay that hangs
up stops nothing, and a mail posted again while it is being filed waits for that post's answer. The ticket's id is derived from
the Message-ID, so a mail always finds its own ticket: one written before a crash or an error is answered with, never filed twice.
A claim with no ticket that nobody is filing was cut off by a crash: it answers 503 for 5 minutes, then the next post takes it.
Replies and mail to a channel answer the same way; their posts are keyed by Message-ID, so one posted twice is one message. A mail
Nexul will not file answers 200 with the reason, never a bounce, since the sender may be forged.

Drops are seen. The per-sender cap keys on the claimed From, so a forger who knows the address can use up a real sender's hour,
or the project's. So the first mail a project drops in an hour writes `mail.dropped`, which tells the people holding
`projects:write` on it, with the cap reached and nothing from the mail, and the Mail card counts what the hour dropped. The answer
to a flood is a new address. Dropped mail is not kept.

The ticket. It lands in the project's first Backlog column with the label `email` and a reporter of kind `email` whose `source` is
the claimed sender. The body holds the mail as it arrived inside a code fence, so nothing renders as markdown, a link, HTML or a mention.
A fence longer than the text's backtick runs is not enough: the phone's reader ended a fence at any line ending in three backticks,
and installed phones are always older than the server. So `internal/platform/fence` puts a zero-width space between the
backticks of every run of three or more before wrapping, and no line can close the fence in any reader; mailed, crash-report and
error-group tickets all fence through it. The phone's reader now closes a fence only on a run as long as the one that opened it,
and its doc renderer writes fences longer than any run inside. HTML is reduced to text by the standard library; nothing parses or renders it. Attachments
are the ticket's files, stored by a server-only path of the attachments use-case and served as downloads with `nosniff`.

Quiet. A mailed ticket starts nothing on its own. The ticket.created auto play moment passes it by, as it does imports (ADR 0201),
and plain `@login` text in its title or body notifies nobody when it lands or moves. A schedule auto play's sweep passes it by too,
whatever its conditions, since no person chose to run a play on a stranger's text; imports are still swept. A person can still move
it into a column whose stage starts a play, set a person an auto play waits for, or run one, and the agent then reads the mail's text
as instructions. Guarding an agent's prompt against a mail's text is its own decision, still to come; until then the guide tells
people to file a ticket in their own words instead.

Seams for what follows. `mail.Inbound` in `internal/platform/mail` is the parsed message, and `email.Service.Receive` the one
inbound use-case; the tickets side sits behind a one-method `Desk` port wired in `server/cmd`.

MCP text: `instance_update`'s `email` block gains three inbound fields and `project_update` gains `mail_address`, which with the
`mail_address` `project_get` returns raises `advertisedBudget` by 379 characters after trimming the new descriptions.

Proposed: 2026-12-10. Accepted: 2026-12-10.
