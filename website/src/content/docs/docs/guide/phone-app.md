---
title: Phone app
description: Install the Nexul app on your phone and sign in by scanning a code from the web app.
sidebar:
  order: 13
---

The web app is built for tablets and desktops. On a phone, use the Nexul app: your inbox, chat, the board, deploys and their logs, docs, plays and your calendar. It ships for Android, and for iPhone through SideStore. It isn't in an app store; you install it from GitHub.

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
2. In the app, press **Scan the code** and point the camera at the QR code. Your phone's own camera app works too. If you refused the camera before, **Open the phone's settings** takes you to where it's turned on.
3. The card in the web app shows your phone as connected.

The [Welcome wizard](/docs/guide/welcome-wizard/)'s **Get the phone app** step shows the same code, for anyone whose role gives that step.

The code works once, for two minutes. If it runs out, press **New code**. Signing out the device it was made on ends it, and so does **Sign out everywhere else**; signing out another device doesn't. Without a camera, press **Enter it by hand** in the app and type the instance address and the 12-character code shown under the QR code.

The phone stays signed in for 90 days after you last used it. It shows under **Devices** with its model, in the web app and in the app, under **Your settings → Devices** in the menu. Sign it out from either.

## What's on the phone

### Getting around

The bar at the bottom has **Inbox**, **Chat**, **Board** and **Deploys**, then the menu button. Press it, or hold any of the four, and the bar opens into the menu, the four still at its foot:

- your workspace's name, which switches to another workspace;
- **Search** and **Your settings**, as icons beside it;
- **Docs**, **Calendar**, **Plays**, **Automations**, **Memories**, **Computers** and **Runners**;
- **All**, the same list on a screen of its own, with **Instance** under it: **Notification destinations**, **Exports**, **Backups**, **Play traces**, **Audit log**, **Import** and **Access review**.

Each shows only to someone who may open it. On a screen with its own buttons or message field at the foot, such as a ticket or a conversation, those take the bar's place until you go back.

The mark in the circle beside the bar opens **Now**, for whoever may read plays. It turns while a play runs, and its number is how many runs wait for your answer. Answer them right there; below are the plays under **Running**, which open on a tap, and those under **Queued**, each with **Cancel**.

**Search**, also at the top of **Inbox**, **Chat**, **Board** and **Deploys**, is the same workspace search as the web's command palette, for the tickets, docs, pull requests, stacks, automations, channels, memories, meetings and releases you can open, grouped by kind. Tickets and docs that only mention your words are under **In text**, those found by [meaning](/docs/guide/search-by-meaning/) under **Close in meaning**, and a pull request opens its ticket.

### Inbox

