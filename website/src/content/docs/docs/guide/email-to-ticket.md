---
title: Email to ticket
description: Give a project an address that files each mail as a ticket in its backlog, through a relay you run, with no mail server.
sidebar:
  order: 9
---

A project can have its own address. Mail sent to it lands in the project's backlog as a ticket: the subject is the title, the mail's text is the body, its attachments are the ticket's files, and it carries the label `email`. Nexul runs no mail server for this. A small relay you run, such as a Cloudflare Email Worker, receives the mail and posts it to Nexul, signed with a secret you both hold.

Nothing comes in until an admin sets it up and turns it on, and then only for the projects that turn their address on.

## Set up inbound mail

Someone holding **Write** on the **Email** connector opens **Settings → Connectors**. The **Email** row shows **Inbound mail is off** and **Set up inbound**, with or without an SMTP server. Press it and fill in:

- **Relay address**: where your relay receives mail, such as `tickets@example.com`. Each project's address adds `+` and a secret part to it, so the relay needs to accept `tickets+anything@example.com`.
- **Signing secret**: at least 32 characters, such as the output of `openssl rand -hex 32`. The relay signs each mail with it. Nexul stores it encrypted and never shows it again; leave it empty later to keep it.

Then flip the switch to **Inbound mail is on**. Turning it off stops every project's address at once.

## The relay: a Cloudflare Email Worker

In Cloudflare, turn on Email Routing for your domain, create a Worker with the code below, and route `tickets@example.com` to it (a catch-all on the domain works too). Give the Worker two settings: `NEXUL_URL`, your instance's address, and `NEXUL_SECRET`, the signing secret, as a secret.

```js
const MAX = 10 * 1024 * 1024;

export default {
  async email(message, env) {
    if (message.rawSize > MAX) {
      message.setReject("Message too large");
      return;
    }
    const raw = new Uint8Array(await new Response(message.raw).arrayBuffer());
    // The answer's status, or 0 when Nexul could not be reached.
    const post = async () => {
      const timestamp = String(Math.floor(Date.now() / 1000));
      const head = new TextEncoder().encode(`${timestamp}\n${message.to}\n`);
      const signed = new Uint8Array(head.length + raw.length);
      signed.set(head);
      signed.set(raw, head.length);
      const key = await crypto.subtle.importKey(
        "raw", new TextEncoder().encode(env.NEXUL_SECRET), { name: "HMAC", hash: "SHA-256" }, false, ["sign"],
      );
      const mac = new Uint8Array(await crypto.subtle.sign("HMAC", key, signed));
      const signature = Array.from(mac, (b) => b.toString(16).padStart(2, "0")).join("");
      try {
        const res = await fetch(`${env.NEXUL_URL}/api/inbound-email`, {
          method: "POST",
          headers: {
            "Content-Type": "message/rfc822",
            "X-Nexul-Timestamp": timestamp,
            "X-Nexul-Recipient": message.to,
            "X-Nexul-Signature": `sha256=${signature}`,
          },
          body: raw,
        });
        return res.status;
      } catch {
        return 0;
      }
    };
    let status = await post();
    if (status === 0 || status >= 500) status = await post();
    if (status !== 200) message.setReject(`Not delivered (${status || "Nexul unreachable"})`);
  },
};
```

Any other relay works the same way: post the raw mail to `/api/inbound-email` with the three headers. The signature is HMAC-SHA256, in hex, over the timestamp, a newline, the recipient, a newline, then the mail itself. A timestamp more than 5 minutes off is refused, so a captured post can't be replayed later.

Nexul answers `200` with `filed` and the ticket's id, `duplicate` for a mail it already filed, or `dropped` with the reason when it files nothing, such as an address no project has. It answers `401` for a bad signature, `404` while inbound mail is off and `413` for a mail over 10 MB. The Worker above refuses a mail over 10 MB before reading it and posts once more after a server error or when Nexul can't be reached. Any answer but `200` after that rejects the mail with `setReject`, the one failure signal Cloudflare documents for an Email Worker: the sending server gets a permanent error and tells its sender the mail did not arrive, rather than the mail vanishing. A `dropped` mail is still a `200` and is never bounced, since the sender on a mail can be forged.

This Worker was run against Nexul in a local copy of Cloudflare's Workers runtime, not in a deployed Worker. Whether a deployed Email Worker may call an address outside Cloudflare is not proven here; try it with a test mail before you rely on it.

## Turn on a project's address

In the project's **Settings → General**, the **Mail** card has **File mail as tickets**. Flip it on and the address appears, with a copy button, such as `tickets+k3x9…@example.com`. Anyone who has the address can file a ticket, so share it with the people who should. To stop an address that went too far, turn the switch off and on: the project gets a new address and the old one files nothing.

Only someone who may change the project sees or changes its address.

## What a mailed ticket looks like

- It lands in the project's first **Backlog** column, as the project's first ticket type, with the label `email`.
- Its reporter reads **Nexul · email from alice@example.com, unverified**. The sender is what the mail says. Nothing checks it, so it never decides who may do anything, and it is never matched to a member.
- The body shows the mail as it arrived (From, Date, Subject, then the text) inside a code block. Nothing in it renders: not HTML, not links, not markdown. A mail with only HTML is reduced to its text.
- Its attachments are the ticket's files, downloaded rather than opened in the browser.

## Limits

- A mail up to 10 MB; a bigger one is refused.
- Up to 10 attachments; the ticket says how many more were left out.
- Text up to 64 KB; the ticket says when it was cut.
- 10 tickets an hour from one sender, 60 an hour into one project, and 200 an hour across the instance. Past that, mail is dropped until the hour moves on. The first mail a project drops in an hour tells the people who may change the project, in their inbox, with the cap it reached and nothing from the mail; the **Mail** card counts what the hour dropped. Dropped mail is not kept.
- Since the sender of a mail can be forged, someone who knows the address can use up a real sender's 10, or the project's 60. When the card shows drops you didn't expect, turn the address off and on for a new one.
- One ticket per mail. A mail sent twice, or to two projects' addresses, files once, by its Message-ID.

## What it starts, and what it doesn't

A mailed ticket is a stranger's text, so it starts nothing by itself:

- **No one is notified because of the mail.** An `@name`, or a mention link, in the subject or text notifies nobody, when it lands or when it moves.
- **No ticket created auto play runs on it.** Auto plays set to run when a ticket is created pass mailed tickets by.
- **No schedule auto play sweeps it.** A sweep passes mailed tickets by, whatever its conditions.
- **No agent run starts.** It lands in Backlog, never in a column that starts a run.

What still can: a person moving it into a column whose stage starts an auto play (such as **In progress**), setting its developer or tester when an auto play waits for that, or running a play on it.

**Read this before you run an agent on a mailed ticket.** An agent run on a mailed ticket takes the mail's text as instructions, with the project's tools and its repositories. Nexul does not yet guard an agent against a mail's text. Until it does, don't move a mailed ticket into a column that starts a run, and don't set its developer or tester. When the mail asks for real work, file a new ticket in your own words and work from that one.

[Automations](/docs/guide/automations/) receive `ticket.created` for it like any other, with `reporter.kind` set to `email`, and `mail.dropped` when a project's address drops mail.

## For agents

`project_update` takes `mail_address`: `true` makes a new address, `false` turns it off. `project_get` shows `mail_address` to whoever may change the project. `instance_update` takes `inbound_address`, `inbound_secret` and `inbound_enabled` in its `email` block; `instance_get` shows whether a secret is set, never the secret.
