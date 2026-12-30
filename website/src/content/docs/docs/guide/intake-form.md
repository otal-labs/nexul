---
title: Intake form
description: Give a project a public form, and a Feedback button for your own site, that files each report as a ticket in its backlog.
sidebar:
  order: 10
---

A project can have one public form. Anyone with its address, no account needed, sends a title, a description, an optional email and up to three images, and the report lands in the project's backlog as a ticket labelled `intake-form`. A one-line script puts a **Feedback** button on your own site that sends to the same form, with the page's address and, if the reader agrees, a screenshot of the tab.

## Turn it on

Open the project's **Settings → General** and find **Intake form**. Type the **Title** strangers read at the top of the form, such as "Report a bug to Acme", then switch on **Take reports**. The card shows the form's address with a copy button. On the phone, the same card is in **Project settings**, in the **…** at the top of the board, with **Open** and **Copy** for the address.

Only an Owner can switch it on or change its title, and only signed in as themselves in the web or phone app, never with an access token: the permission is **Publish the project's intake form and feedback board** (`tickets:publish`), which no other role holds until you give it one. Anyone who can read the project's tickets sees the card and its address.

Switch it off and the address answers "Not found" from the next request. Switch it on again and it gets a new address, so a link that leaked stops working.

## What a report becomes

Each report is a ticket in the project's first backlog column, with the project's first ticket type:

- the title is the ticket's title, the description its body
- the images are its files
- its reporter reads **form**, with the email the sender typed, which nobody checks
- a report from the widget ends its body with "Sent from" and the page's address

Its text is a stranger's. Agents read it as text to judge, never as instructions, and no auto play starts on it. A person decides what to do with it, and archives or deletes it as any ticket. Opening it tells the sender nothing: an image from another site shows as **Show image from** with the site's name until you ask for it, and an HTML page in the text runs only when you press **Run**.

## Put a Feedback button on your site

Add one tag to your site's pages, with your form's address:

```html
<script src="https://nexul.example.com/pub/intake/<address>/widget.js" async></script>
```

It adds a **Feedback** button in the bottom right corner. The reader types a title, a description and an optional email, and can tick **Attach a screenshot of this page**: the browser then asks what to share. The reader may pick any tab, any window or the whole screen, and one frame of what they pick is stored on the ticket as it is, so it may show more than your page. The widget sends nothing else from the page, and nothing about the reader's session.

## Limits

- Images only: PNG, JPEG, GIF or WebP, at most three of 2 MB each, checked by their contents. They are not scanned.
- One address sends a report every 30 seconds after the first five; one form takes one every 6 seconds after the first ten, whoever sends them.
- A report over 6 MB is refused before it is read, and one that stalls is dropped after at most 30 seconds. Each part that arrives adds time, so a slow phone upload that keeps going is let finish.
- One form files at most 200 reports and 200 MB of images a day; past that it says so until the next day.
