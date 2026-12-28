---
title: Auto plays
description: Let a play start by itself when a ticket moves, a check fails, a service crashes or the clock says so, and keep it within limits.
sidebar:
  order: 10
---

An auto play starts its [play](/docs/guide/plays/) when something happens to a ticket, a doc or a stack, so nobody has to press the button. Its runs use a person's computer and tokens, so every auto play starts switched off, and the workspace can [cap them](#limits-on-automatic-runs).

## Turn one on

Open **Agent**. Auto plays sit under their play's row, each as a sentence such as "When it enters In progress, developer is Sam", with a switch at the end. Flip it.

To make one, press **+ Add auto play** under the play. Press a row to open its editor; **Delete** is at its foot. Interview plays have none.

To undo it, flip the switch back. Switching one off, or deleting it, skips the runs it still has queued. Changing auto plays takes `autoplays:write`.

Beside the sentence is a pill for each of your computers it would run on, with a dot for whether it is online. When the person is only known as it fires, one muted pill says so ("The developer: their computers").

## What an auto play says

- **When**, the moment it waits for.
  - A ticket play: the ticket becomes unblocked, enters a stage, is created, gets a developer, gets a tester, fails a test, has a pull request whose checks fail, or has a pull request a reviewer asks to change (see [Fix a pull request](/docs/guide/built-in-plays/#fix-a-pull-request)). Or a [schedule](#on-a-schedule).
  - A doc play: the doc is created, or changes. A change counts once edits have stopped for 10 minutes, and never for an agent's edits.
  - A stack play: a service crashes or recovers, a deploy fails, or the share of 5xx answers goes over the stack's [error-rate rule](/docs/guide/stack-health/#error-rate). The last names no service, so a condition on the service never matches it.
- **Only if**, conditions that must match, all or any of them. On a ticket: type, project, stage, status column, category, label, developer, tester, whether it has a source doc or a linked pull request, and whether it is blocked. On a doc: its project and folder. On a stack: its project, the stack, and the service by name. With no conditions, every match of the moment runs it. The play's own **Button shows in** stage does not apply; add a **Stage is** condition instead.
- **Priority**, High, Normal or Low, with rules such as "High if Type is Bug" checked in order. A higher priority runs first in the person's queue.
- **Repeat**, how often the same ticket or doc may start it: any time, once an hour, once a day or once a week. A new auto play starts at once an hour. A match inside the window does not run, and its thread shows a skipped line.
- **Overlap**, whether its runs may go side by side; see [One at a time](#one-at-a-time).
- **Runs as**, whose run it is: the ticket's developer, its tester, whoever caused the moment, or a person. A doc play offers the last two. A stack play offers only a person; see [Run as a person](#run-as-a-person).
- **On computers**, which of that person's computers may take its runs: **Any computer**, **Labelled** (at least one of the labels you pick), **Not labelled**, or **Only these**, which names computers and is offered only when it runs as a person. Under it, "Right now that's" lists the computers it reaches now.
- **Memories**, extra memories each run reads. A run reads only the picked ones from its own ticket's, doc's or stack's project. Saving refuses an id of a memory that isn't there or that you can't read, and names it.

Setting the developer or tester after the ticket entered a stage counts as entering it again for that stage's auto plays, when the change is what lets them run.

### What never starts one

- A ticket arriving with an import, or with the first batch of a GitHub [issue sync](/docs/guide/projects-and-repositories/#sync-github-issues-to-tickets). Nothing shows on the ticket.
- A ticket Nexul files itself, such as a crash or an error tracking ticket, on **Ticket created**. Its text may come from outside your team. The ticket shows a **didn't run** line saying why.
- A ticket a stranger wrote, such as a mailed one, at any moment, with the same line.
- A ticket entering an In progress column while someone holds a live [claim](/docs/guide/docs-tickets-and-board/) on it, since they are already working on it. The thread shows a **skipped** line naming who holds it. An agent that works on a ticket itself claims it as it moves it (`ticket_update` with `claim_minutes` and `status_id`); one that wants the play to do the work moves it without a claim. Later stages, such as Review, start their plays as usual.
- Anything a run of a [narrowed play](/docs/guide/writing-plays/#nexul-tools) changes, with the same line.

## When a run waits or is skipped

An automatic run is placed on the first computer in its person's [order](/docs/guide/paired-computers/#your-computers-in-order) that can take it. It waits rather than failing while none can, because they are offline, full, not set up or without the project, and starts once that is fixed. To have a computer that is always on, pair [a server for agents](/docs/guide/agent-server/). Its conditions, and the person's permission to see and run the play, are checked again before it starts.

**Each computer takes 1 run at a time** unless its owner raises **Runs at once**, up to 5, on the computer's page. Runs side by side work best when new threads start in their own worktree.

Where you see it:

- **On the ticket**, the **Plays** section lists each queued run with its person and why it waits, and **Cancel** for that person or anyone with `autoplays:write`. The person also sees the reason for each of their computers. When it is a checkout, they fix it there: **Pick a checkout**, or **Add it to** the computer.
- **On the board**, a clock beside the card's key marks a waiting run.
- **In the thread** is what already happened: "Fix with AI skipped: no longer unblocked", or "Fix with AI didn't run" with the reason. **Run it** on the latest one runs the play on your own computer.
- **Under the play's auto plays**, "Right now" says how many runs are queued and whom they wait on.

A run you press yourself ignores an auto play's rules about computers. A computer named under **Only these** that is later removed reads **Removed computer**; once none of the named ones is left, each run ends as **didn't run** and never goes to another.

## The flow's auto plays

Every workspace comes with three, switched off, so a doc's tickets can build and test themselves once you turn them on:

- **Fix with AI**, "When a ticket **enters In progress**", runs on the ticket's developer. It also builds again after a failed test, since a failed test moves the ticket back to In progress.
- **Fix with AI**, "When a ticket **becomes unblocked**", if the ticket is in a backlog column, runs on the ticket's developer, one at a time.
- **Test with AI**, "When a ticket **enters Testing**", if the ticket has no tester, runs on whoever moved it there. A ticket with a named tester waits for that person. A project's setup wizard offers this one on its **Finish** step.

Then start the first ticket by moving it to In progress, or by pressing **Fix with AI** on it; the rest follow as their blockers land. The first two need the ticket to have a developer, which **To tickets via AI** sets to whoever ran it. **One at a time** on the unblocked one builds tickets that a blocker frees together one after another, in the same checkout. Pick **Can overlap** under **Overlap** if your computers start each run in its own worktree and you want them side by side.

## On a schedule

A ticket play's auto play can wait for the clock instead: a cron expression read in a timezone, such as `0 23 * * *` in Europe/London for every day at 23:00. Each firing is a **sweep**: every ticket of the workspace that matches, highest priority first and in board order within a level, waits in the queue as one batch. The everyday case is "overnight, take every ticket in Backlog of this project", with a **Project is** and a **Stage is** condition.

1. Press **+ Add auto play** under the play, and pick **On a schedule** under **When**.
2. Type the schedule and its timezone. The line under them says it in words, such as "Every day at 23:00, London", or what is wrong with it. It fires at most once an hour. `0 5/1 * * *` is refused, since it runs at 5 alone: for every hour from 5 on, write `0 5-23 * * *`. When clocks go back a time that comes twice fires the first time only.
3. Under **Sweep**, set **At most**, the tickets one sweep takes: 1 to 100, 10 by default. The rest wait for the next sweep.
4. Set **Start nothing after**, a time such as 07:00 past which the sweep skips what is left, so a night can't run into the morning. Leave it empty to run until the tickets are done.

A ticket that already has a run going or waiting is skipped with a line saying so, and while a sweep's run works on a ticket, other auto plays leave it alone. Write the play's instructions so that a run which meets a decision it can't make moves the ticket to In review with a question instead of guessing.

When nothing of the sweep waits or works any more, everyone its runs went out as gets one notification, such as "Fix with AI swept 6 tickets: 4 finished, 1 asked, 1 skipped". It opens the sweep's digest: each ticket, how it went and why, where it stands now, and the bugs found in it meanwhile. The auto play's editor keeps a link to the last one.

To start a machine before the sweep and stop it after, write an [automation](/docs/guide/automations/) on `auto_play.sweep_started` and `auto_play.sweep_finished`. Runs queued while the machine boots wait for it.

## One at a time

Pick **One at a time** under **Overlap** to let one of its runs go at a time. Give it a **resource** name, such as `windows-vm`, and its runs go one at a time with every other auto play that names the same resource. A held run waits as "one at a time".

A run stopped on a question lets go, since it isn't using the machine. If another run has the machine when you answer, your answer is kept, the run reads **Answered, waiting its turn**, and it goes on before any queued run once the machine is free. The same happens while the run's computer is offline. Answering in T3 Code itself sets it going at once.

## Limits on automatic runs

Auto plays, sweeps and automations can start runs all night. **Limits** in the Agent page's header puts a brake on them, counted in runs started: Nexul never sees what a run costs, since it runs on your own computer with your own sign-in. Both limits start off. Setting them needs `workspaces:write`.

- **Automatic runs a month** caps what starts by itself in a calendar month, UTC. Past it, nothing does until the 1st or until someone raises it. Whoever set it hears once at 80 percent and once at the cap.
- **Loop breaker** stops one play on one ticket, doc or stack once it started that many automatic runs there in 24 hours, 2 to 50, or after its last two there failed the same way. It stays tripped until a person resets it.

A run a limit stops doesn't start, and the thread says which limit and how to lift it. The person it would have run on is told. A run already going is never stopped, and a run you press yourself always starts.

A tripped breaker shows under **Plays** on the ticket or doc, as "Fix with AI stopped by its loop breaker" with why. **Reset** lets the play start by itself there again, for the ticket's developer and anyone with `autoplays:write`. Switching the breaker off resets every tripped one.

An automation can't step around the limits: it starts plays with `runPlay`, which queues them, and its `@Agent` mentions start no turn.

## Test an auto play

**Test**, at the foot of a ticket play's auto play editor, shows what the auto play would do if it were switched on now, as it stands in the editor, saved or not. Nothing is saved, queued, posted or started, no agent is asked anything, and the test counts toward neither limit. It needs `autoplays:write`. Doc and stack plays' auto plays can't be tested yet.

The answer opens above the editor's foot: "Would take 3 of 42 tickets now", then each ticket it would take, in the order they would queue:

- **Would start** as whom. When that person is you, it also shows on which computer, which tools the run would [ask you before calling](/docs/guide/running-plays/#ask-before-a-risky-call), and **Prompt** opens what the run would be handed.
- **Would wait**, such as for a busy ticket, one at a time, or no computer ready.
- **Would skip**, such as a run within its **Repeat** window, or one already waiting.
- **Would not run**, such as nobody to run on, a person who may not run the play, the month's cap or the loop breaker.

**Left out** lists the rest, each with what keeps it out, such as "label is ready". A moment such as **enters Review** is tested against the tickets as they stand, so one that isn't in Review is left out. The first 20 matches are taken through the queue; the rest say only that they match. Tickets in projects you can't open are not checked, and the answer says so.

## Run as a person

An auto play can run as one person, on their computers in their order; a stack play always does. Choose **A person** under **Runs as**. A new auto play runs as whoever creates it. On one someone else picked, the editor says who, such as **Runs as Sam, on their computers.**, and **Run as me** makes it yours when you save. The built-in ones that run as nobody can't be switched on before someone presses it.

The run is that person's: it takes their identity and permissions, shows as their run and waits in their queue. To send runs to a particular machine, give it a label and the play a [need](/docs/guide/writing-plays/#create-or-change-a-play), rather than naming the machine. Saving a new person moves the runs still queued onto them. If that person may no longer run the play there, the run shows as **didn't run** with the reason.

## From an agent

- `play_update` adds and changes auto plays with `add_auto_plays` and `update_auto_plays`. `run_on` `person` with `run_as_me` makes one run as the agent's person, and `computer_rule` takes `labels_in`, `labels_out` and `ids`.
- A schedule is `"moment": "schedule"` with `cron`, `timezone`, `stop_at` and `max_runs`. `play_list` shows each schedule's last sweep.
- `dry_run: true` tests the auto plays as they would be and answers with `dry_runs`, saving nothing. Over HTTP it is `POST /api/plays/dry-run`.
- The limits are read with `workspace_list` and an id, and set with `workspace_update` `auto_run_caps` (`monthly_runs`, `breaker_runs`, 0 for off). `trail_list` with `queue: true` shows a ticket's tripped breakers, and `trail_update` `reset_breaker: true` resets one.
- The events `auto_play.cap_crossed`, `auto_play.breaker_tripped`, `auto_play.breaker_reset` and `auto_play.caps_updated` let an [automation](/docs/guide/automations/) act on the limits.
