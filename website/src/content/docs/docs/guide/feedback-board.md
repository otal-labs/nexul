---
title: Feedback board
description: A public page where your users post feature requests, vote and comment, and you turn the good ones into tickets.
sidebar:
  order: 12
---

A project can have a **feedback board**: a public page on your instance where anyone with its address posts requests, votes on them and comments, without an account. They can sign in with a link in their mail if you allow it. You read every request in Nexul and promote the ones you take on to a ticket. The board then shows how far that ticket has come.

Nothing is public until an Owner switches the board on.

## Set it up

1. Open the project's settings and choose **Feedback board**.
2. Give the board a title, such as your product's name, and switch **Public** on.
3. Save. The board gets an address under `/pub/feedback/` on your instance. Copy it and link it from your product's site or app.

Only someone with **Publish the project's intake form and feedback board** (`tickets:publish`) can do this, and only signed in as themselves, in the web app or the phone app: an access token, an automation or an agent can't. No shipped role holds it, so it's the Owner's until they give it to a role.

Switching the board off stops the address working at once. Switching it on again gives it a new address, so an old link never comes back.

## What visitors see and do

- The board's title and its requests, most voted first, each with its votes, comment count and state.
- A request's own page with its details and comments.
- A form to post a request (a title of up to 120 characters and details of up to 2,000), a **Vote** button, and a comment form (up to 1,000 characters).

A request's state is **Open** until you promote it, then **Planned**, **In progress** or **Shipped** as its ticket moves through the board's stages. The column's own name, the ticket's key, its people and everything else about the ticket stay private.

A visitor who hasn't signed in is counted by their network address (for IPv6, their /64 network), and one who [signed in](#sign-in-with-an-email-link) by their email address. Each address gets one vote per request, and every write is bounded per day:

| What | Per address | Per board |
| --- | --- | --- |
| Requests | 3 | 100 |
| Votes | 50 | 1,000 |
| Comments | 10 | 300 |

Past a bound the visitor is told to try again tomorrow. A post sent from another website's page is refused, so a page elsewhere can't make its visitors vote. Titles, details and comments with invisible characters are refused. The board's pages also share the same per-address rate limit as your public doc sites and status page. Nexul stores a keyed hash of the network address, never the address itself. If your instance sits behind a proxy, set `NEXUL_TRUSTED_PROXIES` so visitors aren't all counted as the proxy; the settings card warns you when it isn't set.

## Sign in with an email link

Off until you switch **Sign-in by email link** on in the board's settings, and possible only once the instance's [mail](/docs/guide/email/) is on and its address is set. The board then offers a **Sign in** form. A visitor types their email address, opens the link that arrives and presses **Sign in**. The link works once, for 30 minutes, and opening it alone does nothing, so a mail scanner spends nothing. They stay signed in on that browser for 30 days.

Signing in stays optional: the board works as before without it, within the same daily bounds. A signed-in visitor's votes count once for their email address, whatever network they are on, and the bounds count for that address. A vote they cast before signing in stays counted for their network.

Links are bounded too: 5 a day from one network address, 3 a day to one mailbox (`bob+1@example.com` counts as `bob@example.com`), 100 a day for the board and 300 for the whole instance. Past one mailbox's limit the page still says to check the mail, but none goes, so nobody can find out whether an address asked today.

## Mail when a request ships

With sign-in on, switch **Mail when a request ships** on as well. When a promoted request's ticket is done, everyone who posted it or voted on it while signed in gets one mail with the request's title and a link to it. It goes once per request, even if the ticket is reopened and done again. Someone who only commented gets none. Nothing goes out while the instance's mail, the board or this switch is off, and turning it on again later doesn't send what was missed. Each mail is checked again just before it goes, so archiving the request, reopening its ticket or a visitor stopping the mails holds back what hasn't been sent.

Every mail ends with a link to stop these mails, which also deletes the visitor's address from the board.

## What happens to a visitor's email address

- **When it is stored:** once a visitor uses their link, never for asking. Someone who never signs in leaves none.
- **Where:** in your instance's database, encrypted with the instance's key, and so also in its backups. Beside it is a keyed hash that ties their votes together.
- **Who can read it:** only the visitor, on the board's own page. No page, API, agent or export shows it to your team, the Owner included. Whoever runs the server holds the database and the key, and could decrypt it.
- **Where it goes:** to the mail server your instance sends through, with each mail.
- **How it goes away:** at once when the visitor presses **Delete my address** or stops the mails, when you switch sign-in off, or when the project is deleted; and by itself a year after they last signed in. A backup keeps it until that backup is deleted. Their votes and requests stay, under the hash, for as long as the board [keeps things](#how-long-things-are-kept).

## How long things are kept

**Keep for** in the board's settings says how long, 90 days on a new board. You can pick 30, 90 or 180 days, 1 year or for good; a board made before this setting keeps everything for good until you change it.

- **An archived request** is deleted that long after you archived it, with its votes and comments. **Restore** it before then to keep it. A ticket you promoted it to stays.
- **A visitor who didn't sign in** leaves a keyed hash on what they post, vote on or comment on. It is removed once the post is that old. The post stays, and the vote still counts, though the same address could then vote on that request again. One who signed in keeps theirs until their email address goes.
- **An open request** and its comments are never deleted.

Nexul looks once an hour, so picking a shorter time deletes what is past it within the hour. A backup keeps it until that backup is deleted.

## Moderate requests

Under the settings card, **Requests** lists every request, archived ones last.

- **Promote** files the request as a ticket in the project's first column. A visitor wrote its title and details, so agents are told so in every prompt, and no auto play starts on it.
- **Archive** takes a request off the public board; **Restore** puts it back.

## On the phone

The project's settings on the phone have the same **Feedback board** card: the **Public** switch, the address with **Open** and **Copy**, the title (saved when you leave the field), and **Requests** with **Promote**, **Archive** and **Restore**. It says how long archived requests are kept; you change that on the web. New requests, votes and comments show up as they happen.

## Not yet

The two mail switches on the phone, a public roadmap page, merging duplicate requests and a custom domain come later.
