---
title: Phone app
description: Install the Nexul app on your phone and sign in by scanning a code from the web app.
sidebar:
  order: 13
---

The web app is built for tablets and desktops. On a phone, use the Nexul app: your inbox, chat, your calendar, the board, deploys and their logs, and docs. It ships for Android, and for iPhone through SideStore. It isn't in an app store; you install it from GitHub.

## Install it

The app's releases are tagged `phone-v<version>-beta` on the [releases page](https://github.com/otal-labs/nexul/releases). Each one holds both files.

**Android:**

1. On the phone, download `nexul-android-<version>.apk` from the newest phone release. Opening the web app on an Android phone shows a **Get the Android app** link to the same page.
2. Open the file. Android asks you to allow installs from your browser the first time.
3. Install. A newer APK installs over the old one and keeps you signed in.

**iPhone:** download `nexul-ios-<version>.ipa` and install it with SideStore, which signs it with your own Apple ID. With a free Apple ID, SideStore needs to refresh the app every 7 days, and the iPhone app gets no push notifications.

## Sign in

The phone signs in with a code from a computer where you're already signed in. There's no password to type.

1. In the web app, open **Settings → Security** and press **Generate code** on the **Phone app** row of **Connect a device**.
2. In the app, press **Scan the code** and point the camera at the QR code. Your phone's own camera app works too.
3. The card in the web app shows your phone as connected.

The [Welcome wizard](/docs/guide/welcome-wizard/)'s **Get the phone app** step shows the same code, for anyone whose role gives that step.

The code works once, for two minutes. If it runs out, press **New code**. Without a camera, press **Enter it by hand** in the app and type the instance address and the 12-character code shown under the QR code.

The phone stays signed in for 90 days after you last used it. It shows under **Devices** with its model, in the web app and in the app's **More → Your settings → Devices**. Sign it out from either.

## What's on the phone