Your [lanes](/docs/guide/docs-tickets-and-board/#needs-you) are on top, side by side: **Needs you**, **Working**, **In review** and **To merge**, each with its count. Tap one to see its tickets. Each row says why the ticket is there and opens it. A play waiting on your answer opens its run, and the pull request icon opens the pull request. With nothing in any lane, they aren't shown.

Your notifications are below them, under **Today**, **This week** and **Earlier**. News about one ticket or doc is one row: its title, then the last thing that happened and when. Opening it marks that news read. A question, an approval or a mention always has a row of its own. The check marks at the top are **Mark all read**. Swipe one to the left to mark just that one read without opening it, or swipe a read one to put it back as unread. A screen reader gets the same as **Mark read** and **Mark unread** actions on the row. Tapping a push notification from another workspace switches the app to that workspace and opens it there.

Some notices open the thing to decide:

- A [proposed memory](/docs/guide/memories/#proposed-memories) opens the project's open proposals, each with its ticket, evidence and lesson, to **Accept** or **Dismiss**.
- A [call waiting for your approval](/docs/guide/mcp-server/#ask-before-a-risky-call) opens the token's newest calls, each with its tool, its exact arguments (hidden characters shown as escapes) and where it stands. A waiting one takes **Approve once**, or **Deny** with the reason you type; a settled one keeps its arguments folded.
- A meeting invite, cancellation or reminder opens the meeting.
- A changed memory opens the memory, an automation that skipped an event opens the automation, and a due access review opens **Access review**.
- A disk notice opens the machine's disk and memory over the last day, with its disk rule. Switching the rule on or off stays on the web.
- A secrets notice opens the project's repositories, each opening its findings.
- A notice that you were put on call, or about a week someone asks about or took, opens the project's weeks, where you [hand over a week](/docs/guide/outages/#hand-over-a-week) or answer someone who asks you to take theirs.

### Chat

Your channels, direct messages and threads, those with something unread first and the latest talk on top. Under each name is the last message and who wrote it. Each kind shows eight, and the line under them opens the rest. Code shows in blocks that scroll. Open an agent's notes, and read a bot's posts with their embeds.

- **Under the text field.** **@** puts in `@Agent`, and the clock [schedules the message](/docs/guide/chat-and-voice/#schedule-a-message). With more than one computer, the screen icon picks which one `@Agent` runs on here.
- **At the top.** The headphones start a [huddle](/docs/guide/chat-and-voice/#huddles). **…** opens the conversation's [**Bots**](/docs/guide/bots/) and your **Scheduled messages**.
- **Your own messages.** Hold one to **Edit** or **Delete** it. Edit puts the text back in the field, where the check mark saves the change and **Cancel** drops it. Delete asks first and is permanent: the message goes for everyone in the conversation. With a screen reader, the same two are actions on your message.
- **A ticket from a message.** Hold any message for [**Create ticket**](/docs/guide/chat-and-voice/#turn-a-message-into-a-ticket): pick a project you can file tickets in and a title, which starts as the message's first line. A message that already has a ticket shows its key and title underneath, for anyone who can see that ticket, and holding it offers them **Open ticket** instead.
- **Agents at work.** When an agent hands work to other agents, one line over its reply says how long they worked and how many there were, such as **Worked for 48s · 2 sub-agents**, with a check, or a warning when one failed. Tap it for a row per agent, and a row for that agent's conversation, where each stretch of work folds under how long it took and what it did.
- **A busy agent.** A message to `@Agent` while it's busy goes into the turn it's working on; hold **Send** to queue it behind that turn instead.
- **Plays from a thread.** In a ticket's thread, `@Agent ` lists the ticket plays you may run, narrowed as you type. Tap one to put its name in, and sending starts that play on the ticket.
- **Another member's agent.** When it asks your Agent a question, the line under it says where the question stands, and **Let my Agent answer** or **Decline** decides it. Its inbox notice opens the conversation.
- **Playwright traces.** A trace (a `.zip` in a thread) has **Steps**, which lists its actions with the error each one ended in, and **Share link**, which shares a link to the zip. Attaching a trace when you fail a test stays on the web.

### Board

A project's tickets by status. The project's name at the top switches to another one. Each status is a section you can fold or open with a tap on its name. Done starts folded, and the app remembers your folds for each project.

- **What it shows.** Pick one along the top: **All**, **Mine** (you're developer or tester), **Current cycle**, or the view you opened. All and Mine count open tickets only. The app remembers your pick for each project.
- **Views.** **…** at the top, then **Views**, lists your saved views and the ones shared with the project, each with how many tickets it keeps. The one you open joins the row along the top; **All tickets** closes it. Views are saved, shared and deleted on the web.
- **Cycles.** A project running [cycles](/docs/guide/docs-tickets-and-board/) has **Current cycle**, which keeps that cycle's tickets under its name, days left, done count and days. Dates are set on the web.
- **Move a ticket.** Hold its row until it lifts and drop it on a status along the bottom, or open the ticket and tap its status.
- **What a row shows.** A ring for its status, the title, and then only what matters next: a turning mark while a play runs or waits to run on it, the mark of an urgent or high-priority ticket, a lock on a ticket an agent has claimed (open and amber once the claim lapses), the green shield of a proven ticket, and whoever acts next. Its key, type and labels are on the ticket.
- **Permissions.** A role that can only read tickets sees no way to change a status or assign one. A role set to show locked actions sees them dimmed, and a tap says why.

**…**, then **Project settings**, opens the project's [releases](/docs/guide/releases/#on-the-phone), [docs in git](/docs/guide/projects-and-repositories/#docs-in-git), [status page](/docs/guide/status-page/#on-the-phone), [feedback board](/docs/guide/feedback-board/#on-the-phone), [intake form](/docs/guide/intake-form/) and [mail address](/docs/guide/email-to-ticket/), and its **Repositories**, each with how its [secret scan](/docs/guide/projects-and-repositories/#scan-pushes-for-secrets) stands. Whoever may see the findings sees each repository's open count, opens its findings, and can **Dismiss** one with a reason or bring it back with **Restore** under **Show dismissed**.

### A ticket

Under the key and title are the ticket's status, priority, developer, agent, tester, type, release, claim, reporter and labels, then its text. Tap the status, the priority or the [agent](/docs/guide/running-plays/#on-the-phone) to change it, or the release to open it. The plus at the end sets a priority or an agent it doesn't have. What you pick shows at once; if the server refuses it, the old value comes back and the ticket says why.

**Message the thread**, at the foot, opens the ticket's thread, and **Assign to me** sits beside it while the ticket has no developer. **…** at the top has **Assign to me**, **Set priority**, **Assign an agent**, **Merge into…** and **Release claim**, each when it applies. The rest shows under the text only when there is something in it:

- **Working now.** Each play running on the ticket, with **Answer**, **Steer** or **Open**. Automatic runs waiting their turn are under **Queued**, and a play its [loop breaker](/docs/guide/auto-plays/#limits-on-automatic-runs) stopped under **Stopped**.
- **Sub-tickets.** The parent, and the sub-tickets with how many are done. A tap opens one. They are linked and unlinked on the web.
- **Merging.** **Merge into…** folds a duplicate into the ticket you pick: it closes, and its thread, files, links and the rest move over. The ticket shows **Merged into**, the other one **Merged from**, each with **Un-merge**. A merge an agent proposed waits under **Merge proposed into** with **Merge into** that ticket and **Dismiss**. Each asks first.
- **Pull request.** Each linked one with how its checks stand on the newest commit. A tap opens it, and **Open the failed check** the check that failed.
- **Where to test.** On a ticket in a testing column, the address of its branch preview or shared test environment, which opens in your browser, and the commit its deploy runs, or *not deployed yet*.
- **Evidence.** One line says how the newest test went. Tap it for the same rows as on the [web](/docs/guide/docs-tickets-and-board/): CI test reports, the newest test result with its screenshots, the newest agent note, the Definition of done count and the test history, each marked **older commit** as soon as the pull request moves on. A failed test in a CI report reads **Flaky** with how often it flips.
- **Why a test failed.** A failed result's button names the reason (Product bug, Flaky, Environment, Test data or Infra); tap it to change the label, as on the web. Labelling the newest result a product bug sends the ticket back to progress.
- **Run a play.** The [plays](/docs/guide/running-plays/#on-the-phone) you may run at this stage. Runs that ended fold under **Earlier runs**.

Tap a box in the description to tick or untick it, as in the web editor. A role that can only read tickets sees the boxes without ticking them.

### Docs

**Docs**, in the menu, lists a project's docs by folder, with the project's [trash](/docs/guide/docs-tickets-and-board/#trash) at the foot. With more than one project, the arrows at the top change it. A doc opens on its text; writing it stays on the web. When it has any, **Comments**, **Questions** and **Changes** sit beside **Doc** under the title, each with how many wait:

- **Comments**: read, answer and resolve its comment threads, or start one.
- **Questions**: answer its [questions](/docs/guide/docs-tickets-and-board/#clarify-a-doc).
- **Changes**: accept or decline its [change requests](/docs/guide/docs-tickets-and-board/#change-requests).

While a play runs on the doc, a line above the text names it, who started it and how long ago, and opens the run. The rest is in **…** at the top:

- **Comment on a passage** opens the doc's text to select the words you mean, then the comment.
- **Plays and runs** has the [plays](/docs/guide/running-plays/#on-the-phone) you may run on the doc and its runs.
- **Share link** [makes, copies and revokes](/docs/guide/public-docs/#share-one-doc-by-link) its read-only links.
- [**Report a problem**](/docs/guide/docs-tickets-and-board/#report-a-problem) sends feedback to the project's board.
- A doc in a [published folder](/docs/guide/public-docs/#publish-a-folder) also has its public address there, with **Open** and **Copy**, and reads **Public** under its title.

### Deploys

Your stacks, those that need a look first: a failed deploy, a service that is down or unhealthy, or a deploy under way, each with its reason. The rest are under **Healthy**, then **No deploys**. While any is failing or deploying, **All**, **Failing** and **Deploying** along the top narrow the list. **Catalog**, the clipboard at the top, scores every stack on the [scorecard rules](/docs/guide/stack-catalog/#catalog-and-scorecards).

Under a stack's name is what is wrong with it, if anything, then its version, machine, owner and repository. Below:

- its CPU and memory over the last hour;
- **Services**. One that is down reads **down**, with when it went down and why under it, and one that [runs unhealthy](/docs/guide/stack-health/#unhealthy-containers) reads **unhealthy** the same way. Tap that line for its [episode](/docs/guide/outages/#the-episode-page): whether it is still open or how long it lasted, its crash ticket, the deploy live before it, and its timeline, newest first, with **Show older** for the rest. The episode link in a crash ticket opens the same screen. Tap the service itself for its live logs;
- **Deploys**, the newest five, then **All deploys**;
- folded until you tap them: with **Read container logs**, its [**Errors**](/docs/guide/error-tracking/#groups-and-tickets), each with its count and when it was last seen, to resolve, archive or reopen; [**Resources**](/docs/guide/stack-health/#resources), the CPU and memory charts over the last hour, day or week, every service together or one picked, with a dashed line at each deploy; [**Runbooks**](/docs/guide/outages/#runbooks), each opening its doc; and [**Ownership**](/docs/guide/stack-catalog/#ownership), read-only: the owner, the rules in order, whether CODEOWNERS is on and which of its owners map to nobody.

**Logs** and **Redeploy** are at the foot, and the bolt at the top runs a play on the stack. **Redeploy** works for a stack that runs an image; one built from a compose file redeploys from the web.

A deploy shows how it went, its steps with how long each took, then its log. At its foot:

- **Cancel deploy**, while it is waiting or running, for whoever may deploy the stack. The confirm names the stack, and the runner stops the deploy where it is.
- [**Diagnose**](/docs/guide/built-in-plays/#investigate-a-crash), on a failed one, for whoever may run Investigate a crash on the stack's project, starts that play on the deploy.

**Redeploy** and **Cancel deploy** follow the same rule as the Board: hidden without the permission, or dimmed for a role set to show locked actions, where a tap says why. A log stays on its newest line; scroll up to read back, and **Jump to newest** returns to it.

A resolved episode has **Write retrospective** for whoever may write docs in the stack's project, which writes its [retrospective](/docs/guide/outages/#retrospective) and opens it. Once written, **Open retrospective** opens it for anyone who can read it.

### The rest of the menu

- **Calendar** lists your meetings and the tickets due over the next 30 days, by day and in the phone's own time zone, starting with today. Open a meeting to see who is invited, to **Accept** or **Decline** at its foot, and to read and write its [call notes](/docs/guide/calendar/#call-notes), on a repeating meeting once its occurrence has started, with the tickets and docs they link (linking those stays on the web). **Subscribe**, at the top, makes, resets or turns off your [calendar link](/docs/guide/calendar/#subscribe-from-another-calendar). Creating and changing meetings stays on the web.
- [**Plays**](/docs/guide/running-plays/#on-the-phone), with what runs now on top, each with what it does and when it last ran, or **Off**; its own page switches it. [**Automations**](/docs/guide/automations/#on-the-phone) are there too, read-only, with their runs and steps.
- **Memories**, for whoever may read them, by project: each one with the line that says which copy agents read, as in [Review memory changes](/docs/guide/memories/#review-memory-changes). Publishing stays on the web.
- **Computers** lists your [computers](/docs/guide/paired-computers/#add-a-computer) and has **Add a computer**, the plus at the top, with its command and its line for an agent to copy.
- **Runners** lists the runners of the machines you are on, each with what it does now.

Under **All**:

- [**Notification destinations**](/docs/guide/notifications/#on-the-phone), [**Exports**](/docs/guide/exporting/#on-the-phone), [**Backups**](/docs/guide/backups/#on-the-phone) and [**Play traces**](/docs/guide/logs/), each for whoever may use it on the web. Setting up a destination, an export or a backup stays there.
- **Audit log** checks the [hash chain](/docs/guide/audit-log/#check-nobody-changed-it) and copies its head, for whoever may read the audit log.
- [**Import**](/docs/guide/importing/), for the workspace's Owner.
- **Access review**, for whoever may read every account: the same rows as the web's [Review access](/docs/guide/people-and-access/#review-access). Tap an account for its tokens and, on each but your own, **Disable** and **Remove account**.

**Your settings** has your name and picture, **Appearance**, **Devices**, **Workspace**, the [weekly digest](/docs/guide/what-shipped/#on-the-phone), [missed-item emails](/docs/guide/email/#missed-item-emails), the accounts you sign in with, and **Sign out**.

### Links and pictures

A ticket or doc mentioned in a doc or ticket opens when you tap it; one you can't open shows its title with a lock and doesn't open. An [HTML page](/docs/guide/docs-tickets-and-board/) in a doc or ticket shows as the page, as on the web.

Tap an image or [drawing](/docs/guide/docs-tickets-and-board/#docs) in a doc, ticket or chat to open it full screen, then pinch or double-tap to zoom. Drawings are drawn and edited on the web. In chat, an image on another site shows as a link that opens it, so reading a message tells no other site.

### What you can open, and what the phone keeps

The Board, Deploys and docs show the projects you're in. Until a project lists you or one of your roles, the app has no Board or Deploys tab, and chat and the inbox work as usual.

The app keeps what you last saw on the phone, so a screen you opened before shows at once, even without a connection, and is brought up to date behind it. Logs, searches, approvals, a stack's variables and anything with a secret address in it are never kept. What you haven't opened for 30 days goes by itself, signing out deletes all of it, and so does losing access to a project or workspace, as soon as the app hears of it. It is left out of the phone's backups.

While the app is open, everything on it updates as it changes. If the connection drops, the app catches up on what it missed when it reconnects, and again each time you bring it back to the front.

On Android, the app asks for the screen's fastest refresh rate.

## Updates

Most updates arrive by themselves: the app checks when it starts and uses the new version from the next start. A bigger change ships as a new APK or IPA on the releases page; install it over the old one.

If your instance runs a Nexul version older than the app needs, the app says so and names the version. Ask whoever runs the instance to [upgrade](/docs/guide/upgrade/), then press **Retry**.
