---
title: Visual checks
description: Compare pictures of your pages with the ones you approved, on the ticket that changed them.
sidebar:
  order: 11
---

A change can pass every test and still push a button off the screen. With visual checks on, a ticket has a **Visual** tab that shows each page you care about as it looks on the ticket's preview, beside the picture you last approved.

Nexul has no browser of its own, so it doesn't take the pictures. An agent testing the ticket does, or you do.

## Choose the pages

In the project's **Settings → Repositories**, under **Visual checks**, list your pages, one path per line, such as `/` and `/settings`. A project can list 20. You need to be able to change the project's settings.

Every ticket of the project then has a **Visual** tab. It lists each page at 768, 1024 and 1440 pixels wide, and a page without a picture says **No picture yet**. Clear the list and the tab goes away.

## Add pictures

An agent that reads the ticket is told which pages to picture and how to hand them over, so a [play](/docs/guide/plays/) such as **Test with AI** can add them while it tests the preview. By hand, press **Add picture** on a row and pick a file.

A picture has to be:

- a PNG of at most 4 MiB
- as wide as the row says, or two or three times that from a dense screen
- at most about 8 million pixels, so picture what fits the window, not the whole length of a long page

A new picture replaces the ticket's last one for that page and width. Each shows who added it and, when the preview has a deploy, the commit it ran.

If a page needs a sign-in, whoever takes the picture has to sign in to the preview first.

## Compare and approve

| The row says | What it means |
|---|---|
| **New, nothing approved yet** | Nobody has approved a picture of this page at this width. |
| **1,204 pixels changed** | It differs from the approved picture. **Side by side** shows both; **Differences** lights what changed in red. |
| **Differs from a newer approval** | Someone approved another picture since this one was added. Add it again to get a count. |
| **Same as approved** | Every pixel matches. |

Press **Approve** to make a picture the one to compare with from now on. That counts for every ticket of the project right away, not only once this one merges. **Undo approval** brings the picture approved before it back.

Only a person signed in to the web app can approve or undo; an agent or a token can't. You need to be able to edit tickets. If a change is wrong, press **Fail** on the ticket to send it back.

Every changed pixel counts, so a clock, an animation or random data makes a page differ each time. List pages that look the same twice.

## How long pictures are kept

- A ticket's pictures go after 30 days, or sooner once a project's tickets hold 512 MiB of them; the oldest go first.
- Approved pictures stay. Nexul keeps the last three for each page and width, so you can undo.
- A page you take off the list keeps its approved pictures for 30 days, in case you put it back.

Files attached to a ticket are never touched by this.

## From an agent

`project_update` with `visual_pages` sets the list. `ticket_get` returns `visual` with the pages, the widths and each picture's state. `attachment_create` with `ticket_id`, `visual_page` and `visual_width` adds a picture, and `attachment_get` reads one by its `src`.
