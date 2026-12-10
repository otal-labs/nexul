# A reply by email is a fenced comment, through an address minted for one person and one ticket

Status: accepted.

Builds on ADR 0224 (mail out), 0243 (mail in through a signed relay) and 0253 (machine mail dropped, a stranger's text
fenced in prompts). A reply by mail is someone's words arriving on an existing ticket; the whole risk is whose words they
become, so this decides that first.

The switch. Nothing takes replies until someone holding `connectors:write` on Email turns `replies_enabled` on, which needs
inbound mail on; turning inbound mail off turns replies off too. Until then no mail carries a reply address, so the mail
people already get is unchanged. One switch per instance: a per-project switch waits for a need.

The address. Only a missed-item mail about exactly one ticket takes a reply, since a batch names no one ticket a reply could
mean. It carries `Reply-To: <base>+r-<token>@<domain>`, the relay's address plus a 128-bit random token minted for that
mail, that person and that ticket, stored only as its SHA-256 (`email_reply_tokens`), expiring after 14 days. A random token
looked up by hash rather than an HMAC over the ids: an HMAC carrying a ticket id, a person id and an expiry does not fit the
64 characters a local part allows, and a stored row can be deleted. The token is the only thing matched. The subject and
`In-Reply-To` are never read: both are forgeable and the second is public to anyone the mail was forwarded to. A reply to a
token that is unknown, expired or deleted names no project, so it is dropped like machine mail: `200` with the reason, no
ticket filed in its place (filing it would open a second door), and only a log line.

Revoking deletes. Triggers on the tables delete the rows in the write that revokes, whichever domain makes it: replies or
inbound mail turned off deletes every reply address; a person's changed address, a level turned off (unsubscribing does
that), or an account no longer active deletes theirs. Turning anything back on brings no old address back. Setting one's
own missed-item mail off and on is how a person ends every address mailed to them. The token read still requires an
active person whose mail is on and still goes to the address it was mailed to, which nobody unsubscribed, so a row a
trigger missed answers nothing either.

Whose words. The reply must come From the address the token was mailed to. The relay forwards the raw mail and no SPF or
DKIM result, so From is a claim: someone who holds the mail (a forward, a shared or leaked inbox) and forges From posts as
that person. That is bounded rather than stopped: one ticket, 14 days, 10 replies an hour per person, the instance cap of
ADR 0243 (a reply is claimed by Message-ID in the same table, so a mail delivered twice posts once), and a post the person
could make anyway, checked as them, so one who can no longer read the ticket posts nothing. A reply's claim is keyed to its
person, not its From, and is not held to the project's cap, so mail forged in their name to the project's public address
can never use up their replies. Once a token holds, every drop counts for its ticket's project and the first in an hour
tells the project's managers, with a fixed reason and nothing from the mail: a forged From on a live address is the drop
they most need to hear about.

What it may do. Comment only. It posts through chat's relayed-message path with `via` `email`: no mention is parsed, so
it notifies nobody, the replier included, and no `@Agent` turn starts; it cannot change status, assign, close, approve or
answer a play's question, which stay a person's acts in a browser session. The comment holds what the person wrote
(`mail.ReplyText`): what is above the quote, cut at the mail's own "--- Reply above this line", an attribution line in
English, German, French, Spanish, Italian, Dutch or Portuguese, Outlook's header block or rule in those languages, or a
forward's banner; with nothing above a quote written with `>`, the unquoted lines below it, as a bottom-posted or inline
reply has them; then without a `--` signature, trailing quoted lines or a "Sent from my" line. The text is decoded from its
declared charset (any WHATWG label, through `golang.org/x/text`, already a dependency); a reply in a charset nothing
decodes is dropped rather than posted as noise. The comment holds the text inside `fence.Block` under a line saying nothing
checked who wrote it, so nothing renders as markdown, a link, an image or a mention. Attachments are left out and counted.

Who reads it as what. Every agent reading a thread gets a mailed comment between fresh nonce markers under the same
stranger note as a mailed ticket's title: a run's inlined history, and `message_list` over MCP, which is how a play run
reads a thread and which also returns `via`. `fence.Mailed` and `fence.MailedReply` are one helper with two origins, not a
second fence. Unlike a harness-relayed message it is sent in follow-up prompts, since no live session holds it, and its
image links are not fetched. No automation hears a mailed comment, as no auto play acts on a mailed ticket, and issue sync
does not post it to GitHub in a person's name. Integration webhooks still receive its `chat.message.created`, as they
receive a mailed ticket's `ticket.created`. Web and phone start a new message group when `via` changes, so the mark always
shows.

Loops. Outgoing mail already carries `Auto-Submitted: auto-generated`, inbound drops machine mail, and the comment a reply
makes notifies nobody, so it mails nobody, its author included. An auto-reply to a notification mail is dropped before
anything posts.

Left for later, as the feature lists: `In-Reply-To` matching, doc comment targets, answering a play's question by mail,
non-member participants, and attachments on replies.

MCP text: `instance_update`'s `email` block gains `replies_enabled`, paid for by shortening six existing descriptions in
the same tool, and `message_list` returns `via`, which costs no advertised text, so `advertisedBudget` is unchanged.

Proposed: 2026-12-10. Accepted: 2026-12-10.
