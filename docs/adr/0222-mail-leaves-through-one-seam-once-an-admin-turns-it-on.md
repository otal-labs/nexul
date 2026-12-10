# Mail leaves through one seam, once an admin turns it on

Status: accepted.

Nexul mails four things: a test, an invitation link, booking invites (ADR 0217), and each person's missed inbox items. They all go
through one use-case, `email.Service.Send`, which takes a recipient, a subject and a text and sends it through the SMTP server stored
on the Email connector. A domain that mails declares its own one-method port over it, `Send(ctx, mail.Message)`, with the message type
from `internal/platform/mail`, so it never imports `internal/email` (ADR 0017). Invitations and booking do this today; notification
channels and inbound mail build on the same seam.

The switch. A stored SMTP server is not enough: nothing leaves until someone holding `connectors:write` on the Email connector turns
mail on. Turning it off, or removing the connector, stops every kind at once, booking invites included. The one exception is Send
test, which an admin runs to check the server before turning mail on. An instance that already mailed booking invites through the
connector before this change starts with mail on, so its invites keep going.

The secret. The SMTP password stays one of the connector's encrypted fields, or a secret reference to an external manager. Nothing
returns it: the settings answer says only whether one is set. A change that leaves it out keeps the stored value, or the reference, as
it is.

Every mail carries `Auto-Submitted: auto-generated` (RFC 3834), so auto-responders and loop guards leave it alone, and a Message-ID
derived from what it is about: an invitation's names the invitation, and any other mail's is a hash of what it says, so a resend keeps
it. Each send writes `mail.sent` or `mail.failed` to the outbox, with the Message-ID and the kind, never the address or the text.

Missed-item mail. Off for everyone until each person turns it on for themselves, with an address they type, since a GitHub sign-in
gives no address. Mentions only mails `ticket.mentioned` and `doc.mentioned`; everything mails every inbox kind. An item still unread
15 minutes after it arrived is mailed once, batched with that person's other unmailed unread items, up to 50 a mail. The mail holds
each item's title and a link to the inbox, never its text: the title is what the inbox already shows on a phone's lock screen, and
the text may be private to a project. The row keeps the newest item mailed, so turning it on never mails the inbox from before, and
an item lifted to the top by new activity is mailed again. A refused mail still counts as sent, since the items stay in the inbox and a
retry would meet the same refusal every pass. The loop waits on the commit broadcast and the next item's due time, never polls.

Unsubscribe. Every missed-item mail carries `List-Unsubscribe` and a body link to `/unsubscribe#<token>`. The page turns the mail off
with a button, never on load, so a mail scanner that opens the link changes nothing. The token is per person and changes with the
address, so a link mailed to a mistyped address stops working once it is corrected. No address is confirmed before it is used: a typo
mails titles to a stranger until the link in that mail, or the owner, turns it off. Confirming addresses waits for a need.

MCP text: `instance_update` gains an `email` block, `invitation_create` an `email` field, and `notification_update` an `email` field,
which raises `advertisedBudget` by 1,206 characters after trimming every new description.

Proposed: 2026-12-09. Accepted: 2026-12-09.
