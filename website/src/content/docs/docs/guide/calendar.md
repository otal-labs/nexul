---
title: Calendar
description: Plan meetings in a workspace, invite people, and get a reminder before each one and the day before a ticket is due.
sidebar:
  order: 8
---

Each workspace has a calendar. Open **Calendar** in the sidebar to see your meetings and the tickets due that month or week. Switch between **Month** and **Week**, and use the arrows or **Today** to move. Times show in your own timezone.

A meeting shows only to its organiser and the people invited, the same way a [private channel](/docs/guide/chat-and-voice/#private-channels) does. Nobody else in the workspace sees it, not even on the calendar.

## Plan a meeting

Press **New meeting** and fill in:

- **Title**, the day, and when it starts and ends.
- **Repeats**: not at all, daily, weekly or monthly, with an optional last date. A weekly meeting stays at the same time when the clocks change. A monthly one on the 31st skips the months that have no 31st.
- **Where**: one of the workspace's [voice channels](/docs/guide/chat-and-voice/#voice-channels), or a link to a call somewhere else. A private voice channel can only be picked when everyone invited is in it.
- **Invitees**: any members of the workspace. Each one gets a notification that they were invited.
- **Reminder**: how long before each meeting the reminder goes, 10 minutes unless you pick another time.
- **Notes**, in markdown.

Creating meetings takes **Create meetings** (`calendar:write`). In a new workspace only the Owner and the Administrator role hold it, so an admin turns it on for the other roles that need it on the [Access page](/docs/guide/people-and-access/). Without it the button is hidden, or shown locked with the reason for a role set to show locked actions.

## Reply, change, cancel

In the month, tickets due sit in small boxes above the day's meetings. When a day has more than fits, the count beside its date (such as **+1 due · +3**) says what is hidden and opens that week. In the week, a dot marks a meeting that overlaps another, and **+1** one that runs past midnight.

A project with an [on-call rotation](/docs/guide/outages/#on-call) shows who takes over on the day their week starts, from this week on, to everyone who can open the project's stacks. A week someone [took over](/docs/guide/outages/#hand-over-a-week) names both people.

Select a meeting to open it beside the calendar. It shows where it takes place, who is coming, who declined and who hasn't replied yet, then the notes and the [call notes](#call-notes).

- **Accept** or **Decline** if you're invited. Your reply covers every occurrence of a repeating meeting, dates changed on their own that haven't started included. Open such a date and reply there afterwards, and that reply counts for it.
- **Edit** changes a meeting. Its organiser can change it, and so can anyone holding **Change or cancel anyone's meetings** (`calendar:delete`).
- **Cancel** tells everyone invited. A cancelled meeting stays on the calendar, crossed out, until someone restores it with **Restore**.
- **Moving** a meeting, or restoring it, tells everyone invited too, in the inbox and with a phone push. The notice says the new time and the old one, in the reader's own timezone. People who declined hear of it as well, since the new time may suit them. A second move before the first one's notice is read replaces that notice. A new title, place or link tells nobody, and neither does correcting a meeting that is over. A new time zone on a repeating meeting tells people when it moves a date in the next year.

For a repeating meeting, an edit or a cancel asks whether it's for **This meeting** or **This and following meetings**. Changing only this one leaves the rest as they were. Changing the following ones ends the series there and carries on with your change from that date. Either way everyone invited gets one notice, which names the next date it moved. Cancelling a series, or the rest of it, also cancels its dates you had changed on their own that haven't started, and restoring it restores them.

## Call notes

Call notes are shared notes on a meeting: what its call decided, action items, who does what, with links to the tickets and docs it touched. They are what people, or an agent working for one of them, write. When someone [takes notes in the meeting's call](/docs/guide/chat-and-voice/#take-notes-in-a-call), the transcript of what was said is linked here too, for the same people, for 90 days.

Open a meeting and press **Write notes** (or **Edit notes** once there are some), write them in markdown, add **Link a ticket or doc** for each ticket or doc, and **Save notes**. A linked ticket shows its status, and one you can't open shows locked. Long notes show their first eight lines, with **Show all**.

- They belong to the meeting, so only its organiser and the people invited read or write them. Everyone invited can write them, without **Create meetings**.
- If someone else saves while you're writing, your save is stopped rather than replacing theirs. Their notes appear above yours, which stay in the box: merge what you need and save again.
- On a repeating meeting, notes go on one occurrence, once it has started. That occurrence then stands on its own, so the notes stay with that day when the series moves later. A meeting with notes that you make repeat keeps them on its first occurrence.
- The search box finds a meeting by words in its title or call notes, only among the meetings you can see.
- Someone viewing Nexul as you doesn't see your meetings or their notes.
- Clear the text and remove the links to take the notes away.
- The [phone app](/docs/guide/phone-app/) reads and writes them on a meeting's screen, with the same stop when someone saved first; links are added and removed here.

## Reminders

Everyone who hasn't declined gets a reminder before each meeting, in the [inbox](/docs/guide/docs-tickets-and-board/#inbox) and as a phone push. Selecting it opens the meeting. There are no email reminders, but an unread reminder can reach you as a [missed-item email](/docs/guide/email/#missed-item-emails), 15 minutes or more later, which says when it was filed.

A ticket with a due date shows on the calendar on that day. Its developer gets a reminder at 9:00 the day before, in their own timezone. Nexul learns your timezone from the web or phone app the next time you open it, and uses UTC until then. Set a due date on the ticket page; see [Docs, tickets and the board](/docs/guide/docs-tickets-and-board/#tickets).

## Subscribe from another calendar

Your meetings and due tickets can show in Google Calendar, Apple Calendar, Outlook or any calendar app that subscribes to a link. On the Calendar page, on the web or in the phone app, press **Subscribe**, then **Make a link**, and copy the link it shows. Add it in your calendar app as a subscription (in Google Calendar, **Other calendars → From URL**). The app refreshes it on its own, usually every hour or so.

- It lists the meetings you organise or are invited to and haven't declined, in every workspace you belong to, and the tickets you're the developer of that are due and not done, as all-day events. Cancelled meetings are left out.
- It covers the last month and the next six months, up to 1,000 events.
- It shows only what you can read at the moment your calendar app fetches it. If you lose access to a project, its tickets drop out at the next refresh.
- Times are your calendar app's own timezone.

The link is shown once. Nexul keeps only a fingerprint of it, so it can't show it to you again. **Anyone who has the link can read your meetings and due tickets**, so keep it to yourself. If it leaks, or you've lost it, press **Reset link**: the old link stops working at once, and you add the new one to your calendar app. **Turn off** stops it altogether.

Only you can make your link, from the web or phone app while you're signed in. A personal access token, an agent and someone viewing Nexul as you can't make one.

## On the phone

The [phone app](/docs/guide/phone-app/) lists your meetings and due tickets for the next 30 days, day by day, starting with today. Open a meeting to see its details, with **Accept** and **Decline** at its foot. **Subscribe** at the top of the calendar makes, resets or turns off your [calendar link](#subscribe-from-another-calendar), as on the web. Planning and editing meetings stays on the web.

## Booking page

A booking page lets people outside Nexul book a call with you without an account. Open **Settings → Booking page**.

- **Online** puts the page at its **Address**, such as `https://nexul.example.com/book/alice`. Share that link or link it from your website; one page per person, so a team with two regions links each person's page. Offline, or while your account is disabled, the address finds nothing and calls already booked stay booked; their visitors can still cancel.
- **Calls land in** is the workspace whose calendar gets each call. It needs **Create meetings** (`calendar:write`) there.
- **Video link** is where every booked call takes place, such as your own video meeting room. Voice channels need an account, so a booked call never uses one.
- **Your invites** is the address your own copy of each invite goes to.
- **Availability** sets your **Timezone**, **Call length**, a **Buffer** kept free before and after every meeting, the **Notice** needed before a call, and the **Weekly hours** for each day. Your meetings in every workspace you are in are taken out of those hours, except ones you declined. Visitors see the next 30 days, in their own timezone.

A visitor picks a day and a time, then gives their name, company, email and a short note. The call becomes a meeting you organise, with their details in its notes, and you get an inbox notice. Moving or cancelling it on your calendar emails them.

**Emails.** Both sides get an email with a calendar invite once someone who manages connectors [sets up Email](/docs/guide/email/) under **Settings → Connectors** and turns mail on. Without it, calls are still booked but nobody gets an email, and the booking page says so.

**The visitor's link.** Their confirmation and email carry a link to cancel the call or pick another free time. It needs no account; anyone holding the link can use it. Once the call has started it can't be moved, and once it is over it can't be cancelled.

**Spam.** The form solves a small puzzle in the visitor's browser before it sends, one address (for IPv6, one /64 network) books at most 5 calls an hour, and one page takes at most 20 bookings a day.

**Bot check.** For a stronger check, add **Turnstile** under **Settings → Connectors**. In Cloudflare, add a Turnstile widget for your instance's hostname, then paste its site key and secret key. Nexul asks Cloudflare whether it knows the secret before saving. From then on, every booking page shows Cloudflare's check above **Book call**, and a booking that didn't pass it is refused. Remove the connector to turn the check off.

## For agents

An agent plans meetings with `meeting_create`, reads the calendar with `meeting_list` and changes, cancels or replies to a meeting with `meeting_update`, within your own permissions. It writes a meeting's call notes with `meeting_update`'s `call_notes` and `call_note_links` (with `slot` for one occurrence of a repeating meeting, and the `call_notes_at` of the notes it read, so it never overwrites someone's newer notes) and reads them back from `meeting_list`; `mention_search` with kind `meeting` finds meetings by their notes. It reads your booking page and availability with `booking_page_get` and changes them, or takes the page online or offline, with `booking_page_update`. A due date is a field on `ticket_update`. An agent can't make your [calendar link](#subscribe-from-another-calendar). See [MCP server](/docs/guide/mcp-server/).
