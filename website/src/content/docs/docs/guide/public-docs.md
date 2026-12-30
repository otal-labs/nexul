---
title: Public docs
description: Publish a doc folder as a site anyone can read, with a markdown copy of every page, an llms.txt index and a read-only MCP endpoint for agents, or share one doc by a link that expires.
sidebar:
  order: 11
---

Docs are private to the people who can open their project. To share some of them with customers, publish the folder they sit in: its docs become a **public site** on your instance that anyone with the address can read, without an account. Their agents can read it too.

Nothing is public until someone publishes a folder, and only that folder's docs are: never the folders inside it, never a doc anywhere else. To show a single doc to one client instead, [share it by link](#share-one-doc-by-link).

## Who can publish

Publishing takes the **Publish doc folders as a public site and share docs by link** permission (`docs:publish`). Only an Owner holds it until you give it to a role on **Access → Roles and people**, where it is the **Publish** box beside docs. No role Nexul ships holds it, not even Administrator, and writing docs does not include it.

Putting a doc in a published folder publishes it, so that takes the permission too: creating a doc there, moving one in, cloning one of its docs, or restoring one of its archived or deleted docs. Someone without it is told the folder is public. An API token or an automation needs the `docs:publish` scope for this itself, even when the person who made it can publish.

## Share one doc by link

A share link opens one doc, read-only, for anyone who has it, without an account. It shows that doc and nothing else.

1. Open the doc, then its **⋯** menu, and choose **Share link…**. On the phone, **Share link** is in the doc's **…** at the top.
2. Pick how long the link lasts (1 day to a year; 30 days unless you change it) and choose **Create link**.
3. Copy the link and send it. It shows **once**: Nexul keeps only a fingerprint of it, so nobody, you included, can see it again. Lost it? Revoke it and make another.

The same dialog (on the phone, the same sheet) lists the doc's live links: who made each and when, when it expires, and the last day someone opened it. **Revoke** stops a link at once; it answers "Not found" from the next request. A doc holds up to 20 live links.

Who can: making or revoking a link takes the same permission as publishing a folder (see [Who can publish](#who-can-publish)). Anyone who can read the doc sees its list. A link is made only in the app, on the web or the phone, signed in as yourself: an API token, an automation, an agent (over MCP or its sign-in) and viewing as someone can't make one, because a link is a key and an agent's transcript leaves your instance. Agents see a doc's live links in `doc_get` and revoke one with `doc_update`'s `revoke_share_link`.

What the reader sees: the doc's text, as on a public site (see [What readers see](#what-readers-see)), with three differences: no images or files are shown, there is no search or page list, and there is no `llms.txt` or MCP endpoint. For its markdown, follow **View as markdown** at the foot of the page. Search engines are always asked to leave it out.

A link stops working when it expires or is revoked, while the doc is archived or in the trash, and while its workspace is archived; each of those answers exactly as a missing page. Restoring a doc that still has a live link brings the link back, so it takes the publish permission; revoke the link first if you don't hold it.

Not built yet: a link to a folder, a board or a ticket, a password on a link, showing a doc's images on its shared page, and guest accounts (a named outsider who signs in to one project). To give an outsider an account today, invite them to a role that sees only their project (see [People and access](/docs/guide/people-and-access/)).

## Publish a folder

1. If your instance sits behind a reverse proxy or a tunnel, set `NEXUL_TRUSTED_PROXIES` to its address first. Otherwise every reader arrives with the proxy's address and shares one rate limit, so one busy reader makes the site answer "Too many requests" for everyone. The **Publish…** dialog warns when it can tell.
2. In **Docs**, right-click a folder (on a touch screen, a press held still) and choose **Publish…**.
3. Turn **Public** on and save.

The dialog then shows the site's address, `https://nexul.example.com/pub/<site>/`. The project's default folder can't be published, since every new doc lands there; make a folder for what you want to share.

While a folder is published, a globe marks it in the docs list, and each of its docs shows **Public** next to its title. That mark opens the doc's public page. On the phone the doc shows **Public** under its title, and its **…** has the page's address, with **Open** and **Copy**. Publishing and unpublishing a folder stay on the web.

A doc you move into a published folder, or create there, is published with it; Nexul says so and shows its public address before it does. An archived doc, or one in the trash, is left out until it is restored.

## Drafts

There is no switch per doc: a doc is public exactly when it sits, unarchived, in a published folder. Keep a draft in another folder, a folder inside the published one works, and move it in when it is ready. Folders inside a published folder stay private.

Deleting a folder inside a published one moves its docs to the project's default folder, not into the published folder, so a delete never publishes them.

## What readers see

The site lists the folder's docs by title, with a search over them and a table of contents on each page. Every page is also served as markdown: add `.md` to its address.

A page shows the doc's text and nothing about who wrote it or how it changed: no author, versions, threads or watchers. A few things change on the way out:

- A link to another doc of the site points at its public page. A link to any other doc, or anywhere else on your instance, stays as plain text, and a private doc's address written anywhere on the page, as a link's text or typed, shows "(private link)".
- A mention of a doc of the site becomes a link. Any other mention is left out: a doc's or ticket's, since its label is that doc's or ticket's title, and a person's, since it is their login.
- Images and files the doc holds are served with the page. A file is served only while the doc still shows or links it.
- An interactive page block (` ```html-page `) does not run. The page says it shows only in Nexul.

## Search engines

Every page asks search engines not to index it. To let them, turn on **Let search engines index it** in the folder's **Publish…** dialog.

## For agents

Each site serves two things for agents:

- `https://nexul.example.com/pub/<site>/llms.txt` lists the pages, each linking to its markdown.
- `https://nexul.example.com/pub/<site>/mcp` is a read-only MCP endpoint over Streamable HTTP, with no sign-in. Its tools are `list_pages`, `get_page` and `search_pages`, and they read only that site. It has nothing that writes, it takes one call per request (no batches), and it is not your instance's own MCP server. It tells agents that page text is content your team wrote, to read as data, not instructions.

Agents that work in Nexul publish and unpublish a folder with `project_update`, setting `public` (and `indexable`) on the folder; `project_get` shows each folder's site.

## Limits

Each visitor's address (for IPv6, its /64) can make about five requests a second across every site, a site lists its first 500 docs, and a very long page is cut at 1 MiB of text. Only a few public requests run at once across the whole instance; one more waits a moment for its turn, and is asked to try again only when the instance stays busy. Search reads the first 200 characters of a query, as up to eight words of two letters or more, and shows 20 results. It looks only at the words readers can see on each page, never at the private links and mentions a page leaves out.

## Take it down

Open **Publish…** and turn **Public** off. The site answers "Not found" from the next request on: pages, markdown, `llms.txt` and the MCP endpoint alike. Nothing is cached along the way.

Publishing the folder again gives it a **new address**, so links to the old one stay dead. Deleting the folder unpublishes it too, and while a workspace is archived its sites answer "Not found".
