---
title: Email
description: Send invitations, missed inbox items and booking invites from your own SMTP server, once an admin turns mail on.
sidebar:
  order: 9
---

Nexul sends mail through an SMTP server you already have, such as your mail provider's or a relay. It runs no mail server of its own, and it sends nothing until someone turns mail on.

## Set up the server

Someone holding **Write** on the **Email** connector opens **Settings → Connectors** and presses **Connect** on **Email**. Fill in:

- **SMTP host**, such as `smtp.example.com`. It may be on your own network, but never on a link-local address such as a cloud's metadata service.
- **Port**: 587 for STARTTLS, 465 for TLS from the start.
- **Username** and **Password**. The password can be a [secret reference](/docs/guide/external-secrets/) instead. It is stored encrypted and never shown again.
- **From**, the sender people see, such as `Acme <team@example.com>`.

Nexul signs in to the server before saving, so a wrong password or host is caught at once.

## Turn mail on

The Email row then shows **Mail is off** with a switch. Press **Send test** first and mail yourself: the test goes out whether mail is on or not. Once it arrives, flip the switch to **Mail is on**.

Turning the switch off, or pressing **Disconnect**, stops every mail at once: invitations, missed items, booking invites and [feedback board](/docs/guide/feedback-board/) mail.

If a mail doesn't go, say the server's password changed, the Email row shows **Last mail failed** with the server's answer, until the next mail goes.

## Mail an invitation

After **Create link**, the new link shows with **Copy link** and, under it, a field for an address. Type it and press **Send**: the link goes in a mail that says when it expires. It's the same link, so it still works once. One link can be mailed 3 times; after that, copy it or make a new one.

## Missed-item emails

Each person decides for themselves under **Settings → Notifications**, or in the phone app under **Your settings** in the menu:

- **Send**: **Off** (the default), **Mentions only**, or **Everything** that lands in your inbox.
- **Address**: where it goes. Nexul doesn't know your address from a GitHub sign-in, so type it here.

An inbox item still unread 15 minutes after it arrived is mailed once, with any others waiting, in one mail. The mail lists each item's title and links to your inbox; it never carries a ticket's or a doc's text. Reading an item before the 15 minutes are up keeps it out of the mail. If your mail server can't be reached, Nexul tries again after 5 minutes, then less often, up to once an hour, and at once when the SMTP settings change. If the server asks to have one person's mail later, only that person waits, and Nexul gives up on those items after about two days. A mail it refuses for good, or takes without answering, isn't sent again. Whatever wasn't mailed is still in the inbox. Turning this on never mails what was already in your inbox.

Every one of these mails has a link to stop them. It opens a page with a **Stop these emails** button, which works without signing in, so whoever the mail reached can turn it off. Changing your address makes the old link stop working. An address that unsubscribed is never mailed again: nobody can set it for these mails afterwards.

A mail lists only what your inbox shows when it is sent, so an item from a workspace you left, or about a project, ticket, doc, memory or stack you can no longer open, never reaches it.

## Reply by email

Off until an admin turns it on. It needs [inbound mail](/docs/guide/email-to-ticket/) set up and on; then, on the Email row under **Settings → Connectors**, flip **Replies by email are off** to **Replies post as comments**. Until then the mail people get stays exactly as it was.

With it on, a missed-item mail about one ticket opens with a **Reply above this line** line and goes out with a reply address made for that one mail: the inbound address with `+r-` and a random code, such as `tickets+r-k3x9…@example.com`. Replying posts a comment on that ticket's thread, as you:

- Only what you wrote is posted. Above the quote is what counts; if you write below the quote or between its lines, those lines are posted instead. The quote, the header a mail app writes above it (in English, German, French, Spanish, Italian, Dutch and Portuguese), a forwarded mail, a signature after a `--` line and a "Sent from my phone" line are cut. Files attached to the reply are left out, and the comment says how many.
- The comment is marked **via email**, and its text shows as plain text in a block, under a line saying nothing checked who wrote it.
- It's only a comment. An `@name` in it notifies nobody, `@Agent` starts no run, and a reply can't change the ticket's status, assign it, close it or answer a play's question. No auto play or [automation](/docs/guide/automations/) runs because of it, and it isn't copied to a synced GitHub issue. Any agent that later reads the thread, in a run or over MCP, gets it set apart and is told it came by email and may be anyone's words. [Integrations and outgoing webhooks](/docs/guide/api-and-tokens/#integrations-and-outgoing-webhooks) still receive it as a new message, as they receive a mailed ticket.
- A mail that lists several items has no reply address, since a reply couldn't say which one it meant.

Nexul posts a reply only when it comes from the address the mail went to. The relay doesn't pass on whether the sender's mail server vouched for that address, so someone who holds the mail, say it was forwarded or the inbox is shared, and fakes the sender can still post. What they can do is bounded: one ticket, for 14 days, as text, at most 10 replies an hour for you whatever anyone mails to a project's address in your name.

A reply address is deleted after 14 days, when you change your address, turn these mails off or unsubscribe, when your account is disabled, and when an admin turns replies or inbound mail off; turning something back on never brings an old address back. To end every reply address mailed to you at once, set **Send** under **Settings → Notifications** to **Off** and back. A reply to an address that holds but doesn't pass, such as one from another address, an out-of-office or other automatic reply, one with nothing you wrote, one in a character set Nexul can't read, or one past your hourly limit, is dropped without a word back; it counts on the project's **Mail** card, and the first in an hour tells the project's managers why, never who sent it. A reply to an address that no longer exists is dropped and only logged. The same mail delivered twice posts once.

To take a comment back, delete it in the thread like any other.

## What every mail carries

Each mail is marked `Auto-Submitted: auto-generated`, so out-of-office replies leave it alone, and has a Message-ID that stays the same if the same mail goes again. Each one sent or refused is recorded as a `mail.sent` or `mail.failed` event, with the kind of mail and never the address or the text, which [automations](/docs/guide/automations/) can read.

## For agents

`instance_get` shows the mail settings without the password, and `instance_update` with an `email` block holding `test_to` sends a test mail. Changing the settings, switching mail or replies on or off and disconnecting the server are done only in the web app, signed in as yourself: an agent and a token are refused. `invitation_create` takes `email` to mail the link. `notification_update` takes `email` with your `address` and `level` (`off`, `mentions` or `all`).
