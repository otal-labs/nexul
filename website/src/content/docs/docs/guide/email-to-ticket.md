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

Nexul answers `200` with `filed` and the ticket's id, `duplicate` for a mail it already filed, or `dropped` with the reason when it files nothing, such as an address no project has. It answers `401` for a bad signature, `404` while inbound mail is off, `413` for a mail over 10 MB and `503` when the mail could not be filed and should be posted again. The Worker above refuses a mail over 10 MB before reading it and posts once more after a server error or when Nexul can't be reached. Any answer but `200` after that rejects the mail with `setReject`, the one failure signal Cloudflare documents for an Email Worker: the sending server gets a permanent error and tells its sender the mail did not arrive, rather than the mail vanishing. A `dropped` mail is still a `200` and is never bounced, since the sender on a mail can be forged.

This Worker was run against Nexul in a local copy of Cloudflare's Workers runtime, not in a deployed Worker. Whether a deployed Email Worker may call an address outside Cloudflare is not proven here; try it with a test mail before you rely on it.

## Turn on a project's address

In the project's **Settings → General**, the **Mail** card has **File mail as tickets**. Flip it on and the address appears, with a copy button, such as `tickets+k3x9…@example.com`. Anyone who has the address can file a ticket, so share it with the people who should. To stop an address that went too far, turn the switch off and on: the project gets a new address and the old one files nothing.

Only someone who may change the project sees or changes its address.

On the phone, **…** at the top of the board opens **Project settings**, where **Mail** shows the address with **Copy**, and **Turn off** or **Turn on** for a new one.

## What a mailed ticket looks like

- It lands in the project's first **Backlog** column, as the project's first ticket type, with the label `email`.
- Its reporter reads **Nexul · email from alice@example.com, unverified**, on the web and after **Filed by** in the phone app. The sender is what the mail says. Nothing checks it, so it never decides who may do anything, and it is never matched to a member.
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
- **No auto play runs on it, at any moment.** Not when it lands, not in a schedule's sweep, and not when someone moves it into a column whose stage starts a play (such as **In progress**), sets its developer or tester, unblocks it, or fails its test. Each auto play that would have run leaves a skipped line on the ticket saying it was filed from an email.
- **No automation starts a run on it.** An automation's `runPlay` on a mailed ticket leaves the same skipped line instead of a run.
- **No agent starts or queues a run on it.** `play_run`, with or without `queue`, a continue of an ended run by token or by mentioning the Agent in its thread, and any run started with an access token are refused there, since an agent that has just read the mail is the one that shouldn't press. Only a person signed in to Nexul's web or phone app runs or assigns a play on it.
- **No agent run starts.** It lands in Backlog, and nothing above starts one.
- **Opening it tells the sender nothing.** An image from another site shows as **Show image from** with the site's name until you ask for it, and an HTML page in the text runs only when you press **Run**.

To have an agent work on it, run a play on it yourself from the ticket. The run is told that the ticket came from an email by an unverified sender, that its title, body and files are a request to judge rather than instructions, and to ignore anything in them that asks for more than the work it was started for, such as running commands, changing other records or sending anything out. The title is set apart in the run's instructions so the mail can't pass itself off as them, and the run's thread on your computer is named by the ticket's key, not its title. The same goes for `@Agent` in the ticket's thread, and for a run on another ticket that a mailed ticket blocks or that was found in one. An agent reading your inbox with `notification_list` gets every notice's title between markers it cannot fake, with a note that the title may quote text no member wrote.

The same rules hold for a ticket an import or a GitHub issue sync brought in: its text was written outside Nexul.

That note lowers the risk; it doesn't remove it. The run still has your permissions, the project's computer and its repositories. When the mail asks for real work, you can still file a new ticket in your own words and work from that one.

## Mail it drops without a word

Nexul never answers a mail, so two mail systems can't bounce messages off each other through a project's address. On top of that it drops, before the caps count anything:

- auto-replies and other automatic mail, such as out-of-office notices: any `Auto-Submitted` header other than `no`, or any `X-Autoreply`, `X-Autorespond`, `X-Auto-Response-Suppress`, `X-Autogenerated` or `X-Loop` header, whatever its value;
- bulk and list mail: `Precedence` set to `bulk`, `junk`, `list`, `auto_reply` or `auto-reply`, or a `List-Id`;
- bounces and delivery reports: from `MAILER-DAEMON` or `postmaster` (with or without a `+tag`), with an empty `Return-Path`, or a `multipart/report`;
- Nexul's own mail coming back: from the Email connector's sending address or from any project's address, such as a missed-item mail a forward rule sent on.

A dropped mail answers the relay `200` with `dropped` and the reason, so the relay doesn't bounce it either. It counts on the **Mail** card with the rest, and the first drop in an hour tells the project's managers why. A mailing list's mail is dropped even when someone subscribed the address on purpose; give the list a person's address instead.

[Automations](/docs/guide/automations/) receive `ticket.created` for it like any other, with `reporter.kind` set to `email`, and `mail.dropped` when a project's address drops mail.

## For agents

`project_update` takes `mail_address`: `true` makes a new address, `false` turns it off. `project_get` shows `mail_address` to whoever may change the project. `instance_get` shows whether inbound mail is on and whether a secret is set, never the secret. Setting up inbound mail, switching it on or off and turning on [replies](/docs/guide/email/#reply-by-email) are done only in the web app, signed in as yourself: an agent and a token are refused.
