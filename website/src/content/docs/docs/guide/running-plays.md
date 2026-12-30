---
title: Run and follow plays
description: Press a play or hand a ticket to your agent, watch what it does, answer or steer it, and stop it.
sidebar:
  order: 10
---

A [play](/docs/guide/plays/) runs as you, on your computer. This page is about one run: starting it, watching it, talking to it and ending it. To have plays start by themselves, see [Auto plays](/docs/guide/auto-plays/).

## Run a play

1. Open a ticket, a doc, or a project's **Interview** page and press the play's button. A ticket play only shows while the ticket sits in the stage it belongs to.
2. In the run dialog, pick the memories the agent should read first under **Main**, and the ones it reads at the end under **Footer**. The dialog starts with what you picked last time for this play and project.
3. If the play asks for [values](/docs/guide/writing-plays/#inputs), such as a branch, fill them in. **Run** stays off until every required one has a value.
4. Add **Instructions for this run** if you want to steer it. They win over the play's own instructions.
5. Check **Where to run**. It names the first of [your computers](/docs/guide/paired-computers/#your-computers-in-order) that can take the run, and any it skips with why, such as "Skipping: laptop is offline". **Change** picks another of your computers and its T3 project for this one run.
6. Check the provider and model on the pill under it. **From the play** beside it means the play [has its own model](/docs/guide/writing-plays/#model). Change it here for this run only.
7. Press **Run**.

If the play can't run, the dialog says why instead: no computer paired, a pairing that expired, or none of your computers able to take it, with the reason for each. A pressed run never waits for a computer. A play on a blocked ticket asks you to confirm first.

The agent decides where the ticket goes when it finishes. It reads your **Footer** memories for that, so one that says "move the card to Review when the pull request is open" is how you get cards to move. With no such memory, **Fix with AI** leaves its pull request open and moves the card to the first review column.

A doc play locks its doc when it starts, so nobody edits the doc under the agent, and the doc stays locked afterwards. Someone with the lock permission unlocks it. **Clarify via AI** and **Update doc via AI** are the exceptions: they unlock the doc when their run ends.

### Which model it uses

The first of these that names a model decides, whether you press the play or an auto play, an assignment, a pipeline or an automation starts it:

1. what you pick in the run dialog, or an agent names in `play_run`;
2. the [play's own model](/docs/guide/writing-plays/#model);
3. your model for the project, under [**Where runs go**](/docs/guide/paired-computers/#defaults-and-each-project);
4. your defaults there;
5. the computer's default.

A computer that doesn't offer that model is passed over. When none of yours offers it, the run doesn't start and says so, as in "laptop doesn't offer claude-opus-5-6".

### Which computer and thread it uses

- When none of your computers has the project yet, the dialog asks for a computer and a T3 project, and remembers the pick. A checkout you pick with **Change** is remembered for the project too; your computers' order stays as it is.
- A run continues the ticket's or doc's own agent thread. It starts a fresh one when you pick another T3 project, or when the last run there used the computer's own token and this one has a token of its own (a play with narrowed [Nexul tools](/docs/guide/writing-plays/#nexul-tools), or a computer shared with you). A fresh thread reads the ticket again.
- A run gets a Nexul token of its own, so the [audit log](/docs/guide/audit-log/) can name it. A computer whose T3 Code or Nexul app is too old to take one is passed over, and the run says which to update. The Nexul app updates itself.
- Once a run has started it stays where it started, through its answers, **Continue this run** and a Nexul restart, even if you change your order meanwhile.

## Assign a ticket to an agent

To have an agent take a ticket when your computer is free, without pressing its play, assign the play to it. Click the face on a board card, or **Developer** on the ticket, and pick a play under **Agent**. The list holds every ticket play you may run in the project, whatever stage the ticket is in. You can only assign your own agent, never someone else's.

The run waits in your queue, as you, and starts when one of your computers can take it. What holds it back is what holds back an [auto play's run](/docs/guide/auto-plays/#when-a-run-waits-or-is-skipped), with the reason on the ticket, and it counts toward the workspace's [limits on automatic runs](/docs/guide/auto-plays/#limits-on-automatic-runs). While it waits or runs, the card names the play beside its mark. A computer someone shares with you under **Run agents** takes your assigned run only if its owner lets it take auto plays.

- **Reassign.** Picking another play replaces the run you assigned while it still waits.
- **Unassign.** **No agent** cancels the waiting run. A run that has started is stopped from the ticket instead.
- **Refused.** A ticket takes one agent at a time. Assigning is refused, with the reason, while another run goes or waits there (stop it or cancel it from the ticket's **Plays** section first), or while an agent holds a live claim on it (release the claim first). A claim that lapsed doesn't refuse it: assigning takes it off the ticket. The other way round, an agent can't claim a ticket an assigned run waits on. An auto play's run waiting for a computer holds nothing.

You can also assign from the ticket's thread: write `@Agent` and the play's name, such as `@Agent Fix with AI, start from the login form`. After `@Agent ` the message box lists the ticket plays you may run. The play is queued as if you had picked it, and its run gets your whole message along with the play's instructions. It runs on whichever of your computers can take it first, not the one picked in the message box. A name that matches no play you can see leaves `@Agent` as a plain mention. On a ticket a stranger wrote, run the play from the ticket instead. A message posted by an integration's or automation's token names no play.

## Several attempts at a ticket

For a hard ticket, pick **2** or **3** under **Attempts** in the run dialog before you press **Run**. That starts that many full runs, on your computers and your tokens. They run one after another, so three attempts take about three times as long as one.

Each attempt starts from scratch, on an agent thread, a worktree and a branch of its own, named like `ref-12-attempt-a1b2c3-1`, with what you picked in the dialog. It is told to open its own pull request, not to merge it, and to leave the ticket in its column. It isn't told that there are others, though an agent that reads the ticket's links can come across an earlier one.

The **Attempts** section below the ticket's description shows each one's state, how long it took and its pull request, and opens its run. A failed attempt goes on to the next. Stopping one, cancelling a queued one, or a ticket that is done, starts no more. Neither does merging in a ticket a stranger wrote, since you haven't read it here: press again to go on. Until the last one has started, no assigned play, pipeline or goal run takes the ticket in between.

Once an attempt you like has ended, press **Keep** beside it:

- The others stop, their runs leave the ticket's **Trail**, and their open pull requests are closed on GitHub. A message to `@Agent` in the ticket's thread then goes on in the attempt you kept.
- Nexul closes only pull requests linked to the ticket, from an attempt's own branch, in the project's repositories. It can't tell a person's work on such a branch from the agent's, so a pull request you pushed commits to closes too.
- It merges nothing and deletes no branch: merging the one you kept is yours to do.
- When it can't close one, because the GitHub App may not write to pull requests there, or can't find out whether it closed, it says so and you look at it on GitHub.

**Take back** undoes it: the runs come back and what it closed is reopened.

Only the person who pressed the play keeps an attempt or takes it back, in the web app. A play with narrowed [Nexul tools](/docs/guide/writing-plays/#nexul-tools) opens no pull request, so it runs once, and an auto play always starts one run.

## Follow a run

While a play runs, its button shows a spinner and opens the run; the other plays wait, greyed out. Every press leaves a **trail**, listed in the **Trail** section of the ticket, doc or Interview page. A trail shows to whoever started the run and to everyone who can see the play.

Open one to see:

- how it stands and for how long, who started it and from where, and the computer it runs on. On your own runs you also see the computers it passed over, and why;
- the model, the version of the play's instructions, its **Nexul tools**, the memories it was told to read, and the ones it found itself under **Read by itself**;
- **Tokens**, once the run has ended: the total, and how it splits into input, cached input and output. It is every token up to the run's last reply, subagents included, and shows only when all of them were counted. What the agent spends after that reply, such as on suggesting your next message, isn't in it. A run has none when T3 Code is older than 0.1.17, reported a partial count (as it does for most stopped or failed runs), or handed work to another thread. A Claude run on a T3 thread that was used before, such as a second run on the same ticket, has none either, because Claude counts what the earlier work left over with it. Neither has one you continued after it left a background task going, or one that went on by itself when such a task ended;
- what the agent said and did. While it works, its turn reads like a conversation, with a last line naming the step it is on, such as "Running bun run test". Each stretch then folds to a line such as "Worked for 14s · explored 2 files, ran 1 command". Click a tool, a file name or a command to see its arguments and result;
- the agents it handed work to, as one "3 sub-agents" row under its reply. Open it for a line per agent, and click one to read its conversation.

Nexul masks keys and passwords it recognises before it saves a trail. [Secrets in trails](/docs/guide/secrets-in-trails/) says what it catches and what it doesn't.

## Answer, steer or stop it

- **The agent asks you something.** A question card shows on the trail and on top of the thread's message box, and a dot on the ticket's **Thread** tab marks it until it is answered. Answer it and the same run carries on. You can answer in T3 Code instead. Whoever the run waits on gets an Inbox item, which also reaches their phone, and a second one if the question is still open an hour later. A question nobody answers for a day stops the run; **Continue this run** carries it on later.
  - An answer reaches only the question it was given to. If the agent asks something else by the time you send it, Nexul doesn't send it and shows the question to answer now.
  - Only a person signed in to the web or phone app answers: an access token, an agent or the run itself can't.
  - Someone with `plays:write` can answer a run you started by picking one of the agent's options. To type an answer of their own they need **Teammates can steer** on, which you can turn on under the question; the agent then reads it marked as theirs, not yours.
  - A secret the agent asks for, such as an API key, gets a secret card. What you save goes to T3 Code, never into the thread.
- **You want it to stop.** Press the stop square beside the play's button. You, or anyone who manages plays, can stop it, even while it waits on a question.
- **You want to steer it.** Type into **Steer this run** at the bottom of the trail and press **Send**. The agent reads it before its next step, without stopping, and the trail and the thread show it with your name. A steer that comes too late is noted on the trail; it never runs on its own. Steering needs T3 Code's newer orchestrator, and a run on someone else's computer can't be steered.
- **A teammate has the missing fact.** Turn on **Teammates can steer** beside **Send**, and anyone who can see the trail and write in its thread can steer it too, from their own browser or the phone. It is off for every run until you turn it on, and goes off again when the run ends.
  - The agent is told each of their messages comes from a teammate, not you, and that it gives it no access it didn't already have. A call that waits for your approval still waits for you.
  - Up to five steers can wait; they reach the run one at a time, in the order the trail shows. You, or anyone who manages plays, can turn the switch off, which drops the ones that hadn't reached it. One the run already has can't be taken back: stop the run instead.
  - A teammate's `@Agent` mention in the thread never steers your run: it waits for its own turn.

## When it goes quiet

- **The computer drops off.** The trail shows **Reconnecting to T3 Code…** and Nexul keeps trying. The run fails only if the computer stays unreachable for 15 minutes.
- **Nothing happens for 15 minutes.** The run **stalls**: it fails, its turn in T3 Code is stopped, and your inbox says so. Waiting on your answer doesn't count, but once you have answered, the agent has 2 minutes to carry on. A claim its agent held on a ticket lapses on its own.
- **T3 Code restarts.** If it resumes the turn, the run keeps going and the thread says **T3 Code restarted and resumed this turn**. When it doesn't within two minutes, the run ends interrupted.

## Continue a run

When a run you started has ended, type into **Continue this run** to send the agent its next step on the same thread. The play's instructions are not sent again. Mentioning **@Agent** in the ticket's or doc's thread does the same once your newest run there has ended. Only its starter continues a run. While a run is still going, or when someone else started it, the mention gets a plain agent reply instead.

If you keep working on the thread in T3 Code itself, the trail picks up those turns while you have Nexul open, and a run that had failed or been interrupted changes to **resumed** in your inbox.

If the thread is gone from T3 Code, the play starts again as a new run in the same place, with your message added to its instructions. When the project's folder is gone too, or Nexul doesn't know where an older run ran, it is placed again as a new press would be.

## Ask before a risky call

A run on your computer may do what that computer's token may. Mark tools on the token **Ask first** and every run on that computer stops before calling them until you approve the exact call in your Inbox, on the web or the phone; a denial tells the agent why. While a call waits on you, the run is not failed for going quiet: it gets the 30 minutes an approval stays open, then the usual 15 minutes to carry on. An auto play the run sets off, by moving a ticket for example, is held to the same tools. See [Ask before a risky call](/docs/guide/mcp-server/#ask-before-a-risky-call) for what else such a token asks about.

## On the phone

The [phone app](/docs/guide/phone-app/) runs and follows plays too.

- **On a ticket**: **Run a play** lists the plays you may run at its stage. Pick one: it asks for the play's inputs and for instructions for this one run, and starts on your first ready computer with your defaults. If none of your computers has the project yet, pick the computer once on the web. What runs is under **Working now**, the automatic runs waiting in the queue under **Queued**, each with **Cancel**, the plays a [loop breaker](/docs/guide/auto-plays/#limits-on-automatic-runs) stopped under **Stopped**, with **Reset**, and the runs that ended under **Earlier runs**.
- **On a doc**: **…** at the top, then **Plays and runs**, has the same on one screen, each play with **Run**.
- **On a stack**: the bolt at the top of its page lists the plays you may run on it.
- **Assign an agent**: the agent under a ticket's title is the play running or waiting there. Tap it to pick a play, or **No agent** to cancel yours.
- **A run**: its question first when it waits on one, then its steps as they happen, and the reply once it ends. Whoever started it, or someone with `plays:write`, answers the question, stops it with **Stop run** at the top, or, once it ended, says what to do next in the field at the foot. One question with up to three options takes one tap; for anyone but the starter, an answer in their own words needs **Teammates can steer**. While it works, that field steers it, for its starter and, with **Teammates can steer** on, for teammates. The starter turns that on in **…** at the top, which also has the run's tools, tokens and inputs.
- **Now**, the mark beside the bar at the bottom, turns while a play runs anywhere in the workspace and counts the runs waiting for your answer. Tap it to answer them, open what runs, or cancel what is queued.
- **Plays**, in the menu: what runs now across the workspace and what waits in the queue, then every play with what it does, or a line when one waits for an answer or its runs failed. A play's page has its on and off switch, its runs and what it has queued, with **Auto plays**, each with its own switch and, on a ticket play, **Test**, and **How runs went** over the last 7 and 30 days folded above them. New plays, and adding or changing an auto play, stay on the web.

## From an agent

`play_run` starts a play on the first of your computers that can take it, like the dialog, and `trail_list` reads trails.

- `computer_id` and `t3_project_id` run it on one computer instead, which you must do when none of your computers has the project. `computer_list` with a computer's id lists its T3 projects.
- `queue` true assigns a ticket play instead of starting it now, and `trail_update` `cancel` unassigns it.
- `attempts` asks for several; read them with `trail_list` and `queue`.
- `trail_update` `continue` steers or continues your own run.
- `deploy_id` on a stack play names one of the stack's deploys to diagnose.
