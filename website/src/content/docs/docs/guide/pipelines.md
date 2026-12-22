---
title: Pipelines and split goals
description: Run several plays on one ticket in a fixed order with a person's approval between them, or split a big ticket into pieces and run them all.
sidebar:
  order: 10
---

Two ways to do more than one [play](/docs/guide/plays/)'s worth of work. A **pipeline** takes one ticket through several plays, stopping where a person has to look. A **goal** is a ticket too big for one run: an agent splits it into sub-tickets, and you approve running them.

## Pipelines

A pipeline is a list of ticket plays in a fixed order, with gates between them: plan, a check of the plan, build, a sign-off. A workspace starts with none.

### Make one

Open **Agent → Ticket plays → Pipelines** and press **New pipeline**. Name it and add up to 20 steps, each a **Play** or a **Gate**. A gate has a name and may name one role; without one, anyone who can edit the ticket decides it. Making and changing pipelines takes `plays:write`, and deleting one `plays:delete`.

### Start it on a ticket

Under **Pipeline** below the ticket's description, pick it. Before anything runs you see every step and who decides each gate; **Start on my computer** agrees to that list. If someone changed the pipeline since you opened it, it is refused and shows you the new list. You must be allowed to run every play in it there.

Its plays run **as you, on your own computers, with your tokens**, one after the other, never on a computer someone shared with you. Each waits in your queue like a play you [assigned](/docs/guide/running-plays/#assign-a-ticket-to-an-agent). A ticket has one open pipeline at a time.

### Decide a gate

At a gate it stops and tells whoever may decide it: the role's holders, or you when it names none.

- **Approve** lets the next step start.
- **Send back** picks an earlier play and takes a note saying what has to change. That play runs again with your note, and so does every step after it.

If you started the pipeline and send it back yourself, the play starts at once. If someone else does, nothing runs until you press **Run it again on my computer**: nobody else can spend your tokens. The same button starts a step again when its run failed, was stopped or was cancelled.

### When it stops

- Once its ticket is done, it starts no further step; reopen the ticket and run the step again to go on.
- When a ticket a stranger wrote is merged into this one, the next step waits for you to read it and press the button again.
- If the account of whoever started it is closed, the pipeline ends.
- If a gate's role is deleted, nobody can decide it: cancel, give the gate another role and start again. Until then the pipeline doesn't start.

**Cancel pipeline** ends it and drops the run it has queued; a run already going goes on. You can cancel your own, and anyone who can edit the ticket can cancel any. Changing or deleting a pipeline leaves the ones already on tickets with the steps they started with.

Agents list, make and change pipelines and read one's progress on a ticket, but only a person signed in to the web app starts one or decides a gate. The phone shows the notices and opens the ticket; decide in the web app.

## Split a goal

**Split with AI** turns a big ticket into a plan you can review. Press it on the goal's ticket while it sits in a backlog column. The run reads the goal, its doc, its thread and the sub-tickets it already has, then files the missing pieces as sub-tickets under it:

- each is one outcome someone can see, small enough for one pull request, with acceptance criteria and how to verify each;
- each gets a suggested priority, and is blocked by the piece that has to land first;
- a product decision the goal leaves open becomes a piece whose body opens with "Needs a person: ...".

The pieces land in the project's first column with nobody assigned, and **nothing starts**. Read them under **Sub-tickets** on the goal, change or delete what you disagree with, then start each the usual way, or [approve running them all](#run-a-goals-pieces). Pressing it again files only what the existing sub-tickets don't cover.

A split leaves at most 20 sub-tickets under one ticket, counting those already there. You can add more by hand. It has no auto play. A goal's text may come from outside your team: see [what the play can still do](/docs/guide/built-in-plays/#what-a-play-on-tickets-and-docs-can-still-do).

## Run a goal's pieces

Once you have read the plan, **Run the sub-tickets**, under **Sub-tickets** below the goal's description, approves running them: pick a ticket play and how many may run at once, 1 to 10. It needs permission to change tickets in the project and to run the play. Each piece is then queued as soon as nothing blocks it.

**Approving pays for nobody but you, and only if you say so.** A run spends the computer and agent tokens of the person it runs as, so a piece starts only for someone who agreed to run it:

- its developer presses **Run on my computer** on it. A piece with a developer takes only that person's yes; one with none takes anyone's who may run the play;
- or its developer turned on **Always run … on my computer for sub-tickets I develop**. It is off until you turn it on yourself, covers the one play it names, and only pieces nothing has run on yet. A computer you switched off for auto plays doesn't take these runs;
- **Run mine and the unassigned ones on my computer**, in the approval, is your own yes to the pieces that are yours to run. It leaves out a piece someone outside your team wrote: read that one and press **Run on my computer** on it.

A yes starts one run, and any run on the piece uses it up. It is to the play, not to its wording: whoever may edit the play changes what your yes runs. It never lands on a computer someone shared with you, and it counts as an automatic run for the workspace's [limits](/docs/guide/auto-plays/#limits-on-automatic-runs).

Each piece shows its run: queued and why it waits, running, waiting on an answer, failed or finished. A finished run is not a finished piece: what a piece blocks starts once its pull request merges or it reaches a done column. When a run fails or stands on a question, the pieces it blocks say **Paused by** it; **Run again on my computer** tries it again.

To take it back, press **Don't run it** on a piece, turn the switch off, or press **Withdraw** on the goal; each drops the runs it still has queued. Moving the goal to a done column stops it too: no further piece starts while it is there. A run already going goes on until its starter stops it.

A yes also ends when the piece gets another developer, when it leaves the goal, when the goal's play changes, or when the goal is merged into another ticket. It doesn't come back if that is undone.

Agents see all of this with `trail_list`, the goal's `target_id` and `queue` true, and can cancel a queued run with `trail_update`; approving and agreeing are a person's, in the web app.
