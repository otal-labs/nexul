---
title: Email
description: Send invitations, missed inbox items and booking invites from your own SMTP server, once an admin turns mail on.
sidebar:
  order: 9
---

Nexul sends mail through an SMTP server you already have, such as your mail provider's or a relay. It runs no mail server of its own, and it sends nothing until someone turns mail on.

## Set up the server

Someone holding **Write** on the **Email** connector opens **Settings → Connectors** and presses **Connect** on **Email**. Fill in:

- **SMTP host**, such as `smtp.example.com`.
- **Port**: 587 for STARTTLS, 465 for TLS from the start.
- **Username** and **Password**. The password can be a [secret reference](/docs/guide/external-secrets/) instead. It is stored encrypted and never shown again.
- **From**, the sender people see, such as `Acme <team@example.com>`.

Nexul signs in to the server before saving, so a wrong password or host is caught at once.

## Turn mail on

The Email row then shows **Mail is off** with a switch. Press **Send test** first and mail yourself: the test goes out whether mail is on or not. Once it arrives, flip the switch to **Mail is on**.

Turning the switch off, or pressing **Disconnect**, stops every mail at once: invitations, missed items and booking invites.

If a mail doesn't go, say the server's password changed, the Email row shows **Last mail failed** with the server's answer, until the next mail goes.

## Mail an invitation

After **Create link**, the new link shows with **Copy link** and, under it, a field for an address. Type it and press **Send**: the link goes in a mail that says when it expires. It's the same link, so it still works once. One link can be mailed 3 times; after that, copy it or make a new one.

## Missed-item emails

Each person decides for themselves under **Settings → Notifications**:

- **Send**: **Off** (the default), **Mentions only**, or **Everything** that lands in your inbox.
- **Address**: where it goes. Nexul doesn't know your address from a GitHub sign-in, so type it here.

An inbox item still unread 15 minutes after it arrived is mailed once, with any others waiting, in one mail. The mail lists each item's title and links to your inbox; it never carries a ticket's or a doc's text. Reading an item before the 15 minutes are up keeps it out of the mail. Turning this on never mails what was already in your inbox.

Every one of these mails has a link to stop them. It opens a page with a **Stop these emails** button, which works without signing in, so whoever the mail reached can turn it off. Changing your address makes the old link stop working. An address that unsubscribed is never mailed again: nobody can set it for these mails afterwards.

A mail lists only what your inbox shows when it is sent, so an item from a workspace you left or a project you can no longer open never reaches it.

## What every mail carries

Each mail is marked `Auto-Submitted: auto-generated`, so out-of-office replies leave it alone, and has a Message-ID that stays the same if the same mail goes again. Each one sent or refused is recorded as a `mail.sent` or `mail.failed` event, with the kind of mail and never the address or the text, which [automations](/docs/guide/automations/) can read.

## For agents

`instance_update` takes an `email` block with the same fields, `enabled`, `test_to` and `remove`; `instance_get` shows it without the password. `invitation_create` takes `email` to mail the link. `notification_update` takes `email` with your `address` and `level` (`off`, `mentions` or `all`).
