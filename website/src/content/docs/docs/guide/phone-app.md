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

The code works once, for two minutes. If it runs out, press **New code**. Signing out the device it was made on ends it, and so does **Sign out everywhere else**; signing out another device doesn't. Without a camera, press **Enter it by hand** in the app and type the instance address and the 12-character code shown under the QR code.

The phone stays signed in for 90 days after you last used it. It shows under **Devices** with its model, in the web app and in the app's **More → Your settings → Devices**. Sign it out from either.

## What's on the phone

### Inbox

Your [lanes](/docs/guide/docs-tickets-and-board/#needs-you) are on top: **Needs you**, **Working**, **In review** and **To merge**, each with its count. Each row says why the ticket is there and opens it. A play waiting on your answer opens its run, and the pull request icon opens the pull request.

Your notifications are below them. **Mark all read** clears them. Swipe one to the left to mark just that one read without opening it, or swipe a read one to put it back as unread. A screen reader gets the same as **Mark read** and **Mark unread** actions on the row. Tapping a push notification from another workspace switches the app to that workspace and opens it there.

Some notices open the thing to decide:

- A [proposed memory](/docs/guide/memories/#proposed-memories) opens the project's open proposals, each with its ticket, evidence and lesson, to **Accept** or **Dismiss**.
- A [call waiting for your approval](/docs/guide/mcp-server/#ask-before-a-risky-call) opens the token's newest calls, each with its tool, its exact arguments (hidden characters shown as escapes) and where it stands. A waiting one takes **Approve once**, or **Deny** with the reason you type.
- A meeting invite, cancellation or reminder opens the meeting.
- A disk notice opens the machine's disk and memory over the last day, with its disk rule. Switching the rule on or off stays on the web.
- A secrets notice opens the repository's findings.
- A notice that you were put on call, or about a week someone asks about or took, opens the project's weeks, where you [hand over a week](/docs/guide/outages/#hand-over-a-week) or answer someone who asks you to take theirs.

### Chat

Read and reply in your channels, direct messages and threads, with code blocks shown as scrolling code. Open an agent's notes, and read a bot's posts with their embeds.

- **Your own messages.** Hold one to **Edit** or **Delete** it. Edit puts the text back in the composer, where **Save** sends the change and **Cancel** drops it. Delete asks first and is permanent: the message goes for everyone in the conversation. With a screen reader, the same two are actions on your message.
- **A ticket from a message.** Hold any message for [**Create ticket**](/docs/guide/chat-and-voice/#turn-a-message-into-a-ticket): pick a project you can file tickets in and a title, which starts as the message's first line. A message that already has a ticket shows its key and title underneath, for anyone who can see that ticket, and holding it offers them **Open ticket** instead.
- **Agents at work.** When an agent hands work to another agent, tap the pill under its reply to read that agent's conversation: each stretch of work folds under how long it took and what it did, with a check, a warning when a step failed, or the spinner while it runs. Tap one to see its steps.
- **A busy agent.** A message to `@Agent` while it's busy goes into the turn it's working on; hold **Send** to queue it behind that turn instead.
- **Plays from a thread.** In a ticket's thread, `@Agent ` lists the ticket plays you may run, narrowed as you type. Tap one to put its name in, and sending starts that play on the ticket.
- **Another member's agent.** When it asks your Agent a question, the line under it says where the question stands, and **Let my Agent answer** or **Decline** decides it. Its inbox notice opens the conversation.
- **Playwright traces.** A trace (a `.zip` in a thread) has **Steps**, which lists its actions with the error each one ended in, and **Share link**, which shares a link to the zip. Attaching a trace when you fail a test stays on the web.

### Board

A project's tickets by status. Each status is a section you can fold or open with a tap on its name. Done starts folded, and the app remembers your folds for each project.

- **Narrow it.** Show only tickets where you're developer or tester. **Views** lists your saved views and the ones shared with the project, each with how many tickets it keeps. Open one to filter the board by it, and the ticket count and stage bar under the project name count only its tickets; pick **All tickets** to go back. Views are saved, shared and deleted on the web.
- **Cycles.** A project running [cycles](/docs/guide/docs-tickets-and-board/) shows the cycle's days, days left and done count under the stage bar, and **Current cycle** keeps that cycle's tickets. Dates are set on the web.
- **Move a ticket.** Hold its row until it lifts and drop it on a status along the bottom, or open the ticket and pick one under **Status**.
- **What a row shows.** The play an agent runs or waits to run on it, the mark of an urgent or high-priority ticket, a lock on a ticket an agent has claimed (open and amber once the claim lapses), a parent's done sub-tickets (2/3), and the green shield of a proven ticket.
- **Permissions.** A role that can only read tickets sees no way to change a status or assign one. A role set to show locked actions sees them dimmed, and a tap says why.

The gear beside the project's name opens the project's settings: its [releases](/docs/guide/releases/#on-the-phone), [docs in git](/docs/guide/projects-and-repositories/#docs-in-git), [status page](/docs/guide/status-page/#on-the-phone), [feedback board](/docs/guide/feedback-board/#on-the-phone), [intake form](/docs/guide/intake-form/) and [mail address](/docs/guide/email-to-ticket/), and its **Repositories**, each with how its [secret scan](/docs/guide/projects-and-repositories/#scan-pushes-for-secrets) stands. Whoever may see the findings sees each repository's open count, opens its findings, and can **Dismiss** one with a reason or bring it back with **Restore** under **Show dismissed**.

### A ticket

**Assign to me**, **Open thread**, [assign an agent](/docs/guide/running-plays/#on-the-phone) under **Agent**, or [run a play](/docs/guide/running-plays/#on-the-phone) and follow it. Set or clear the priority under **Priority**.

- **A play at work.** While a play runs on a ticket or doc, a line above its text names the play, who started it and how long ago, or says it waits for an answer. Tap it to open the run. It goes away when the run ends.
- **Claims.** The **Claimed** row shows which agent holds the ticket and until when, and **Release** frees it for anyone who can edit the ticket.
- **Checkboxes.** Tap a box in the description to tick or untick it, as in the web editor. A role that can only read tickets sees the boxes without ticking them.
- **Sub-tickets.** The ticket lists its parent and its sub-tickets, with how many are done, and a tap opens one. They are linked and unlinked on the web.
- **Merging.** **Merge into…** folds a duplicate into the ticket you pick: it closes, and its thread, files, links and the rest move over. The ticket shows **Merged into**, the other one **Merged from**, each with **Un-merge**. A merge an agent proposed waits under **Merge proposed into** with **Merge** and **Dismiss**. Each asks first.
- **Where to test.** A ticket in a testing column shows it above the text: the address of its branch preview or shared test environment, which opens in your browser, and the commit its deploy runs, or *not deployed yet*.
- **Evidence.** The same rows as on the [web](/docs/guide/docs-tickets-and-board/): each linked pull request's checks, CI test reports, the newest test result with its screenshots, the newest agent note, the Definition of done count and the test history, each greyed with **older commit** as soon as the pull request moves on. A failed test in a CI report reads **Flaky** with how often it flips.
- **Why a test failed.** A failed result's button names the reason (Product bug, Flaky, Environment, Test data or Infra); tap it to change the label, as on the web. Labelling the newest result a product bug sends the ticket back to progress.

### Deploys

Your stacks and their deploys, with the deploy log and each service's live logs. **Catalog**, at the top of the tab, scores every stack on the [scorecard rules](/docs/guide/stack-catalog/#catalog-and-scorecards).

- **Cancel deploy** is under the title of a deploy that is waiting or running, for whoever may deploy the stack. The confirm names the stack, and the runner stops the deploy where it is.
- [**Diagnose**](/docs/guide/built-in-plays/#investigate-a-crash) is on a failed one, for whoever may run Investigate a crash on the stack's project, and starts that play on the deploy.
- **Redeploy** works for a stack that runs an image; one built from a compose file redeploys from the web. It and **Cancel deploy** follow the same rule as the Board: hidden without the permission, or dimmed for a role set to show locked actions, where a tap says why.

A stack's page also shows:

- its [CPU and memory](/docs/guide/stack-health/#resources) over the last hour, day or week, every service together or one picked, with a dashed line at each deploy;
- its [runbooks](/docs/guide/outages/#runbooks), each opening its doc;
- its services. One that is down reads **down**, with when it went down and why under it, and one that [runs unhealthy](/docs/guide/stack-health/#unhealthy-containers) reads **unhealthy** the same way. Tap that line for its [episode](/docs/guide/outages/#the-episode-page): whether it is still open or how long it lasted, its crash ticket, the deploy live before it, and its timeline, newest first, with **Show older** for the rest. The episode link in a crash ticket opens the same screen;
- with **Read container logs**, its [errors](/docs/guide/error-tracking/#groups-and-tickets), each with its count and when it was last seen, to resolve, archive or reopen;
- its [ownership](/docs/guide/stack-catalog/#ownership), read-only: the owner, the rules in order, whether CODEOWNERS is on and which of its owners map to nobody.

A resolved episode has **Write retrospective** for whoever may write docs in the stack's project, which writes its [retrospective](/docs/guide/outages/#retrospective) and opens it. Once written, **Open retrospective** opens it for anyone who can read it.

### More

- **Search** is the same workspace search as the web's command palette, for the tickets, docs, pull requests, stacks, channels, releases and memories you can open, grouped by kind. Tickets and docs that only mention your words are under **In text**, those found by [meaning](/docs/guide/search-by-meaning/) under **Close in meaning**, and a pull request opens its ticket. Automations and meetings are found on the web.
- **Calendar** lists the next 30 days of your meetings and the tickets due, by day and in the phone's own time zone. Open a meeting to see who is invited, accept or decline, and read and write its [call notes](/docs/guide/calendar/#call-notes), on a repeating meeting once its occurrence has started, with the tickets and docs they link (linking those stays on the web). **Subscribe** makes, resets or turns off your [calendar link](/docs/guide/calendar/#subscribe-from-another-calendar). Creating and changing meetings stays on the web.
- **Docs** are there to read, with the project's [trash](/docs/guide/docs-tickets-and-board/#trash) at the foot of the list. On a doc you can answer its [questions](/docs/guide/docs-tickets-and-board/#clarify-a-doc), read, answer and resolve its comment threads, accept or decline its [change requests](/docs/guide/docs-tickets-and-board/#change-requests), [make, copy and revoke](/docs/guide/public-docs/#share-one-doc-by-link) its read-only links with **Share link**, and send feedback to its board with [**Report a problem**](/docs/guide/docs-tickets-and-board/#report-a-problem). A doc in a [published folder](/docs/guide/public-docs/#publish-a-folder) has a **Public** row under its title, with its public address.
- **Memories**, for whoever may read them: each one with the line that says which copy agents read, as in [Review memory changes](/docs/guide/memories/#review-memory-changes). Publishing stays on the web.
- [**Plays**](/docs/guide/running-plays/#on-the-phone), with what runs now, and [**Automations**](/docs/guide/automations/#on-the-phone), read-only, with their runs and steps.
- **Computers** lists your [computers](/docs/guide/paired-computers/#add-a-computer) and has **Add a computer**, with its command and its line for an agent to copy.
- **Runners** lists the machines you are on.
- [**Notification destinations**](/docs/guide/notifications/), [**Exports**](/docs/guide/exporting/#on-the-phone), [**Backups**](/docs/guide/backups/#on-the-phone) and [**Play traces**](/docs/guide/logs/), each for whoever may use it on the web. Setting up a destination, an export or a backup stays there.
- **Audit log** checks the [hash chain](/docs/guide/audit-log/#check-nobody-changed-it) and copies its head, for whoever may read the audit log.
- [**Import**](/docs/guide/importing/), for the workspace's Owner.
- **Access review**, for whoever may read every account: the same rows as the web's [Review access](/docs/guide/people-and-access/#review-access), with **Disable** and **Remove account** on each but your own.
- **Your settings**: your name and sign-in accounts, appearance, devices, which workspace the app shows, the weekly digest and missed-item emails.

### Links and pictures

A ticket or doc mentioned in a doc or ticket opens when you tap it; one you can't open shows its title with a lock and doesn't open. An [HTML page](/docs/guide/docs-tickets-and-board/) in a doc or ticket shows as the page, as on the web.

The Board, Deploys and docs show the projects you're in. Until a project lists you or one of your roles, the app has no Board or Deploys tab, and chat and the inbox work as usual.

Tap an image or [drawing](/docs/guide/docs-tickets-and-board/#docs) in a doc, ticket or chat to open it full screen, then pinch or double-tap to zoom. Drawings are drawn and edited on the web. In chat, an image on another site shows as a link that opens it, so reading a message tells no other site.

The app keeps what you last saw on the phone, so a screen you opened before shows at once, even without a connection, and is brought up to date behind it. Logs, searches, approvals, a stack's variables and anything with a secret address in it are never kept. What you haven't opened for 30 days goes by itself, signing out deletes all of it, and so does losing access to a project or workspace, as soon as the app hears of it. It is left out of the phone's backups.

While the app is open, everything on it updates as it changes. If the connection drops, the app catches up on what it missed when it reconnects, and again each time you bring it back to the front.

## Updates

Most updates arrive by themselves: the app checks when it starts and uses the new version from the next start. A bigger change ships as a new APK or IPA on the releases page; install it over the old one.

If your instance runs a Nexul version older than the app needs, the app says so and names the version. Ask whoever runs the instance to [upgrade](/docs/guide/upgrade/), then press **Retry**.
