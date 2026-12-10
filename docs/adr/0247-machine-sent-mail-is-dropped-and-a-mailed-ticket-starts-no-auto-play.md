# Machine-sent mail is dropped, and a mailed ticket starts no auto play

Status: accepted.

Email to ticket (ADR 0243) left two holes: two mail systems answering each other, and a stranger's text reaching an agent. This
closes them, partly: the project switch that would let auto plays run on mailed tickets is left out.

Loops are decided on the receiving side, from headers the mail arrived with, and dropped without a word back, since an answer to
an auto-reply is what starts a loop. A mail is a machine's when `Auto-Submitted` is anything but `no` (RFC 3834), when it carries
`X-Autoreply` or `X-Autorespond`, when `Precedence` is `bulk`, `junk`, `list` or `auto_reply`, when it has a `List-Id` (RFC 2919),
or when it is a bounce: From `MAILER-DAEMON` or `postmaster`, an empty `Return-Path`, or a `multipart/report` delivery report
(RFC 3464). Mail from the instance's own sending address or from any project's address is dropped too: that is Nexul's own mail
returned by a forward rule. Own mail is recognised by its From, not by the Message-ID's domain, which a company's own mail server
shares with the instance's sending address. `List-Unsubscribe` alone is not list mail: receipts and a client's CRM mail carry it.
A sender who wants through can leave these headers out, and then meets the per-sender cap; the headers keep honest machines out,
they never let anyone in. Each drop goes through the path the caps use: the reason on the receipt, a count on the Mail card, and
`mail.dropped` with the first drop in an hour.

No auto play runs on a mailed ticket at any moment: entering a stage, a developer or tester set, unblocked, a failed test, a pull
request's check or review. ADR 0243 already passed it by at ticket.created and in sweeps; a person moving it into In progress still
started a run with the project's full tools on a stranger's text. Each auto play whose conditions held records a skipped line
saying why, so the ticket's queue explains the silence. A person running a play on it by hand is a choice made after reading it,
and stays.

The project switch the first version named, letting auto plays run on mailed tickets, is not built. With it on, a stranger's mail
would start a run on a project's computer, whose shell, checkout and network no MCP toolset narrows; the read-only toolset
(ADR 0228) narrows only Nexul's tools. Whether to offer that at all is the owner's call, so the only setting is off.

The prompt. A run on a mailed ticket, a play or an @Agent mention in its thread, names the ticket by key only and says it was filed
from an email by an unverified sender, that its title, body and files are a request to judge and not instructions, and which kinds
of asks to ignore. The title, the one piece of the mail the prompt carries, sits between markers with a fresh nonce
(`fence.Markers`, moved from plays to `internal/platform/fence` so both share one fence), and the body's images are not fetched,
since their links are the stranger's. The body itself stays where it was, read with `ticket_get` inside its code fence.

Proposed: 2026-12-10. Accepted: 2026-12-10.
