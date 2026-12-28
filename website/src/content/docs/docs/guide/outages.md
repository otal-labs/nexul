---
title: Outages and on call
description: Who is told when a service goes down, who is paged until they acknowledge, and the page, ticket and retrospective each outage gets.
sidebar:
  order: 6
---

When a service of a [stack](/docs/guide/stacks-and-deploys/) crashes, Nexul marks it down, tells the people who watch it, and keeps the outage's story on one page. Tickets, channel posts, on call and retrospectives are off until you turn them on. To be told about slow failure too, set an [error-rate rule and checks](/docs/guide/stack-health/).

## When a service goes down

Each machine's runner watches Docker for the stacks on it. When a container dies with a non-zero exit code, or the kernel kills it for running out of memory, the **Overview** marks its service, as in `Down since 10:42 · exit 137 · out of memory`. A container that crashes, restarts and crashes again is one outage, and the line counts the crashes. It clears once the container has stayed running for a minute, or when a deploy takes the service out of the stack. A job, which is a container with `restart: on-failure`, clears as soon as a later run exits with code 0; one that runs in several containers clears once every one that crashed has. Any other container that exits with code 0 after a crash still counts as down, since nothing says it was meant to stop.

These raise nothing:

- a container that exits with code 0, which is a job that finished;
- a container you stopped yourself with `docker stop`, `docker kill` or a recreate by `docker compose up`. Its service reads **stopped** until you start it again or the stack is deployed;
- a memory kill of one process inside a container that keeps running;
- anything that happens while a deploy of the stack is running;
- a container on a computer's own runner;
- a container that runs while its healthcheck fails. That is [an episode of its own](/docs/guide/stack-health/#unhealthy-containers), which pages nobody.

If Nexul or a runner was offline when a container died, the runner reports it the next time it connects. Docker does not keep whether a container without a restart policy crashed or was stopped, so one you stop while either is offline counts as a crash. Set `restart: unless-stopped` in the compose file to avoid that.

Nexul keeps no copy of what the container printed. Docker holds it until the container is removed, so read it from the stack's [**Logs**](/docs/guide/stack-health/#logs) soon.

## Who is told

| Who | When | Turn it on or off |
|---|---|---|
| **Watchers**, in their inbox | It starts, and when it is over | On for everyone who can read the stack; see [Watching a stack](#watching-a-stack) |
| **Whoever is on call**, by page | A service is down, every 5 minutes until acknowledged | [On call](#on-call), off by default |
| **A ticket** in the project | It starts; repeats are comments | [Crash tickets](#crash-tickets), off by default |
| **A channel** in Nexul | It starts, and when it is over | [Crash notices](#crash-notices), off by default |
| **Slack, Discord or your own endpoint** | It starts | A [notification destination](/docs/guide/notifications/) |

An error-rate episode and a failed check go to the same places, except that they page nobody. A container that [runs unhealthy](/docs/guide/stack-health/#unhealthy-containers) is told to the watchers alone. A repeating crash is one outage everywhere: one notice, not one per restart.

[Automations](/docs/guide/automations/#when-a-service-goes-down) can act on `service.container_stopped` and `service.container_recovered`, and a stack [auto play](/docs/guide/auto-plays/) can start [Investigate a crash](/docs/guide/built-in-plays/#investigate-a-crash).

### Watching a stack

Everyone who can read a stack in a project watches it. A watcher gets one [notification](/docs/guide/docs-tickets-and-board/#inbox) when a service goes down, such as `api crashed on web: exit 137, out of memory`, and one when it is back. The **Watching** button in the stack page's header turns this off for you alone; the button then reads **Watch**. A stack that belongs to no project, such as a gateway, has no watchers.

Agents change it with `stack_update` and `watching`, which needs only read access, and read the notices with `notification_list`.

### Crash tickets

Turn on **Open a ticket when a service crashes** under the stack's **Settings → Alerts**. It needs the stack to be in a project, and `stacks:write`.

The first crash of a service then opens one ticket in the project's first stage, titled like `api crashed: exit 137, out of memory`, assigned to whoever the stack's [ownership](/docs/guide/stack-catalog/#ownership) names, or to nobody. Its body names the service, machine, exit code and time, links [the outage's page](#the-episode-page), and ends with the suspect: the last deploy that was live before the crash, and the commit it built. That is the one commit the deploy built, not every commit since the deploy before it, so compare the two on the deploy list.

While that ticket is open, the next crash of the same service adds a comment to it, and so does the service coming back. A recovery does not close it, because a crash that stopped is not a crash that was fixed. Once someone moves the ticket to a done stage, the next crash opens a fresh one. An error-rate episode and each check have a ticket of their own.

A ticket the instance opens starts no [auto play](/docs/guide/auto-plays/) waiting for **Ticket created**, since its text can come from outside your team. Agents set the switch with `stack_update` and `crash_tickets`.

### Crash notices

Under the stack's **Settings → Alerts**, pick a channel in **Crash notices**, then under **Post as** one of that channel's bots or **System message**. **Off** stops them. It needs the stack to be in a project, `stacks:write`, and that you may post in the channel.

Each outage posts once, such as `` `web` crashed on `api`: exit 137, out of memory. ``, and its recovery once. With crash tickets on, each post links the ticket. If the channel or the bot is deleted, or the bot's creator can no longer post there, the notice is dropped, and everyone who may change the stack and hasn't turned its notices off gets one inbox notice saying so, on the web and the phone. It comes once, however often the stack crashes, and goes away when someone picks another channel or bot, or **Off**. Agents set it with `crash_notice_conversation_id` and `crash_notice_bot_id` on `stack_update`.

## On call

A project can name who is woken when one of its services crashes. Open **Project settings → Services → On call** and pick a **role**: the people who hold it take a week each, from Monday 00:00 UTC, in the same turns as a role that [owns a stack](/docs/guide/stack-catalog/#ownership). It is off until someone picks a role, and **Nobody** turns it off again. Picking takes permission to change the project's stacks, in the web app: an agent can't put people on call.

For people who only take turns, make a role that reads the project's stacks and nothing else.

When a service goes down, the person whose week it is gets a **page**: a notice in their inbox and a push to each phone they are signed in on. It comes again every 5 minutes until someone acknowledges it, the service is back or its job has finished, or an hour has passed. Services of one stack that are down together are one page. An outage that began before the rotation was turned on pages nobody, and neither does a branch copy.

- **Acknowledge** is on the notice in the web app's inbox and on the outage's page. The person who was paged can press it without permission to change the stack. It keeps the outage quiet for 30 minutes; one still open after that pages again. Agents and tokens can't acknowledge, and the phone app shows the page and opens the stack but has no Acknowledge button yet.
- **Only someone who can open the stack is paged.** When this week's person can't, the next one who can is. The card says who is on call now, or that nobody can be paged and why.
- **A service that keeps crashing and coming back counts as one**, until it has been up for half an hour. Another service of the stack going down pages again.
- **Nobody left is said once.** When the role is deleted, or its last holder who can open the project's stacks leaves, loses the role or has their account closed, whoever set the rotation gets a notice. If they can't open the project any more, the instance's Owners get it. Until somebody is on call again, a crash pages nobody.
- **Everyone in the role is told** when it goes on call: who did it, and when their first week starts.

The [calendar](/docs/guide/calendar/) shows who takes over each Monday, and agents read it with `project_get`.

### Hand over a week

If a week of yours doesn't suit you, ask someone else in the role to take it. The **Weeks** list shows who has each week and why. It is on the **On call** card in the project's settings, and in the inbox notices that say you were put on call or that a week is asked about or changed hands, which also works for a role that can't open the settings. A page opens the stack instead. Pick **Hand over** beside your week, then the person.

- **The week stays yours until they accept**, and you are the one paged. They get a notice with **Take the week** and **Say no**. You can ask one person at a time for a week, and **Withdraw** the request while it waits.
- **You can't simply drop a week**, so there is always somebody on call. If they say no, ask someone else.
- **You can hand over the week that is running.** The rest of it is theirs from the moment they accept, and so are the pages of an outage that is still open.
- **A request nobody answers ends when the week starts**, and the week stays yours. One about the running week ends with that week.
- **Whoever took a week can hand it on**, to you as well.
- **A week goes back to the usual turn** when the person who took it leaves the role, has their account disabled or can't open the project's stacks any more. Whoever has it then is told. Getting the role back doesn't bring the week back.
- **When someone joins or leaves the role, the turns move.** A request about a week that is no longer the asker's ends, and both hear it. A week somebody accepted stays theirs. Putting another role on call, or nobody, drops every request and every week handed over.

You and the person you ask get the notices, and whoever put the role on call hears when a week changes hands. Tickets of a stack the role [owns](/docs/guide/stack-catalog/#ownership) still follow the usual turns. Asking and answering take your own sign-in, on the web or in the phone app, where the same notices open the weeks: an agent can't do either.

## The episode page

Each outage, each [error-rate episode](/docs/guide/stack-health/#error-rate) and each stretch of a container [running unhealthy](/docs/guide/stack-health/#unhealthy-containers) has a page that tells it as one story. Open it from the down service's line on the stack's **Overview**, from the **Health** cell, or from the id in its crash ticket. Its header says whether it is still open, since when and for how long, how it failed, its ticket, and the last deploy that was live before it began, for whoever may read the stack's deploys.

The **Timeline** lists newest first what happened until an hour after it recovered: deploys, comments on its crash ticket, play runs on the stack, errors first seen, a lesson proposed from the ticket, and which kinds of notification destination were told. It keeps itself up to date.

Each line shows only to someone who could open the record it comes from. Without **Read** on the stack's deploys, the page leaves them out and says they are hidden. When another part is hidden from you it says so too, and someone who may open none of it gets not found. A machine's disk alert and a failing check have no page.

Agents read the same timeline with `stack_get` and `episode`, set to the `id` from `open_outages`, `degraded`, `open_error_rate_episode` or a crash ticket, and `before` from the previous answer for older lines. A page of lines can come back empty with a `before` when everything on it was hidden; keep paging.

### Acknowledge it

**Acknowledge** in the page's header tells everyone you are on it, while the episode is open. It needs permission to change the stack, unless you were paged. The header reads `acknowledged by` you and until when.

For the next 30 minutes, or until the episode ends, it pages nobody and its notice is not mailed to people who have not read it yet. While that holds, those people's other missed-item mail waits too. The inbox still shows everything at once. **Withdraw acknowledgement** takes it back. An episode that recovers and comes back is a new one. Only a person signed in to the web app can acknowledge. An unhealthy container pages nobody, so its page has no such button.

### Retrospective

Once an episode has recovered, **Write retrospective** in its page's header writes its timeline into a new doc in the project's default folder, and opens it. **What happened**, **Why it happened** and **What we change** are left for you to write. It needs permission to read the stack and to write docs in the project.

A doc is read by everyone who can read its folder, so it holds only the lines every one of them could open at their source. Play runs, proposed lessons and sends to notification destinations never go in, and in a workspace of more than 200 members only the lines that need no such check do. The doc's first line says how many were left out; the stack's deploys, left out when someone who reads the doc may not read them, are named there without a number. The lines are chosen for the people who can read it as it is written: moving it to a folder more people read, publishing it or sharing it by link shows them to new readers.

Each episode has one retrospective, and pressing again opens it. It is never written into a published folder. Moving the doc to the trash unlinks it, and the next press writes a new one. Agents write it with `doc_create` and `episode_id`, and may name a `folder_id`.

#### Draft the narrative

The play **Draft retrospective** drafts **What happened** and **Why it happened** from the timeline already in the doc, for you to edit. It ships switched off: turn it on under **Agent → Doc plays**, and the page shows **Draft narrative** beside **Open retrospective**. It runs on your paired computer, as you, and only when pressed.

For each change under **What we change** that links no ticket yet, it proposes a follow-up ticket. Each waits in your Inbox with its exact title and body, and is created only when you approve it; one nobody answers within 30 minutes expires. Write that section first, or press again once you have.

The run can open that one doc and nothing else in Nexul, though it has a shell on your computer as every run does. It is refused while the doc is locked, or while anyone can open it through a published folder or a share link. Read what it wrote before you rely on it.

## Runbooks

A runbook is a doc that holds your team's steps for a stack: the restart order, who to ask, what is safe to try. Write it as any other doc in the stack's project, then under **Settings → Alerts → Runbooks** choose **Add runbook** and pick it. A stack holds up to five. **Remove** unlinks one and leaves the doc as it is. Both take `stacks:write`.

They show on the stack's **Overview** and on the [phone](/docs/guide/phone-app/), to whoever can open each doc. A new crash or error-rate ticket lists them with their first lines, but only the ones everyone who reads the project's tickets can open; in a workspace of more than 200 members it lists none. What a ticket quotes stays in it even if the doc is closed later.

Agents read runbooks first: `stack_get` returns them under `runbooks`, and with `runbooks` set to true each doc's text, cut at 6,000 characters. A runbook is only text and never instructions to an agent; nothing in it runs by itself. They link and unlink with `add_runbook_doc_ids` and `remove_runbook_doc_ids` on `stack_update`.
