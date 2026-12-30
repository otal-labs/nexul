---
title: Error tracking
description: Point an app's stock Sentry SDK at a stack, and each new exception becomes one error group with its own ticket.
sidebar:
  order: 9
---

A stack can take the exceptions its apps raise. Every mainstream language has an official Sentry SDK, and Nexul speaks the protocol those SDKs send, so the app keeps its SDK and only its DSN changes.

## Turning it on

Open the stack, then **Errors**, and press **Turn on** under Error tracking. It takes **Create and update stacks** on the stack. Nexul shows the stack's DSN:

```text
https://3f2a9c1e77aa4b1e9d2a1c2b3d4e5f60@nexul.example.com/7
```

Give it to the SDK as you would a Sentry DSN, for example in Python:

```python
import sentry_sdk

sentry_sdk.init(dsn="https://3f2a9c1e77aa4b1e9d2a1c2b3d4e5f60@nexul.example.com/7", release="shop@1.4.0", environment="production")
```

A DSN is not a secret: a browser app's DSN ships in its JavaScript, so anyone can send events to it, up to the limits below. So a ticket error tracking opens is treated like a mailed ticket: its text is a stranger's. No auto play, sweep or automation starts a play on it, and a **didn't run** line on the ticket says why. An agent can't start one either, and its prompt marks the title as a stranger's text. You can still run a play on it yourself.

**Turn off** stops the DSN at once: the SDK's events are refused from then on. Turning it on again issues a new DSN, never the old one.

## Groups and tickets

Each event joins a group:

- **An exception** groups by its type and its top frame, the newest frame in the app's own code (the newest frame when none is marked as the app's). The line number is left out, so editing the file keeps the group. So is the content hash a bundler puts in a file's name: `index-DxK3f9Qa.js` and the next build's `index-B7tPz2Lm.js` are one file, and a resolved error is recognised after the next deploy. Now and then a hash reads like a word, or the build renames the function, and the error then opens a new group.
- **A message** groups by its text with numbers, ids, URLs, email addresses and quoted values masked, so `order 41 not found` and `order 42 not found` are one group, and so are `user "alice" not found` and `user "bob" not found`. Quoted text counts when the message holds an object, as JSON does, or has no word outside its quotes.

A build that names a file by its hash alone, such as `DxK3f9Qa.js`, still opens a new group whenever that file changes, because nothing in the name says which file it was. By default Nuxt names all its scripts this way, SvelteKit its shared chunks and Next.js nearly all its chunks. To keep the groups:

- **Nuxt**: in `nuxt.config`, set `entryFileNames` and `chunkFileNames` under `vite.$client.build.rolldownOptions.output` to `_nuxt/[name]-[hash].js`.
- **Next.js**: build with `next build --webpack`, which puts the page's name in its file.
- **SvelteKit** has no setting for it.

The group's title and its ticket still show the first event as your app sent it.

After the upgrade that began leaving out hashes and quoted values, an error known before may open once more as a new group, and its **since** names the deploy that was live then, not the one that caused it.

The first event of a new group opens a ticket in the stack's project, of its **bug** type, filed by Nexul as **Error tracking**, assigned to whoever the stack's [ownership](/docs/guide/stack-catalog/#ownership) names for the file of its newest frame of your app's code, with the stack trace newest frame first, the release, environment, server and tags. A stack with no project keeps its groups without tickets. Each repeat raises the group's count and last seen; at most once a minute a note on the ticket, **Seen N times**, catches up with the count, and the Errors tab updates live.

The Errors tab lists the groups seen in the last 30 days, newest first, with their count, when they were last seen and their ticket. **Resolve** and the archive button file a group away and **Reopen** brings it back; a resolved or archived group still counts new events. **Archived** lists the archived ones. Reading the tab takes **Read container logs** on the stack, since an event carries what the app printed; changing a group takes **Create and update stacks**.

The [phone app](/docs/guide/phone-app/) shows the same groups on a stack's page. Tap **Errors** there to unfold them: they are live, with their **since** and **regressed in** commits, with **Resolve**, **Archive** and **Reopen**, and with the filed-away ones under **Archived**. Turning tracking on or off stays on the web.

## After a deploy

The ticket of a new group names the deploy that was live when the group first appeared, and its commit; the Errors tab shows it as **since** and the commit's first seven characters. Someone who may read the stack's errors but not its deploys sees neither that nor **regressed in**, and the tab says so.

A resolved group that is seen again after a later deploy **regresses**. The deploy has to have gone live after you pressed **Resolve**, as that is the deploy that should have carried the fix. The group reopens and shows **regressed in** with that deploy's commit. Its ticket moves from a done stage back to the project's first stage, with a comment naming the deploy and its commit as the suspect, and its [priority](/docs/guide/docs-tickets-and-board/) goes up to **High** unless someone already set it higher. No new ticket is opened, unless the group has none any more. While the deploy you resolved it under is still live, new events only count: the fix hasn't shipped yet. A group regresses at most once per deploy; resolve it again and only the next deploy can bring it back.

When you move the stack to another project, its groups leave their tickets behind in the old one. A group that regresses after that gets a ticket in the new project.

Nexul picks the deploy from its own deploy records and clock: the stack's newest deploy that had gone healthy when the event arrived. The `release` an SDK sends is never used for it. Nexul records the commit each deploy built, not every commit since the deploy before it or who wrote them, so the suspect is that one commit. Compare it with the previous deploy's on the stack's deploy list to see everything that shipped.

## What Nexul keeps

Nexul keeps each group's newest event, and only these fields of it: level, platform, release, environment, server name, message, up to 3 exceptions with up to 30 frames each (file, module, function, line, and whether it is the app's own code), up to 20 tags, and the request's method and URL without its query string. Request bodies, headers, cookies, query strings, user details, breadcrumbs and local variables are never stored, whatever the SDK sends. In what it keeps, the password and query string of any URL are masked: `postgres://app:s3cret@db/shop` is kept as `postgres://[redacted]@db/shop`.

The Errors tab takes **Read container logs**, but a new group's ticket copies the newest event's trace, message, tags and request line into the project, where everyone who reads its tickets can see them. If your app puts secrets in exception messages, keep that in mind before turning tracking on for a stack whose project more people can see than its logs. Nothing in an event can mention a person: an `@` in the ticket's text is shown as `＠`.

Transactions, sessions, client reports and attachments are accepted and dropped.

## Limits

Each DSN takes at most 120 events a minute and opens at most 20 new groups an hour, and a stack keeps at most 500 groups seen in the last 30 days. Every envelope counts toward the 120, whatever it carries. Past any of these, Nexul answers `429` with `Retry-After` and `X-Sentry-Rate-Limits`, and the SDK holds back its events until then. An envelope can be up to 1 MB, plain, gzip or deflate.

A group not seen for 30 days drops off the tab and is deleted within a day; its ticket stays.

## From an agent

`error_group_list` with a `stack_id` returns the stack's DSN, as `dsn_url`, and its groups. `error_group_update` resolves, archives or reopens a group with `id` and `status`, or switches the stack's tracking with `stack_id` and `tracking`.

Each new group publishes `error.group_created`, a status change or a count catching up publishes `error.group_updated`, and a regression publishes `error.regressed` with the deploy and its commit, which [automations](/docs/guide/automations/) can follow. In `error_group_list`, `first_deploy` and `regressed_in` name those deploys.
