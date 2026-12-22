---
title: Feedback board
description: A public page where your users post feature requests, vote and comment, and you turn the good ones into tickets.
sidebar:
  order: 12
---

A project can have a **feedback board**: a public page on your instance where anyone with its address posts requests, votes on them and comments, without an account. You read every request in Nexul and promote the ones you take on to a ticket. The board then shows how far that ticket has come.

Nothing is public until an Owner switches the board on.

## Set it up

1. Open the project's settings and choose **Feedback board**.
2. Give the board a title, such as your product's name, and switch **Public** on.
3. Save. The board gets an address under `/pub/feedback/` on your instance. Copy it and link it from your product's site or app.

Only someone with **Publish the project's feedback board and moderate its requests** (`tickets:publish`) can do this, and only signed in as themselves, in the web app or the phone app: an access token, an automation or an agent can't. No shipped role holds it, so it's the Owner's until they give it to a role.

Switching the board off stops the address working at once. Switching it on again gives it a new address, so an old link never comes back.

## What visitors see and do

- The board's title and its requests, most voted first, each with its votes, comment count and state.
- A request's own page with its details and comments.
- A form to post a request (a title of up to 120 characters and details of up to 2,000), a **Vote** button, and a comment form (up to 1,000 characters).

A request's state is **Open** until you promote it, then **Planned**, **In progress** or **Shipped** as its ticket moves through the board's stages. The column's own name, the ticket's key, its people and everything else about the ticket stay private.

Nobody signs in, so the board counts visitors by their network address (for IPv6, their /64 network). Each address gets one vote per request, and every write is bounded per day:

| What | Per address | Per board |
| --- | --- | --- |
| Requests | 3 | 100 |
| Votes | 50 | 1,000 |
| Comments | 10 | 300 |

Past a bound the visitor is told to try again tomorrow. A post sent from another website's page is refused, so a page elsewhere can't make its visitors vote. Titles, details and comments with invisible characters are refused. The board's pages also share the same per-address rate limit as your public doc sites and status page. Nexul stores a keyed hash of the address, never the address itself. If your instance sits behind a proxy, set `NEXUL_TRUSTED_PROXIES` so visitors aren't all counted as the proxy; the settings card warns you when it isn't set.

## Moderate requests

Under the settings card, **Requests** lists every request, archived ones last.

- **Promote** files the request as a ticket in the project's first column. A visitor wrote its title and details, so agents are told so in every prompt, and no auto play starts on it.
- **Archive** takes a request off the public board; **Restore** puts it back.

## On the phone

The project's settings on the phone have the same **Feedback board** card: the **Public** switch, the address with **Open** and **Copy**, the title (saved when you leave the field), and **Requests** with **Promote**, **Archive** and **Restore**. New requests, votes and comments show up as they happen.

## Not yet

Signing in with an email link, emailing everyone who posted or voted when a request ships, a public roadmap page, merging duplicate requests and a custom domain come later.
