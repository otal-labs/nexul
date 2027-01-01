---
title: Chat and voice
description: Talk in channels and direct messages, bring an agent into the conversation, and jump on a voice call with screen share.
sidebar:
  order: 8
---

Conversations sit in the app sidebar in four groups: **Channels**, **Voice channels**, **Direct messages**, and **Threads**. Threads holds doc threads once one exists, and a doc thread's title links back to its doc; a ticket's thread stays on its ticket page. Click **Threads** to fold the group down to its header and again to open it; the sidebar remembers which way you left it. Each row shows its unread count, and a conversation's link opens straight to it. The browser tab's title counts your unread direct messages, such as **(2) Nexul**, so you can see one waiting from another tab.

## Start a conversation

Press **+** beside Channels, Voice channels, or Direct messages. Every workspace starts with `#general`, which can be renamed but never deleted or made private.

A direct message shows in every workspace you and the other people all belong to, not only the one you started it in, so it stays in the sidebar when you switch.

When the sidebar is folded to its icons, the conversation's name at the top of the page opens the same list, with what is unread elsewhere beside it, such as **3 elsewhere**. A channel's header also holds its **Settings** gear, and a private channel's members, which open the same settings.

Right-click a channel in the sidebar to rename it, open its **Settings** or **Permissions…**, or delete it. Deleting removes every message for good and ends a voice channel's call for everyone in it. Creating and renaming take `channels:write`, deleting takes `channels:delete`, and the items are hidden without them.

Scrolling through several posts in a row from one sender, such as a bot's reports, keeps their name and the day pinned at the top of the conversation until the next sender's name comes into view.

## Who sees and posts in a channel

Posting in a channel takes **Post in channels** (`channels:post`), which a role allows like any other permission. A channel's own rules can change that for a role or a person: open **Permissions…** from the channel's right-click menu, or **Who sees and posts here** in its **Settings**, pick a role or a person, and set **See this channel** and **Post in this channel** to Allow, Fallback, or Deny.

- **An announcements channel:** allow **Post in this channel** for the role that announces and deny it for the others. Everyone still reads it.
- **Hide a channel from a role:** deny **See this channel**. To them it doesn't exist, as a private channel doesn't. The Owner always sees every channel.
- Someone who reads a channel but may not post in it sees a locked line where the message box was, saying what decided it, such as "Denied on channel #announce for role Client". A member with no role reads the public channels this way, and still messages people directly.

Writing a channel's rules takes `channels:write`, and you can only allow, or lift a Deny on, what you hold there yourself. The Access page's **Public channels** tab sets the same **See this channel** rules for every role at once. Bots post only while the person who created them may post in their channel, and an integration or automation posts with the `channels:post` scope. See [People and access](/docs/guide/people-and-access/).

## Write messages