- **Inbox**: your notifications. **Mark all read** clears them; swipe one to the left to mark just that one read without opening it, or swipe a read one to put it back as unread. A screen reader gets the same as **Mark read** and **Mark unread** actions on the row. A [proposed memory](/docs/guide/memories/#proposed-memories) notice opens the project's open proposals, each with its ticket, evidence and lesson, to **Accept** or **Dismiss**.
- **Chat**: your channels, direct messages, and threads. Read and reply, with code blocks shown as scrolling code, open an agent's notes, and read a bot's posts with their embeds. When an agent hands work to another agent, tap the pill under its reply to read that agent's conversation: each stretch of work folds under how long it took and what it did, with a check, a warning when a step failed, or the spinner while it runs. Tap one to see its steps. A message to `@Agent` while it's busy goes into the turn it's working on; hold **Send** to queue it behind that turn instead. In a ticket's thread, `@Agent ` lists the ticket plays you may run, narrowed as you type; tap one to put its name in, and sending starts that play on the ticket. When another member's agent asks your Agent a question, the line under it says where the question stands, and **Let my Agent answer** or **Decline** decides it; its inbox notice opens the conversation. Hold one of your own messages to **Edit** or **Delete** it. Edit puts the text back in the composer, where **Save** sends the change and **Cancel** drops it. Delete asks first and is permanent: the message goes for everyone in the conversation. With a screen reader, the same two are actions on your message.
- **Board**: a project's tickets by status. Show only tickets where you're developer or tester, **Assign to me**, **Open thread**, or [run a play](/docs/guide/plays/#on-the-phone) and follow it. A role that can only read tickets sees no way to change a status or assign one; a role set to show locked actions sees them dimmed, and a tap says why. Each status is a section you can fold or open with a tap on its name; Done starts folded, and the app remembers your folds for each project. To move a ticket to another status, hold its row until it lifts and drop it on a status along the bottom, or open the ticket and pick one under **Status**. An urgent or high-priority ticket carries its mark beside the key, as on the web; open the ticket to set or clear its priority under **Priority**. A ticket an agent has claimed shows a lock beside its key, which turns open and amber once the claim lapses; the ticket's **Claimed** row shows who holds it and until when, and **Release** frees it for anyone who can edit the ticket. While a play runs on a ticket or doc, a line above its text names the play, who started it and how long ago, or says it waits for an answer; tap it to open the run. It goes away when the run ends. A parent ticket's row counts its done sub-tickets (2/3); the ticket itself lists its parent and its sub-tickets, with how many are done, and a tap opens one. Sub-tickets are linked and unlinked on the web. **Merge into…** folds a duplicate into the ticket you pick: it closes, and its thread, files, links and the rest move over; the ticket shows **Merged into**, the other one **Merged from**, each with **Un-merge**, and a merge an agent proposed waits under **Merge proposed into** with **Merge** and **Dismiss**. Each asks first. Tap a box in a ticket's description to tick or untick it, as in the web editor; a role that can only read tickets sees the boxes without ticking them. The ticket's **Evidence** lists the same rows as on the [web](/docs/guide/docs-tickets-and-board/): each linked pull request's checks, CI test reports, the newest test result with its screenshots, the newest agent note, the Definition of done count and the test history, each greyed with **older commit** as soon as the pull request moves on. A proven ticket's row carries the green shield beside its key. Labelling why a test failed stays on the web. **Views** lists your saved views and the ones shared with the project, each with how many tickets it keeps; open one to filter the board by it, and the ticket count and stage bar under the project name count only its tickets, or pick **All tickets** to go back. Views are saved, shared and deleted on the web.
- **Deploys**: your stacks and their deploys, with the deploy log and each service's live logs. A deploy that is waiting or running has **Cancel deploy** under its title, for whoever may deploy the stack; the confirm names the stack, and the runner stops the deploy where it is. **Redeploy** and **Cancel deploy** follow the same rule as the Board: hidden without the permission, or dimmed for a role set to show locked actions, where a tap says why. A stack that runs an image can be redeployed from here; one built from a compose file redeploys from the web. A stack also charts its [CPU and memory](/docs/guide/stacks-and-deploys/#resources) over the last hour, day or week, every service together or one picked, with a dashed line at each deploy. Its [runbooks](/docs/guide/stacks-and-deploys/#runbooks) are listed above its services, each opening its doc.
- **More**: **Search**, the same workspace search as the web's command palette for the tickets, docs, pull requests, stacks and channels you can open, grouped by kind with tickets and docs that only mention your words under **In text** (a pull request opens its ticket; automations, memories and releases are found on the web); the calendar, docs to read and, where a doc has [questions to answer](/docs/guide/docs-tickets-and-board/#clarify-a-doc), to answer, with their comment threads to read, answer and resolve, their [change requests](/docs/guide/docs-tickets-and-board/#change-requests) to accept or decline, a **Public** row under the title of a doc in a [published folder](/docs/guide/public-docs/#publish-a-folder), with its public address, **Share link** at the foot of each doc to [make, copy and revoke](/docs/guide/public-docs/#share-one-doc-by-link) its read-only links, **Report a problem** at the foot of each doc to [send feedback](/docs/guide/docs-tickets-and-board/#report-a-problem) to its board, and the project's [trash](/docs/guide/docs-tickets-and-board/#trash) at the foot of the list, [plays](/docs/guide/plays/#on-the-phone) with what runs now, runners (the machines you are on), [backups](/docs/guide/backups/#on-the-phone) for whoever may read the instance's settings, read-only, the [audit log's hash chain](/docs/guide/audit-log/#check-nobody-changed-it) to check and copy its head, for whoever may read the audit log, and your settings: appearance, devices, and which workspace the app shows. A ticket or doc mentioned in a doc or ticket opens when you tap it; one you can't open shows its title with a lock and doesn't open. An [HTML page](/docs/guide/docs-tickets-and-board/) in a doc or ticket shows as the page, as on the web. The calendar lists the next 30 days of your meetings and the tickets due, by day and in the phone's own time zone. Open a meeting to see who is invited and to accept or decline; creating and changing meetings stays on the web. A meeting invite, cancellation or reminder in the inbox opens the meeting. A disk notice in the inbox opens the machine's disk and memory over the last day, with its disk rule; switching the rule on or off stays on the web.

The Board, Deploys and docs show the projects you're in. Until a project lists you or one of your roles, the app has no Board or Deploys tab, and chat and the inbox work as usual.

While the app is open, everything on it updates as it changes. If the connection drops, the app catches up on what it missed when it reconnects, and again each time you bring it back to the front.

## Updates

Most updates arrive by themselves: the app checks when it starts and uses the new version from the next start. A bigger change ships as a new APK or IPA on the releases page; install it over the old one.

If your instance runs a Nexul version older than the app needs, the app says so and names the version. Ask whoever runs the instance to [upgrade](/docs/guide/upgrade/), then press **Retry**.
