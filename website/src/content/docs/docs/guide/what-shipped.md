---
title: What shipped
description: See the tickets finished and the deploys of a project over the last week, and get a weekly digest in your inbox.
sidebar:
  order: 9
---

People who were not in every thread ask what shipped this week. Nexul answers from the records it already keeps: the tickets that reached a done column or were finished by a merged pull request, the pull requests linked to them, and the deploys that ended, with the commit each one built.

Each person sees only what they may read. Tickets need the right to read tickets in the project, and deploys the right to read a stack's deploys.

## On the home page

The workspace home shows **Shipped this week** for the project the sidebar shows: the last seven days, each ticket with its key and its pull requests (`#12 merged`), and each deploy with how it ended and its commit. A line opens its ticket or its deploy. Up to 50 tickets and 50 deploys are listed, with a count of the rest.

## A weekly digest in your inbox

The digest is off for everyone until you turn it on for yourself:

1. Open **Settings → Notifications**.
2. Under **Weekly digest**, switch on **What shipped**.

Each Monday at midnight, in the timezone your account keeps (UTC when it has none), Nexul files one inbox item per project where something you can read shipped in the week before, such as *Shipped in Web last week: 4 tickets, 2 deploys*. The first one is the week that ended last. Opening it lists those days again, as you can read them now. If you change your timezone, the next digest starts where the last one ended, and when that is more than a week its title says so: *Shipped in Web since your last digest: 5 tickets*. After your server was off for more than a week, you get the latest week alone. A quiet week files nothing.

Nexul assembles the digest itself, from titles and counts: no play runs, and nothing leaves the instance except what every inbox item does. The item's title holds counts only, never a ticket's title, so a [missed-item email](/docs/guide/email/) or a phone notification of it names no ticket.

Turn the switch off to stop it. Nothing else is kept about you: the items themselves are never copied.

## On the phone

In the phone app, **More → Your settings → Notifications** has the same **Weekly digest** switch. Tapping a digest in the **Inbox** opens its week: the tickets with their keys and pull requests, then the deploys with how each ended and its commit. Tap a line to open its ticket or deploy. The home page's **Shipped this week** list stays in the web app.

## Over MCP

- `project_get` with `shipped_since` (a date such as `2026-12-01`), and optionally `shipped_until`, adds `shipped` to the project: the same tickets, pull requests and deploys, at most 92 days at a time.
- `notification_update` with `shipped_digest` `true` or `false` turns your own weekly digest on or off.

Over HTTP the same read is `GET /api/projects/{id}/shipped?since=&until=`.