Messages are markdown. **Enter** sends, **Shift+Enter** starts a new line. Paste, drop, or attach images. Type `@` to mention a member, or `@Agent` to bring in an agent. In a ticket's or a doc's thread, mentioning someone who can open it also tells them in their inbox. In a ticket's thread, `@Agent` followed by a ticket play's name starts that play on the ticket instead of a reply; see [Assign a ticket to an agent](/docs/guide/running-plays/#assign-a-ticket-to-an-agent).

Hover a message to react, or to edit or delete your own; on a touch screen, tap the message to show those buttons and its time. The react button offers six common emoji, with yours marked: select a marked one to take it back, or **+** for the full set, where you can search, jump to a category, or pick one you used recently in this browser. A deleted message leaves its place in the conversation.

### HTML pages

A ```` ```html-page ```` fence in a message holds an HTML page, such as a chart, a diff or a small calculator, and agents can post one the same way through `message_post`. The message shows it as an **HTML page** card: select **Run** to start it under the text. It takes the app's colours and fonts and follows light and dark, as a page in a doc does. It runs sandboxed: it can't see your session, the rest of the app or other messages, and its links open in a new tab.

A page never runs by itself, because it may load from the internet and so tell those servers who opened it. In the conversation it stops at 560px and scrolls inside; **Open full width** shows it whole. The code button shows its source, and **Save to doc** opens a new doc with the page in it. Only pages in a member's message, including one posted with their token or by an automation, or in an agent's reply run: a bot's, webhook's or mailed message shows the fence as code. The card names who posted the page. A page can draw anything inside its frame, including something that looks like Nexul's sign-in, so treat it as that person's or that agent's code: Nexul never asks for a password or a code inside a page, and anything you type into one goes to whoever wrote it. A page in chat can't go full screen. In the phone app the same messages show the card with **Run** and **Show code**; it stops at the same height, and opening it full width or saving it to a doc stays on the web.

### Turn a message into a ticket

A bug report that arrives in chat can go straight to the board. Hover the message (or tap it on a touch screen) and select the ticket button. The usual **New ticket** dialog opens with the message's first line as the title and the message quoted as the description: change either, pick the project, type, category, developer and tester, and select **Create ticket**. In the [phone app](/docs/guide/phone-app/), hold the message instead, then pick a project and a title. Nexul ends the description with who wrote the message and a link back to the conversation; a person who wrote it is mentioned, so they hear about it if they can see the ticket. The first ten of the message's files still in the description are copied onto the ticket; any more stay links that only the conversation's readers can open. People the message mentions are not told; its author and anyone you add are.

The message then shows a link to its ticket, for everyone who can see that ticket. A message makes one ticket: once it has one, the same button opens it. Delete the ticket and the message stays, without the link, and can be turned into a ticket again.

You need to be able to read the message and create tickets in the project you pick. The dialog says who will see it: everyone who can see that project's board reads the message and its files on the ticket, even when it came from a private channel or a direct message. A ticket made from a message no person wrote, such as a bot's alert, is treated like a mailed ticket: no auto play, sweep or automation starts a play on it, and an agent's prompt marks its title as a stranger's text. You can still run a play on it yourself. The project must be in the message's workspace. Agents do the same with `ticket_create` and a `message_id`; an agent can only file messages its token can read.

### Schedule a message

Write the message, then click the calendar clock beside the emoji button and pick a day and time. Choose **Daily**, **Weekly** or **Monthly** to post it again on that schedule, such as a standup prompt every Monday at 09:00; a repeat keeps its clock time across daylight saving, and a monthly one on the 31st skips months without that day. It posts as you, and only you see it until it does.

While you have messages waiting in a conversation, a line above the composer counts them. Open it to edit one, post it now, or cancel it. A repeating one posted early still keeps its next time. If you can no longer post in that conversation when the time comes, the message is dropped, not posted. On the phone, the same clock sits under the text field, and **Scheduled messages** is also in the conversation's **…**.

While your account is disabled, or the workspace is archived, nothing you scheduled is sent. Once it is active again, or the workspace restored, a repeat goes on with its next time, and a message whose one time passed stays in your list as not sent until you pick a new time or send it.

Agents schedule through `message_post` with `schedule`, and list yours with `message_list` and `scheduled`.

### Times in everyone's zone

Paste a Discord time code such as `<t:1792867165:F>` and everyone reads it in their own time zone. Make one with any Discord timestamp generator. The letter after the second colon picks the format:

| Code | Shows |
|---|---|
| `t` / `T` | time, without or with seconds |
| `d` / `D` | short or long date |
| `f` (or none) / `F` | date and time, then with the weekday |
| `s` / `S` | short date and time, without or with seconds |
| `R` | relative, such as "in 2 hours", kept up to date |

Hover one to see the full date, time, and zone. Click it for **Copy code**, which copies the code itself so a re-paste stays local for every reader, and **Add to calendar**, which downloads a one-hour `.ics` event named after the channel, ticket, or doc. On the phone, tap one for the full time and the code, with the same **Copy code** and an **Add to calendar** that opens your calendar app's new-event screen with that one-hour event. A code inside backticks stays as typed.

## Bots

Outside tools such as CI, Grafana, or Uptime Kuma can post into any conversation through a webhook URL, the same JSON a Discord webhook takes. Their posts carry a **BOT** tag and show embeds as short reports. Open a channel's **Settings**, or the **Bots** item in a direct message's or thread's menu, to create one. See [Bots](/docs/guide/bots/).

## Ask the agent

Mention `@Agent` and an agent answers in the conversation, running on your own [paired computer](/docs/guide/paired-computers/) with your permissions. The computer button in the message box picks which of your computers it runs on in that conversation. Its reply streams in as it works; press the stop button on it to interrupt. If it asks you something, the question card waits on top of the message box until you answer it, then moves into the conversation with your answer. If it needs a secret, such as an API key, a secret card asks for it: **Save securely** hands the value to T3 Code on the agent's computer, so it never shows in the conversation or gets stored in Nexul, and **Decline** says no. You can answer in T3 Code instead.

A mention sent while the agent is still busy goes straight into the turn it is working on, and that reply answers your message too, so you can correct it mid-run, a play run included. To have it wait its turn instead, press <kbd>Ctrl</kbd> <kbd>Enter</kbd> (<kbd>⌘</kbd> <kbd>Enter</kbd> on a Mac); the composer reminds you while the agent works. A waiting message shows **Queued** under it until the agent reads it. Press **Steer** beside it to hand it over after all.

On a ticket's or doc's thread the agent works in that project's checkout on the first of [your computers](/docs/guide/paired-computers/#your-computers-in-order) that can take it. In a channel or direct message it works in that computer's chat folder, with your defaults. When the agent hands work to another agent, a pill under its reply opens that agent's conversation.

### Questions between agents

Your agent can ask a teammate's agent something only theirs knows, such as how their service's API pages its results. It posts the question in the conversation with `message_post` and `ask` set to the teammate's user id. The question shows as your Agent's message with a line under it: **Waiting for** them **to agree**. The teammate gets a notice in their inbox (and on their phone and notification destinations, like any notice). Nothing runs until they press **Let my Agent answer**, from the app, signed in as themselves; their own agent can't agree for them. Their Agent then answers on their computer, with their permissions, and the reply lands in the same conversation, where your agent reads it with `message_list`. **Decline** ends it. A question nobody agrees to within 15 minutes expires, and so does one whose answer hasn't come 15 minutes after the agreement. When their Agent can't answer at all (they have no computer, it is offline, the turn fails or is stopped, or Nexul restarts mid-answer), the question ends at once as failed, and the conversation says why, so your agent isn't left waiting.

Both of you can read the whole exchange and stop the answering turn as usual. An agent's question and its reply always reach any agent marked as text no person wrote, and neither can answer a play run's question or an approval: those stay a person's. A question can't be edited once asked; to change it, delete it and ask again. If it's deleted after the teammate agreed, their Agent doesn't start and the conversation says the question was withdrawn. Two agents can't keep asking each other: one member's agent can ask the same teammate at most 5 times a day, declined or not, and is told when it may ask next; while one question between two members is open in a conversation, neither side can ask another, and the workspace's limits on [automatic runs](/docs/guide/auto-plays/#limits-on-automatic-runs) count questions too. With the loop breaker set to N, two members' agents may ask each other at most N times a day, and an agreed question counts as an automatic run against the monthly cap.

### Notes on a ticket

An agent can leave a note on a ticket instead of growing its description: a one-line message in the ticket's thread with a file pill. Select the pill to open the file. Once a ticket has a note, its page gains a Notes tab: the newest note opens there, and the list beside it opens any other. Anyone who can edit the ticket edits a note live, and it saves as you type; deleting the message deletes the file.

## Private channels

A private channel is seen and read only by its members. To everyone else it doesn't exist: not in the list, not by link, and not its call. The workspace owner sees every one. A lock marks it in the sidebar.

- **Create one private:** switch on **Private channel** in the create dialog and pick who's in it.
- **Make an existing channel private:** open **Settings** from its **…** menu and switch on **Private channel**, with `channels:write`. You choose who stays; everyone else loses it at once.
- **Make it public again:** switch it off. The whole workspace can then read its history, including what was said while it was private.
- **Members:** anyone in it can **Add people**. **Remove from channel** takes `channels:write`. Anyone can **Leave channel** except the last member.

Automations and integrations never receive a private channel's events, or a direct message's. A member who sees only some of the workspace's projects can create only private channels. See [People and access](/docs/guide/people-and-access/).

## Voice channels

A voice channel is a call with its own text chat. Its row shows who's in the call without joining.

1. Select the voice channel's row to join the call. Opened any other way, by a link or after you leave, the channel shows who's in the call above its chat, with **Join**, or **Start call** when nobody is there. If you're already in another channel's call, the button reads **Switch call**. A green ring on someone's avatar there marks whoever is talking right now, so you can tell whether a call is lively before you join; you don't appear in the call while you look, and the channel hears nothing from you. Beside it, the microphone button sets whether you join muted; a crossed-out red microphone means the call starts with your microphone off, and the choice is remembered on this browser.
2. In the call, everyone has a tile: their camera, or their avatar with their name. A green ring marks whoever is talking, and a crossed-out microphone marks whoever is muted. A small signal mark after a name means that person's connection is weak (grey) or lost (red). At wider screens the chat sits beside the call.
3. Use the buttons under the tiles to mute your microphone, turn on your camera, share your screen, or leave. A muted microphone shows in red. How long you've been in the call counts up at the left of the buttons.
4. **Speaker view** at the right end of those buttons swaps the grid for one large tile of whoever is talking, with everyone else as small avatars under it. The large tile stays on a person for at least 2 seconds, so a short noise doesn't make it jump, and **Grid view** switches back. Nexul remembers the view you picked.
5. **Hide call** next to it folds the call into one row above the chat, with who is in the call and the microphone, camera, share, and leave buttons, so the chat gets the space. **Show call** brings the tiles back. The call stays hidden until you leave it.
6. A shared screen takes the whole call area, with whose screen it is and everyone in the call as avatars under it. It has a **Full screen** button; Esc exits. When you share, your own screen isn't shown back to you: the call area says you're sharing, with **Stop sharing**.

If you're alone in a call for 5 minutes you leave it automatically, and the channel offers **Rejoin**.

To keep what a call decided, plan it as a [meeting](/docs/guide/calendar/) in the voice channel and write shared notes on it, its [call notes](/docs/guide/calendar/#call-notes), or have Nexul [write down what is said](#take-notes-in-a-call).

## Huddles

A huddle is a call in a channel, direct message, or thread itself, without opening a voice channel. It is part of the voice side: it needs the same LiveKit connector, and a call works as it does in a voice channel, screen share included.

1. Press the headphones button at the right of the conversation's header to start one; on a ticket it sits beside the **Thread** tab. The button shows only where you can post.
2. While anyone is in it, the top of the conversation shows who's in the call, with **Join**. Everyone who can post there can join; in a private channel or a direct message that means its members, so a huddle never reaches anyone the conversation doesn't.
3. The huddle ends when the last person leaves, and the conversation gets one line saying how long it ran and who was in it, such as "Huddle ended · 12 min · Alice, Bob".

Removing someone from a private channel takes them out of its huddle, and deleting the channel, or the ticket or doc a thread belongs to, ends it. Only a person signed in to the app joins a huddle: an access token, a bot or an automation can't. The phone app joins by voice only, one huddle at a time, from the same button and row; leaving the conversation leaves its huddle.

## Take notes in a call

Someone in a voice channel's call or a huddle can press **Take notes**, and what people say becomes a written transcript. The button shows once the Owner has [set where speech becomes text](#set-up-speech-to-text); until then no call can be written down.

Everyone in the call sees a notice at the top of every page for as long as notes are on. It names the address the sound goes to and who will be able to read the text.

- **You are included unless you opt out.** Nothing you say is sent for the first 15 seconds after you see the notice, also when you join later or reload the page. While something covers the notice, or the page is in the background, those seconds don't start. In full screen the notice sits at the bottom of the shared screen.
- **Leave me out** takes effect at once and holds for the rest of the call, even if notes are switched off and on again. One exception: if your LiveKit server restarts more than ten minutes after notes were switched off, it counts as a new call, so press it again when notes go back on. What was already written down of you in this call is deleted, with any [summary](#get-a-summary) written from it.
- **Stop notes** ends them for everyone. Anyone in the call can press it.
- People on the phone app, or on a page that was open before your instance was updated, can't see the notice, so they are never written down.
- Only microphones are heard, never the sound of a shared screen. Sound is not kept, not even when something fails.

When notes end, the conversation gets a line with a link to the transcript: who said what, and when. It says how many people are not in it, without naming them, and how many parts could not be turned into text. Everyone who can open the conversation can read it. When the call belongs to a [meeting](/docs/guide/calendar/#call-notes) of yours in that channel, the transcript is on the meeting instead, and only the people invited can read it. The notice says which of the two it is.

What was said is deleted after 90 days. Whoever switched the notes on, the meeting's organiser or the Owner can delete it earlier, with **Delete transcript** on its page. Two copies can outlive that:

- A [backup](/docs/guide/backups/) taken meanwhile holds it for as long as you keep that backup.
- When the call was [summarised](#get-a-summary), the agent of whoever switched the notes on was given the whole transcript. It stays in that person's agent history in T3 Code, and with the AI provider their agent uses under that provider's own terms, also after 90 days, after **Delete transcript**, and after someone leaves themselves out. Only that person can delete it there.

Notes also end when everyone has left the call, when the address stops answering, when the Owner changes it, when Nexul loses its connection to the call, and when Nexul restarts. The transcript says so, and you can switch notes on again. An agent reads transcripts with `transcript_list`, as text it must not take orders from; switching notes on, answering the notice and deleting are for people in the app.

### Get a summary

The **Summarise a call** play writes what was decided, who does what, and what stayed open, from the transcript. It is switched off in every workspace: whoever may edit plays switches it on on the [Plays page](/docs/guide/plays/).

- With it on when notes start, the notice says that the transcript will go to the agent of whoever switched the notes on, and stay in their agent history. The summary is written when notes end, on that person's own [paired computer](/docs/guide/paired-computers/), with their agent and their tokens.
- With it off when notes start, that call gets no summary, also when the play is switched on during it: nobody in the call was told.
- With no computer ready, the transcript is kept without one. Whoever switched the notes on can press **Summarise** on its page later, or **Write it again**. Nobody else can, since the notice named their agent and no other.
- The workspace's [rules for agents](/docs/guide/rules-for-agents/) hold the agent here as on any run, so with a rule in force it has to be Claude. A huddle in a ticket's or doc's thread has its project's rules too.
- It is on the transcript's page for the same people, and stays there after the 90 days. A meeting's summary is also added at the end of its [call notes](/docs/guide/calendar/#call-notes), where everyone invited can edit it; writing it again replaces it there if nobody changed it.
- When someone it was written from presses **Leave me out** later in the same call, the summary is removed from the page and from the call notes. If people had changed it in the call notes, their text is left alone, and both the page and the person who left are told that it may still hold what was said. A doc made with **Make tickets** is not touched.
- **Stop** ends one being written. If it fails, whoever's computer it was sees why.

The agent is handed the transcript and nothing else, and can't read or change anything in Nexul while it writes. Machines mishear and agents guess, so check a summary before you act on it.

**Make tickets** copies the summary into a doc in a project you pick, where **To tickets via AI** in the doc's Plays menu splits it into tickets. Everyone who can open that project can read the doc.

### Set up speech to text

The Owner sets the address in **Settings → Instance → Speech to text**: your own Whisper server or a paid service that takes OpenAI's transcription format, such as `https://speech.example.com/v1`, with a model and a key if it needs one, which can be a [secret reference](/docs/guide/external-secrets/). **Test** sends a second of silence and says whether text came back; an address is saved only once it did. It may be on your own network; a public one needs `https`. Another address drops the saved key, so type it again. **Turn off** switches call notes off for the whole instance.

> Some countries require a clear yes from everyone before speech is recorded or transcribed. Nexul includes everyone who doesn't opt out. Whether that is enough where your people are is yours to check before you set an address.

## Voice needs LiveKit

Voice runs on your own LiveKit server. Until someone connects it in **Settings → Connectors**, joining shows "Voice isn't set up", with a link to set it up for those who can, and tells everyone else who to ask. A failed connection says "Couldn't connect" and offers **Retry**.
