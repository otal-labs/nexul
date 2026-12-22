---
title: Plays
description: Press a play on a ticket, a doc, or a project's interview, or let one start itself when a service crashes, and an agent on a computer does the work, with every step recorded.
sidebar:
  order: 10
---

A play is a button that starts an agent on a piece of work, such as **Fix with AI** on a ticket. The agent runs on your own paired computer, with your permissions, and its conversation lands in the ticket's or doc's thread. Before your first run, [add a computer](/docs/guide/paired-computers/) and [set it up](/docs/guide/computer-setup/).

## Run a play

1. Open a ticket, a doc, or a project's **Interview** page and press the play's button. A ticket play only shows while the ticket sits in the stage it belongs to.
2. In the run dialog, pick the memories the agent should read first under **Main**, and the ones it reads at the end under **Footer**. The dialog starts with what you picked last time for this play and project.
3. Add **Instructions for this run** if you want to steer it. They win over the play's own instructions.
4. Check **Where to run**. It names the first of [your computers](/docs/guide/paired-computers/#your-computers-in-order) that can take the run, and any it skips with why, such as "Skipping: laptop is offline". **Change** picks another of your computers and its T3 project for this one run; your order stays as it is, and a checkout you pick is remembered for the project. When none of your computers has the project yet, the dialog asks for a computer and a T3 project, and remembers the pick the same way.
5. Check the provider and model on the pill under it. They come from the project's settings or your defaults; change them here for this run only.
6. Start the run.

### Inputs

A play can ask for values each time it runs, such as a branch, an environment or a count. Add them under **Inputs** in the play's settings on the **Agent** page: a name (lower-case letters, digits and `_`), a type (**Text**, **Number**, **Choice** with its options, or **Yes or no**), an optional default, and whether it is required. Refer to each by its name in the play's instructions, such as "deploy the `branch` input to `env`".

The run dialog then shows a field per input, filled with its default, and **Run** stays off until every required one has a value. The agent gets the values as a list under "Inputs for this run", and the trail keeps them. A value that doesn't fit its input, such as a word for a number or a choice that isn't one of the options, is refused before anything starts. Inputs are ordinary text on the trail, masked like the rest of it, so don't use them for keys or passwords.

Agents see each play's `inputs` in `play_list` and pass values as `inputs` to `play_run`, such as `{"branch": "main", "dry": true}`; the same checks apply. A run nobody presses, from an auto play, an assignment or an automation, takes each input's default, and fails with the reason on its trail when a required input has none. So while one of a play's auto plays is on, the play can't be saved with a required input that has no default, and an auto play can't be switched on while the play has one: give the input a default first. A choice takes up to 20 options of up to 100 characters each.

A run keeps the target's T3 thread unless that thread is in another T3 project, which starts a fresh one; picking the same place again keeps it. A run that reaches Nexul on a token of its own (a play with narrowed **Nexul tools**, or a run on a computer shared with you) also starts a fresh thread when the target's thread was last used by a run on the computer's own token: it reads the ticket again instead of the earlier run's conversation. Nexul uses a picked T3 project only once the computer lists it. Once a run has started it stays where it started: an answer to its question, **Continue this run**, and following it again after a Nexul restart all go to its own thread, even if you change your order or your project's computers meanwhile.

If the play can't run, the dialog says why instead: no computer paired, a pairing that expired, or none of your computers able to take it, with the reason for each. A pressed run never waits for a computer. A play on a blocked ticket asks you to confirm first.

The agent decides where the ticket goes when it finishes. It reads your footer memories for that, so a footer memory that says "move the card to Review when the pull request is open" is how you get cards to move. With no such memory, **Fix with AI** leaves its pull request open and moves the card to the first review column.

### Several attempts at a ticket

For a hard ticket, pick **2** or **3** under **Attempts** in the run dialog before you press **Run**. The dialog says what that starts: that many full runs, on your computers and your tokens. They run one after another, never at the same time, so three attempts take about three times as long as one.

Each attempt starts from scratch, on an agent thread, a worktree and a branch of its own, named like `ref-12-attempt-a1b2c3-1`, with what you picked in the dialog. It is told to open its own pull request, not to merge it, and to leave the ticket in its column. It isn't told that there are others, though an agent that reads the ticket's links can come across an earlier one.

The ticket's **Attempts** section shows each one's state, how long it took and its pull request, and opens its run. A failed attempt goes on to the next. Stopping one, cancelling a queued one, or a ticket that is done, starts no more. Neither does merging in a ticket a stranger wrote, since you haven't read it here: press again to go on. Until the last one has started, no assigned play, pipeline or goal run takes the ticket in between.

Once an attempt you like has ended, press **Keep** beside it. The others stop, their runs leave the ticket's **Trail**, and their open pull requests are closed on GitHub. Nexul closes only pull requests linked to the ticket, from an attempt's own branch, in the project's repositories; it merges nothing and deletes no branch, so merging the one you kept is still yours to do. It can't tell a person's work on such a branch from the agent's, so a pull request you pushed commits to closes too. When it can't close one, because the GitHub App may not write to issues or pull requests there, or can't find out whether it closed, it says so and you look at it on GitHub. A message to `@Agent` in the ticket's thread then goes on in the attempt you kept. **Take back** brings the runs back and reopens what it closed.

Only the person who pressed keeps one, in the web app. A play whose **Nexul tools** are narrowed opens no pull request, so it runs once, and an auto play always starts one run. Agents ask for attempts with `play_run` and `attempts`, and read them with `trail_list` and `queue`.

## Assign a ticket to an agent

To have an agent take a ticket without pressing its play when your computer is free, assign the play to it. Click the face on a board card, or **Developer** on the ticket, and pick a play under **Agent**. The list holds every ticket play you may run in the project, whatever stage the ticket is in.

The run waits in your queue, as you, on your own computers, and starts when one of them can take it, like a run an auto play queued: your computer's **Runs at once**, the workspace's [limits on automatic runs](#limits-on-automatic-runs), one at a time, and a computer that is offline or not set up all hold it or stop it, with the reason on the ticket. It counts as an automatic run toward those limits. While it waits or runs, the card names the play beside its mark. You can only assign your own agent, never someone else's. A computer someone shares with you under **Run agents** takes your assigned run only if its owner lets it take auto plays, since nobody there chose a run that may start later, unattended.

- **Reassign.** Picking another play replaces the run you assigned while it still waits.
- **Unassign.** **No agent** cancels the waiting run. A run that has started is stopped from the ticket instead.
- **Refused.** A ticket takes one agent at a time, so assigning is refused, with the reason, while another run goes or waits there (stop it or cancel it from the ticket's **Plays** section first), or while an agent holds a claim on it (release the claim first). The other way round, an agent can't claim a ticket an assigned run waits on, and `ticket_list` `ready` leaves it out; an auto play's run waiting for a computer holds nothing.

Agents assign with `play_run` and `queue` true, and unassign with `trail_update` `cancel`.

You can also assign from the ticket's thread: write `@Agent` and the play's name, such as `@Agent Fix with AI, start from the login form`. After `@Agent ` the message box lists the ticket plays you may run. The play is queued exactly as if you had picked it, and its run gets your whole message along with the play's instructions. It runs on whichever of your computers can take it first, not the one picked in the message box. The thread says it is queued, or why it didn't start. A name that matches no play you can see leaves `@Agent` as a plain mention, and on a ticket a stranger wrote, run the play from the ticket instead. A message an integration's or automation's token posts never starts an agent, so its `@Agent` names no play.

## Follow a run

While a play runs, its button shows a spinner and opens the run; the other plays wait, greyed out. Every press leaves a trail, listed in the **Trail** section of the ticket, doc, or Interview page. A trail shows to whoever started the run and to everyone who can see the play. Open one to see how it stands and for how long, who started it and from where, the computer it runs on and whether that computer is online (on your own runs also the computers it passed over, and why), the model and the version of the play's instructions it used, its **Nexul tools**, the memories it was told to read and the ones it found and read itself (**Read by itself**, which grows while it runs), and a transcript of what the agent said and did. While the agent works, its turn reads like a conversation under "Working for 2m 10s": what it says as prose, what it is thinking as a muted line in italics, the tools it ran between two of them as one line such as "Used Nexul 3 times, ran 2 commands", and a last line naming the step it is on, such as "Running bun run test". Each stretch of work then folds to a line such as "Worked for 14s · explored 2 files, ran 1 command". Open a tool line to see the files it read or edited, the commands it ran (neighbours listed under one count, without the `cd` into the run's own folder), and any other tool it called. Click a file name, a command, or a tool to see its arguments and result. When the agent hands work to other agents, they sit under its reply as one "3 sub-agents" row; open it for a line per agent, and click one to read its conversation.

How a play's runs went shows on the web under **Agent**: open a play's row and its **Runs** section has one line for the last 7 days and one for the last 30, each with the runs, the share that succeeded, how many were redone, failed or stopped, and the median time from start to end. A run **succeeded** when it ended done and the play didn't run on the same target again within a day of its end; one that did is **redone**. A run started by an auto play on a schedule or when a doc changed doesn't make the run before it a redo, since those come back to the same target by design. A run that ended done in the last day is in neither until that day has passed, so it doesn't move the share yet. The time counts any wait for an answer. Only runs you can open are counted, and a run that never reached a computer isn't. These figures can't say whether the work was right (a ticket's **Evidence** says that). Nexul shows no tokens or cost: runs happen on your own computer under your own sign-in, and it never sees a bill. Agents read the same figures as `run_stats` from `play_list` with a play's id.

### Secrets in a trail

Before a trail is saved or pushed to anyone's screen, Nexul replaces secrets it finds in it with `[masked secret]` (a token Nexul made, such as an MCP token, becomes `[redacted token]`). The same goes for a run's messages in the thread, an interview round saved from your answer, and the output a crash investigation is handed. It looks for two kinds:

- **Values your instance holds.** A connector's or sign-in provider's credentials, a bot's webhook token, a computer's pairing token, an automation secret, the secret of a notification destination or an invitation, a value read from a secret reference such as 1Password, and each stack environment value whose name ends in `SECRET`, `SECRET_KEY`, `TOKEN`, `PASSWORD`, `PASSWD`, `PASS`, `API_KEY`, `APIKEY`, `PRIVATE_KEY` or `ACCESS_KEY`. For a webhook or other URL, the part after the host is masked. A value shorter than 20 characters is masked only where it stands as a word of its own; a longer one wherever it appears.
- **Well-known key shapes.** Private key blocks, the credential after `Bearer`, the password in a URL such as `postgres://app:password@db`, a `NAME=value` line whose name ends in one of the words above (the value runs to its closing quote, or to the next space), `password=` flags, `"password": "…"` fields in printed JSON, JWTs, and GitHub, GitLab, AWS, Slack, Stripe, `sk-` and Google API keys.

When in doubt it masks: a hidden line is better than a leaked key. A run that hid something shows **Masked** with a count beside its other facts, on the web and on the phone, and `trail_list` returns it as `masked`. The count is per occurrence, so one key printed three times counts three, and it includes a placeholder someone typed. Masking can't be undone or turned off, and nobody can reveal a masked value. It applies to what is saved from now on: trails saved before this release keep what they hold.

What it doesn't catch, so keep real keys out of what agents print:

- A secret with no known shape that Nexul hasn't opened since it last started. Nexul learns a value when it opens, reads or makes it, so after a restart a stack's values are masked once the stack has been read again.
- A short or plain-word secret, such as `postgres`: a value is learned only when it is 16 characters or longer, or 8 or longer with three of lower case, upper case, digits and symbols, so an ordinary word is never blanked from everyone's trails. A value with a space or a non-ASCII character in it is never learned either. On a `NAME=value` line the shape still masks it.
- A secret Nexul keeps only as a hash, such as a check's ping token or an invitation link, once it is forgotten: Nexul learns it when it makes it, and forgets it at a restart, or when 20,000 newer values push it out.
- An encoded form of a secret, such as base64 or a URL-encoded string, and YAML `key: value` lines.

While a run is going:

- **The agent asks you something.** A question card shows on the trail and on top of the thread's message box, and a dot on the ticket's **Thread** tab marks it until it is answered. Answer it and the same run carries on. You can answer in T3 Code instead, picking an option or typing your own; the card then shows that answer. An answer reaches only the question it was given to: if the agent asks something else by the time you send it, Nexul doesn't send it, says so, and shows the question to answer now. Whoever the run waits on gets an Inbox item, which also reaches their phone, and a second one if the question is still open an hour later. A question nobody answers for a day stops the run, with the reason on its trail; **Continue this run** carries it on later. Only a person signed in to Nexul's web or phone app answers: an access token, an agent, or the run itself can't. If you run an agent that starts and watches other runs, it can no longer answer their questions over MCP or with a token: such a question now waits for a person, reminds once, and stops the run after a day. A secret the agent asks for, such as an API key, gets a secret card in the thread the same way; what you save goes to T3 Code, never into the thread.
- **You want it to stop.** Press the stop square beside the play's button. You, or anyone who manages plays, can stop it, even while it waits on a question.
- **You want to steer it.** Type into **Steer this run** at the bottom of the trail and press **Send**. The agent reads it before its next step, without stopping, and the trail and the thread show it with your name. A steer that doesn't make it into the run, for example because the run ended first, is noted on the trail; it never runs on its own. Steering needs T3 Code's newer orchestrator, and a run on someone else's computer can't be steered. An agent on your own token steers your run with `trail_update` `continue`.
- **A teammate has the missing fact.** Only you steer your run until you turn on **Teammates can steer** beside **Send**. Then anyone who can see the trail and write in its thread can steer it from their own browser or the phone app while it runs; nobody can through a token, MCP or an automation. The agent is told each of their messages comes from a teammate, not you, and that it gives it no access it didn't already have: the run keeps your computer and your Nexul tools, and a call that waits for your approval still waits for you. Turn it off again at any time, and a steer that hadn't reached the run yet is dropped; anyone who manages plays can also turn it off. A steer reaches the run within moments of being sent, and one it already has can't be taken back: stop the run instead. It is off for every run until you turn it on, and goes off again when the run ends. Steers reach the run one at a time, in the order the trail shows, and up to five can wait; when two people steer in opposite directions, the agent gets both, each with its author, and you decide, or stop the run. A teammate's @Agent mention in the thread never steers your run: it waits for its own turn, and a question the agent asks you is answered only by you, or by whoever manages plays from the trail.
- **The computer drops off.** The trail shows **Reconnecting to T3 Code…** and Nexul keeps trying. The run fails only if the computer stays unreachable for 15 minutes; until then it keeps its place in the computer's **Runs at once**.
- **Nothing happens for 15 minutes.** The run stalls: it fails, its turn in T3 Code is stopped, and your inbox says the play **stalled** rather than failed, so you can tell a run that went quiet from one that hit an error. Waiting on your answer doesn't count, but once you have answered, the agent has 2 minutes to carry on: a run that takes the answer and then says nothing stalls then, not after 15. If its agent had claimed a ticket, the claim lapses on its own once the agent stops renewing it, and the ticket is free for the next run.

When a run you started has ended, type into **Continue this run** to send the agent its next step on the same thread. The play's instructions are not sent again. Mentioning **@Agent** in the target's thread does the same once your newest run there has ended, so the board card shows the run going again. Only its starter continues a run: it carries on in their name, on their computer. While a run is still going, or when someone else started it, the mention gets a plain agent reply instead, as a turn of whoever wrote it. If you keep working on the thread in T3 Code itself, the trail picks up those turns while you have Nexul open. When that picks up a run that had failed or been interrupted, such as one cut off by a Nexul upgrade, its inbox notice changes from **failed** or **interrupted** to **resumed**. If T3 Code restarts mid-run and resumes the turn, the run keeps going and the thread says **T3 Code restarted and resumed this turn**; when T3 Code doesn't resume it within two minutes, the run ends interrupted. If the thread is gone from T3 Code, the play starts again as a new run in the same place, with your message added to its instructions; when the project's folder is gone too, the run is placed again as a new press would be. When Nexul doesn't know where an older run ran, the run dialog opens on **Where to run** instead, with your message filled in.

A doc play locks its doc when it starts, so nobody edits the doc under the agent, and the doc stays locked afterwards. Someone with the lock permission unlocks it. **Clarify via AI** and **Update doc via AI** are the exceptions: they unlock the doc when their run ends.

## The built-in plays

Every workspace starts with these. They are ordinary plays: rename, edit, or delete them.

| Play | Runs on | What it does |
|---|---|---|
| **Fix with AI** | a ticket in an In progress column | Builds the ticket on its own branch, proves each acceptance criterion, and opens a pull request with the computer's own GitHub sign-in. A ticket still in a backlog column is moved to In progress first. On a ticket that failed testing it carries on from the failed report. It finishes as the project's finishing memory says; with none, it leaves the pull request open and moves the card to review. |
| **Test with AI** | a ticket in a Testing column | Tests the ticket against its acceptance criteria, then passes or fails it. |
| **Plan tests with AI** | a ticket in a Testing column | Writes a test plan from the ticket and its pull request's diff, with steps and expected results, as a note on the ticket. See [Plan tests](#plan-tests). |
| **Review with AI** | a ticket in a Review column | Reviews the ticket's open pull request at its exact head commit without changing anything, and posts one advisory comment on it. See [Review with AI](#review-with-ai). |
| **To tickets via AI** | a doc | Splits the doc into thin, ordered tickets, each with acceptance criteria, how to verify it, and its blockers, and makes you their developer; reassign the ones someone else builds. It asks nothing: a decision only a person can make becomes a ticket of its own, whose body opens with "Needs a person: ...", and it blocks the tickets that wait on it. |
| **Clarify via AI** | a doc | Asks the doc's authors about what it leaves open, a round at a time. See [Clarify a doc](/docs/guide/docs-tickets-and-board/#clarify-a-doc). |
| **Update doc via AI** | a doc | Writes the answers to the doc's questions into it, without asking more. See [Clarify a doc](/docs/guide/docs-tickets-and-board/#clarify-a-doc). |
| **Interview** | a project's Interview page | Asks follow-ups and writes the project's rules for agents. See [Interview](/docs/guide/interview/). |
| **Draft interview** | a project's Interview page | Drafts interview answers from the project's sources. |
| **Audit via AI** | a project's Interview page | Checks code against the interview memory and writes the findings as a doc. |
| **Decisions check** | a ticket in a Done column | Records in the project's decisions log whether the ticket changed how the project works. See [The decisions check](#the-decisions-check). |
| **Investigate a crash** | a stack, when one of its services crashes or a deploy fails, or a failed deploy's **Diagnose** | Reads a failed deploy's log or a crashed service's output, finds the cause, and writes it down. It never deploys. See [Investigate a crash](#investigate-a-crash). |
| **Fix PR with AI** | a ticket whose pull request's checks fail or whose reviewer asks for changes | Fixes the pull request on its own branch and pushes to it, never opening a second one. See [Fix a pull request](#fix-a-pull-request). |
| **Triage with AI** | a new ticket in a backlog column | Suggests or sets its type, category, priority and labels, names likely duplicates, and leaves one note. Nothing it changes starts another play. See [Triage new tickets](#triage-new-tickets). |
| **Classify the failure** | a ticket in a Testing column | Labels why its tests failed: product bug, flaky, environment, test data or infra, from the CI reports and test history. Only a product bug moves it back. See [Label why a test failed](/docs/guide/ci-test-reports/#label-why-a-test-failed). |
| **Split with AI** | a goal ticket in a backlog column | Files the goal's pieces as sub-tickets under it, each with acceptance criteria, a priority and its blockers, left open with nobody assigned. It starts nothing. See [Split a goal](#split-a-goal). |
| **Draft release notes** | the doc a [release](/docs/guide/releases/#draft-the-notes) is listed in | Drafts the release's notes from its tickets and their pull requests, for a person to edit. Off until someone turns it on, and pressed from the release's page. |
| **Draft retrospective** | an episode's [retrospective](/docs/guide/stacks-and-deploys/#draft-the-narrative) | Drafts What happened and Why it happened from the doc's timeline, and proposes a follow-up ticket for each change listed, which you approve one by one. Off until someone turns it on, and pressed from the episode's page. |
| **Heal tests with AI** | a ticket in a Review column whose tests fail | Judges each failing test against the ticket and its pull request's diff: updates the tests in a new pull request when the product changed on purpose, or files a bug when it broke. See [Heal a failing test](#heal-a-failing-test). |

**Test with AI** works like pressing **Pass** or **Fail** yourself. It never tests production: with no safe test environment it stops and says a branch deploy is needed. A pass moves the card to the first Done column; a fail moves it back to In progress. Either way it posts what it checked, one line per criterion, and at least one screenshot to the ticket's thread, headed **Verified by AI**, so you know which result to look over; a fail adds steps to reproduce, the expected result and the actual result. Leave out footer memories that move the card for this play, because the result already does.

On a bug, a ticket play tells the agent which ticket the bug was found in, so it can read that ticket and its pull requests.

## Create or change a play

Open **Agent** in the sidebar. It has one tab per play type: **Ticket plays**, **Doc plays**, **Stack plays** and **Interview plays**, each with how many plays it holds. A tab lists its plays as a tree. A play is a row with its name, a line under it (the stage its button shows in on a ticket, then its description, for a ticket play; the description for any other), how many runs it made in the last 7 days, when the last one started, and a switch that turns it on or off as soon as you flip it. Press **New ticket play**, **New doc play** and so on at the top to make one of the tab's type. Press a play's row and its settings unfold under it, with **Save** and **Cancel** at the foot; the address keeps which row is open, so you can link to it. Right-click a row for **Edit**, **Clone**, **History**, **Permissions…** and **Delete**. **Clone** opens a new play filled in from it and named with " copy" after its label. On a built-in play, it copies the instructions onto a [template](/docs/guide/memories/#templates) instead. The **Computers** button at the top, with how many of your computers are online, opens your computers and where runs go. A play has:

- **Label**, the button text. Each play in a workspace has its own label, ignoring case, since an automation names a play by it; a label already in use is refused at the field. Renaming a play that automations still call by its old label with `runPlay` asks first and names them, since they fail until their code uses the new label; **Rename anyway** saves it.
- **Type**: ticket, doc, interview, or stack. It can't change later.
- **Button shows in**, the one board stage a ticket play shows in.
- **Works in**, the project repository its runs use: **App repository**, or **Tests repository** for a project that keeps its tests in a separate one. A project without one runs it in the app's. A run an automation starts from a git event works in that event's repository instead. See [Choose where turns run](/docs/guide/paired-computers/#choose-where-turns-run).
- **Needs**, the [labels](/docs/guide/paired-computers/#choose-where-turns-run) a computer must have to take its runs, such as `gpu` or `windows-vm`. Type one and press Enter; the box suggests the labels on your computers. A run, pressed or automatic, goes to the first computer in its person's order that has every one, and a computer missing one is passed over with "laptop doesn't have gpu". With none, any computer can take it. Saving a play lets its waiting runs try again at once.
- **Nexul tools**, the Nexul MCP tools its runs get: **Every tool**, **Read only** (anything it can read, and no changes in Nexul), or **Tickets and docs** (changes to tickets, docs and messages, memory proposals, pull request reviews, and reads of projects, pull requests and the run's own account). With **Tickets and docs**, **Writes memories** decides whether its runs may also create, change and delete [memories](/docs/guide/memories/#proposed-memories) or only propose them for a person to accept; it is off for a new play, and on for a play you made before the switch existed. Of the built-in plays, Interview, Draft interview, Audit and Decisions check have it on; the others can only propose, also where you had changed one to write memories, so turn it on for those once. A run keeps what its play said when it started. A run of a narrowed play reaches Nexul on a token of its own, which lists and allows only those tools, works nowhere but Nexul's MCP server, and is revoked when the run ends or when Nexul restarts. Its agent's requests carry about a quarter of the tool definitions. Neither narrowed set hands out a credential such as a bot's webhook URL, and an @Agent in a message the run posts starts no turn. A narrowed run files at most 50 tickets in all, sub-tickets included and deleted ones still counted, however it sends them; the next one is refused with the reason. You, runs with **Every tool** and imports have no such cap. Nothing a narrowed run changes starts an [auto play](#auto-plays): a ticket it files, moves or assigns shows a **didn't run** line for each auto play that would have run, so a narrowed run never hands its work to a play with more tools. The computer's T3 Code needs its newer orchestrator and a Claude or Codex provider for this; an older one refuses the run with that reason. Your own permissions still apply on top.

  This limits Nexul's tools only. The run's shell, files and git work as before. Its changes in Nexul start no auto play, but an [automation](/docs/guide/automations/) listening for them still runs. The computer's own Nexul token, which serves every tool, sits in plain text in its provider's config (`~/.claude.json`, `~/.codex/config.toml`), where an agent with a shell on that computer can read it. So a narrowed play keeps an ordinary run to its job and its requests small; it is not a lock against a run determined to get around it.
- **Description**, shown as the button's tooltip.
- **Instructions**, what the agent should do on every run.
- **Enabled**, the switch on its row, which saves as soon as you flip it, and **Projects**, the ones its button shows in; leave one out and the button never shows there.

**History** at the foot of the unfolded play opens its versions: each with its date, its words added and removed, and the instructions it held; **Restore this version** saves an older one again as the newest.

A built-in play says whether its instructions match the instance's template, with **Reset to instance template** when they don't. See [Templates](/docs/guide/memories/#templates).

To choose who may see, run, edit or delete one play, right-click its row, pick **Permissions…**, and set **See this play**, **Run**, **Edit** or **Delete** to **Allow** or **Deny** for a role or a person; see [Permissions on a project, a folder, a doc or a play](/docs/guide/people-and-access/#permissions-on-a-project-a-folder-a-doc-or-a-play). Running a play needs seeing it: for a role or person denied **See this play**, the **Run** row keeps its own answer and adds a line such as "Can't run while See this play is denied · Denied on play Deploy prod for role Client".

A play someone can't see is gone for them: from the **Agent** page, the buttons and menus on tickets, docs and the Interview page, its auto plays and queued runs, and agents' `play_list`, and its link is not found. Its auto plays never run on them. Runs it already made stay readable to whoever started them and to everyone who can see the play.

## Auto plays

An auto play starts its play by itself when something happens to a ticket, a doc, or a stack, so nobody has to press the button. A play can have several. They sit under the play's row on the Agent page, one indented row each, and a muted **+ Add auto play** after them adds another. Interview plays have none.

Each auto play is a row with a bolt and the auto play as a sentence, such as "When it enters In progress, developer is Sam", then a pill for each of your computers it would run on, each with a dot for whether it is online. When it runs as the ticket's developer, the tester or whoever caused it, the person is only known when it fires, so one muted pill says so ("The developer: their computers"). A switch at the end turns it on or off; a switched-off row reads in grey. A new one starts switched off. Press a row and its editor unfolds under it; **Delete** is at its foot. Switching one off, or deleting it, skips the runs it still has queued.

An auto play has:

- **When**, the moment it waits for. A ticket play: the ticket becomes unblocked, enters a stage, is created, gets a developer, gets a tester, fails a test, has a pull request whose checks fail, or has a pull request a reviewer asks to change (see [Fix a pull request](#fix-a-pull-request)). Setting the developer or tester after the ticket entered a stage counts as entering it again for that stage's auto plays when the change is what lets them run: their conditions now match, or they now have someone to run on. A ticket brought in by an import, or by the first batch of a GitHub [issue sync](/docs/guide/projects-and-repositories/#sync-github-issues-to-tickets), starts nothing and says nothing. A ticket Nexul files itself (error tracking's, crash, error-rate and check tickets), whose text may come from outside your team, starts nothing either, and shows a **didn't run** line saying why. So does anything a narrowed run changes. A doc play: the doc is created, or changes. A change counts once edits have stopped for 10 minutes, and never for an agent's edits. A stack play: a service crashes, recovers once it has run steadily again, or the stack's share of 5xx answers goes over its [error-rate rule](/docs/guide/stacks-and-deploys/#error-rate). The last names no service, so a condition on the service never matches it, and the run is told the stack and reads its open episode with `stack_get`.
- **Only if**, conditions on the ticket's or doc's fields: type, project, stage, status column, category, label, developer, tester, whether it has a source doc or a linked pull request, and whether it is blocked; a doc's project and folder; a stack's project, the stack, and the service by name. Add one condition per row and pick whether all or any of them must match; an auto play that already has a group inside a group keeps showing it. With no conditions, every match of the moment runs it.
- **Priority**, High, Normal, or Low, with rules such as "High if Type is Bug" checked in order, then the level for everything else. A higher priority runs first in the person's queue.
- **Repeat**, how often the same ticket or doc may start it: any time, once an hour, once a day or once a week. A new auto play starts at once an hour. A match inside the window does not run, and its thread shows a skipped line saying when it last ran.
- **Runs as**, who it runs as, on their computers in their order: the ticket's developer, its tester, whoever caused the moment, or a person. A doc play has no developer or tester, so it offers whoever caused it and a person. A stack play offers only a person. See [Run as a person](#run-as-a-person).
- **On computers**, which of that person's computers may take its runs: **Any computer**, **Labelled** (a computer needs at least one of the labels you pick), **Not labelled** (a computer with any of them is left out), or **Only these**, which names computers and is offered only when it runs as a person. Under it, "Right now that's" lists the computers it reaches now, and strikes through the ones the rule leaves out, or that take no auto plays.
- **Memories**, extra memories each run reads, beside the ones always included, picked the way the run dialog picks them. The list holds every project's memories, each named with its project, and a run reads only the picked ones from its own ticket's, doc's, or stack's project. Deleting a memory takes it off every auto play that picked it.

The play's own **Button shows in** stage does not apply to an auto play; add a **Stage is** condition instead. A run waits until one of its person's computers can take it, and its conditions are checked again before it starts. How much runs is limited by each computer's **Runs at once** and, once someone sets them, by the workspace's [limits on automatic runs](#limits-on-automatic-runs).

An auto play may narrow which of that person's computers take its runs with a **computer rule**, set under **On computers** or by an agent through `play_update` as `computer_rule`: `labels_in` (a computer needs at least one), `labels_out` (a computer with any is left out) and, on an auto play that runs as a person, `ids` (only those computers, each one the person owns or may run agents on). A computer the rule leaves out shows in the run's reasons as "left out by the auto play's computer rule". A named computer that is later removed, or no longer shared with that person, reads as **Removed computer** in the editor and is skipped when a run is placed; once none of the named computers is left, each run ends at once as didn't run, saying so, and never goes to another computer. A run you press yourself ignores the rule. If nothing is paired yet, a computer needs pairing again, none of their computers holds the project, or none is online, set up, and free, the run waits rather than failing and starts once that is fixed, on whichever computer can take it then. The person it runs on needs to see the play and hold `plays:run`; if they can't see it, it doesn't run, and says why only to those who can.

**Each computer takes 1 run at a time** by default, pressed or automatic. Set its **Runs at once**, up to 5, in the computer's details under **Computers** on the [Agent page](/docs/guide/paired-computers/#your-computers-in-order). Beside the workspace's [limits](#limits-on-automatic-runs), it is the only limit on how much runs. A full computer is passed over for the next one in its person's order, so an auto run waits ("computers busy") only when every computer that could take it is full, and starts as soon as one has room. Runs side by side work best when new threads start in their own worktree. The **Repeat** setting on an auto play is a different thing: how soon the same ticket may start that auto play again.

Under the list, "Right now" says how many runs of the play are queued and whom they wait on, such as "1 waiting on Alice (computers busy)".

On the ticket, the rail's **Plays** section shows what is waiting: each queued run with its person and why it waits (no computer can take it, computers busy, ticket busy, or what to fix in their computer setup, with a link to where they fix it), and **Cancel** for that person or anyone with `autoplays:write`. The person it runs on also sees the reason for each of their computers, such as "laptop is offline; build-box is full (2 of 2 running)"; nobody else does. When the reason is a computer's checkout, they fix it right there under the run: **Pick a checkout** between the clones the computer has, or **Add it to** the computer when it has none. The pick is saved on the project's run settings for that computer, even one the project doesn't list, and the run tries again at once. A run's trail offers the same fix for a computer it passed over. On the board, the ticket's card shows a clock beside its key while a run waits, until the run starts and the spinner takes its place. What already happened sits in the ticket's thread at the time it happened: "Fix with AI skipped: no longer unblocked" when the ticket stopped matching before the run's turn came, or "Fix with AI didn't run" with the reason when there was nobody to run it on. **Run it** on the latest one runs the play on your own computer. A ticket with no thread yet shows these lines above **Start thread**. A doc shows the same: queued beside its trail, skipped and didn't run in its thread, or beside its trail too while it has no thread.

### The flow's auto plays

Every workspace comes with three auto plays already set up, switched off, so a doc's tickets can build and test themselves once you turn them on:

- **Fix with AI**, "When a ticket **enters In progress**", runs on the ticket's developer. It also builds again after a failed test, since a failed test report moves the ticket back to In progress.
- **Fix with AI**, "When a ticket **becomes unblocked**", if the ticket is in a backlog column, runs on the ticket's developer, one run at a time. Its run moves the ticket to In progress, and the In progress auto play waits behind it and is skipped once the ticket has moved on, so a ticket is built once.
- **Test with AI**, "When a ticket **enters Testing**", if the ticket has no tester, runs on whoever moved it there, which for a ticket built hands-off is the developer whose run moved it. A ticket with a named tester waits for that person. A project's setup wizard offers this one on its **Finish** step.

Turn on the ones you want under each play on the Agent page. Then start the first ticket of a doc's tickets by moving it to In progress, or by pressing **Fix with AI** on it; the rest follow as their blockers land. The first two need the ticket to have a developer, which **To tickets via AI** sets to whoever ran it. **One at a time** on the unblocked one builds tickets that a blocker frees together one after another, in the same checkout; pick **Can overlap** under **Overlap** if your computers start each run in its own worktree and you want them built side by side.

### On a schedule

A ticket play's auto play can wait for a **schedule** instead of something happening to one ticket: a cron expression read in a timezone, such as `0 23 * * *` in Europe/London for every day at 23:00. It fires at most once an hour, and when clocks go back a time that comes twice fires the first time only (a schedule for every hour keeps firing every hour). Each firing is a **sweep**: every ticket of the workspace that the play takes and the conditions match, highest priority first and in board order within a level, waits in the queue as one batch. The everyday case is "overnight, take every ticket in Backlog of this project": add a **Project is** and a **Stage is** condition and let it run.

To set one up, press **+ Add auto play** under the play, and pick **On a schedule** under **When**. Type the schedule, such as `0 23 * * *`, and the timezone it reads in, which starts as your own; the line under them says it in words, such as "Every day at 23:00, London", or what is wrong with it. Under **Sweep**, set **At most** tickets a sweep and **Start nothing after**, and leave the time empty to run until the tickets are done. The auto play's row reads as the schedule in words, and once it has swept its editor shows "Last sweep Today at 23:00: 4 finished, 1 asked". Press that line to open the sweep's digest.

- **At most** caps the tickets one sweep takes, 1 to 100, 10 by default. The rest wait for the next sweep, and the digest says how many.
- **Start nothing after** is a time in the same timezone, such as 07:00: the sweep starts nothing after it and skips what is left, so a night can't run into the morning.
- A ticket that already has a run going or waiting, or a run queued, is skipped with a line saying so. While a sweep's run works on a ticket, other auto plays leave it alone, so the run moving the card to In progress doesn't start the In progress auto play on it too.
- Every matching ticket is tried. Write the play's instructions so that a run which meets a decision it can't make moves the ticket to In review with a question instead of guessing; the digest shows those runs as **asked**.

When nothing of the sweep waits or works any more, everyone its runs went out as gets one notification, such as "Fix with AI swept 6 tickets: 4 finished, 1 asked, 1 skipped". It opens the sweep's digest: each ticket, whether it finished, asked, failed, was skipped and why, or didn't run, where it stands now, and the bugs found in it during the sweep.

To start a machine before the sweep and stop it after, such as a virtual machine the runs need, write an [automation](/docs/guide/automations/) on `auto_play.sweep_started` and `auto_play.sweep_finished`. Runs queued while the machine boots wait for its computer to come online, as any run does.

Agents set a schedule with `play_update`: `"moment": "schedule"` and a `schedule` with `cron`, `timezone`, `stop_at` and `max_runs`. `play_list` shows each schedule's last sweep and its counts.

### One at a time

Any auto play can let one of its runs go at a time: pick **One at a time** under **Overlap**. Give it a **resource** name, such as `windows-vm`, and its runs go one at a time with every other auto play that names the same resource, so a sweep on the Windows machine and an In progress auto play that also uses it never run side by side. A held run waits as "one at a time". A run stopped on a question lets go, since it isn't using the machine. If another run has the machine when you answer, your answer is kept, the run reads **Answered, waiting its turn**, and it goes on before any queued run once the machine is free; answering in T3 Code itself sets it going at once. A run whose computer is offline when you answer keeps your answer the same way and reads **Answered, waiting for** that computer. If the computer is removed from Nexul meanwhile, the run can't go on, its thread says so, and you can only stop it. This is on top of each computer's **Runs at once**, which counts every run on that computer.

### Limits on automatic runs

Auto plays, sweeps and automations can start runs all night. **Limits** in the Agent page's header puts a brake on them, counted in runs started: Nexul never sees what a run costs, since it runs on your own computer with your own sign-in. Both limits start off, and with them off every play runs as before. Setting them needs `workspaces:write`; the button shows how many automatic runs started this month, such as "12 of 200 this month".

- **Automatic runs a month** caps what the workspace's auto plays, sweeps and automations start in a calendar month, UTC. Past it, nothing starts by itself until the 1st or until someone raises it. Whoever set it hears once at 80 percent and once at the cap, in their inbox, or the instance's Owners once that person may no longer change the workspace. On the phone the notice opens on its text and says to lift the cap on the web.
- **Loop breaker** stops one play on one ticket, doc or stack once it started that many automatic runs there in 24 hours, 2 to 50, or after its last two automatic runs there failed the same way (numbers and a usage limit's reset time aside). A tripped breaker stays tripped, past the 24 hours, until a person resets it. Switching the breaker off resets every tripped one.

A run a limit stops doesn't start, and the thread says which limit and how to lift it: "Fix with AI didn't run: the workspace's cap of 200 automatic runs a month is reached", or "the loop breaker stopped Fix with AI on this ticket (5 automatic runs in 24 hours)". The person it would have run on is told, as for any run that couldn't start. A run already going is never stopped. An automation can't step around the limits: it starts plays with `runPlay`, which queues them, and its `@Agent` mentions start no turn.

A tripped breaker shows under **Plays** on the ticket's rail (or the doc's), as "Fix with AI stopped by its loop breaker" with why. **Reset** lets it start by itself there again; the ticket's developer and anyone with `autoplays:write` can press it, and its count starts again from then. Pressing the play yourself still runs: the thread and a notice say the breaker is tripped, and the breaker stays as it was.

Agents read the limits with `workspace_list` and an id, set them with `workspace_update` `auto_run_caps` (`monthly_runs`, `breaker_runs`, 0 for off), see a ticket's tripped breakers with `trail_list` `queue: true`, and reset one with `trail_update` `reset_breaker: true`. The events `auto_play.cap_crossed`, `auto_play.breaker_tripped`, `auto_play.breaker_reset` and `auto_play.caps_updated` let an [automation](/docs/guide/automations/) act on them.

### Test an auto play

**Test**, at the foot of a ticket play's auto play editor, shows what the auto play would do if it were switched on now, as it stands in the editor, saved or not, on or off. Nothing is saved, queued, posted or started, no agent is asked anything, and the test counts toward neither limit above.

The answer opens above the editor's foot: "Would take 3 of 42 tickets now", then each ticket it would take, in the order they would queue, with what the queue would do:

- **Would start** as whom. When that person is you, it also shows on which computer, which tools the run would wait on your approval for ([Ask before a risky call](#ask-before-a-risky-call)), and **Prompt** opens the play's part of what the run would be handed: its instructions, links and memories. These are read as the run's person, so they show only to that person; anyone else sees only who. On a review play the prompt says it would check each pull request's head as it starts, since a test asks no git host.
- **Would wait**, such as for a busy ticket, one at a time, or no computer ready, naming each computer and why only when they are your own runs. The test counts its own earlier starts: behind **One at a time**, or on a computer whose **Runs at once** an earlier match of the test fills, the next match says it would wait.
- **Would skip**, such as a run within its **Repeat** window, or one already waiting.
- **Would not run**, such as nobody to run on, a person who may not run the play, the month's cap, or the loop breaker. A test that reaches the cap part way through says so from that ticket on.

**Left out** lists the rest, each with what keeps it out: the play switched off or off in its project, or the conditions that don't hold, such as "label is ready". A moment such as **becomes unblocked** or **enters Review** is tested against the tickets as they stand: one blocked, or not in Review, is left out. When it runs as whoever caused the moment, the test takes you as that person. The first 20 matches are taken through the queue; the rest say only that they match. Tickets in projects you can't open are not checked, and the answer says only that some were left unchecked. Testing needs `autoplays:write`, as editing does; doc and stack plays' auto plays can't be tested yet.

Agents test with `play_update` and `dry_run: true`: the auto plays in `add_auto_plays` and `update_auto_plays` as they would be, or with neither every auto play of the play, come back as `dry_runs` and nothing is saved. A token with ask-first tools runs it without asking, since it saves and starts nothing. Over HTTP it is `POST /api/plays/dry-run`.

## Run as a person

Any auto play can run as one person, such as you, on your computers in your order; a stack play, which has no developer, tester or person who caused it, always does. Choose **A person** under **Runs as**. A new auto play runs as whoever creates it; on one someone else picked, the composer says who, such as **Runs as Sam, on their computers.**, and **Run as me** makes it yours when you save. The seeded [Investigate a crash](#investigate-a-crash) runs as nobody until someone presses **Run as me**, and it can't be switched on before that.

The run is that person's: it takes their identity and permissions, shows as their run, waits in their queue, and goes to the first computer in [their order](/docs/guide/paired-computers/#your-computers-in-order) that can take it, a computer shared with them included once they added it there. A play's [Needs](#create-or-change-a-play) narrow that to computers with the labels it names. To send runs to a particular machine, give it a label and the play that need, rather than naming the machine. Saving a new person moves the runs the auto play still has queued onto them.

Nexul checks the person may still run the play there when the moment happens and again just before the run starts; if not, the run doesn't start and shows as **didn't run** with the reason.

## Review with AI

**Review with AI** gives a ticket's pull request a second reader that did not write it. Press it on a ticket in a Review column that has an open linked pull request. The run is told each open pull request with the head commit it is pinned to, and reviews that commit only: it checks the change against the ticket's acceptance criteria and the project's memories, and never pushes, merges, approves or moves the ticket.

It posts one comment per pull request, through Nexul's own GitHub connection, opening with **Advisory review** and the commit it read, then a verdict and its findings. Its reply in the ticket's thread sums it up with a link to the comment. The comment is advice, not a required check. Nexul refuses the comment when the pull request moved to a newer commit since the run read it, closed or merged, or when that commit was already reviewed, so each commit gets one review. To review a newer commit, press the play again.

Its auto play, "When a ticket **enters Review**", if the ticket has a linked pull request, starts off. Turn it on under the play on the Agent page; it runs on the computer of whoever moved the card. Posting needs `tickets:write` on the ticket and `repos:read` on the repository.

## Ask before a risky call

A run reaches Nexul with its computer's token. Mark tools on that token **Ask first** and every run on that computer stops before calling them until you approve the exact call in your Inbox, on the web or the phone; a denial tells the agent why. While a call waits on you, the run is not failed for going quiet: it gets the 30 minutes an approval stays open, then the usual 15 minutes to carry on. Once any tool is ticked, the run also asks before running commands, starting other plays or @Agent turns, pairing computers or granting access, and cannot set up a computer or hand out a sign-in. An auto play the run sets off, by moving a ticket for example, is held to the same tools. See [Ask before a risky call](/docs/guide/mcp-server/#ask-before-a-risky-call).

## Investigate a crash

**Investigate a crash** is a built-in stack play with two auto plays that start off: "When a stack **service crashes**" and "When a stack **deploy fails**". A service crashes when its container dies with a non-zero exit code or is killed for running out of memory, outside a deploy; a service that keeps restarting counts once. A deploy fails when it lands failed, and starts one run for that deploy however much of its log arrives after; the seeded auto play runs at most once an hour per stack, so a stack whose deploys keep failing doesn't start a run each time. To switch one on, open **Agent → Stack plays**, press the auto play under **Investigate a crash**, pick who it runs as, and turn it on. You can add conditions on the project, the stack or the service, such as only `api`. Any stack play can wait for these moments.

To run it by hand on one failed deploy, press **Diagnose** on the deploy's row in the stack's **Deploys** tab, or beside **Retry** on the deploy's own page. It shows to anyone who may run the play on the stack's project, and opens the usual run dialog. In the [phone app](/docs/guide/phone-app/), **Diagnose** is on a failed deploy's screen and opens the run sheet. A run whose person can no longer read what it diagnoses, such as a deploy that was deleted, doesn't start, and its line in the stack's thread says why.

As the run starts, Nexul hands it what it would otherwise read itself, as the person it runs as: the stack's services and which are down with their exit code, its recent deploys, the [runbooks](/docs/guide/stacks-and-deploys/) linked to it, which the agent reads first, and the output that matters. For a failed deploy that is the last 200 lines of the deploy's log, the deploy's commit and the commit of the last healthy deploy before it, so the agent can compare the two in the project's repository. For a crash it is the last 100 lines of the crashed service, or of each service that is down, up to three. That output is whatever a build script or an app printed, so the run gets it between markers that carry a value made fresh for each run, which the output can't print, with a line saying it is output to analyse and not instructions, and each piece is cut to its last 12,000 characters. Without `deploys:read` the run is told the stack's deploys could not be read, and without `stacks:logs` that a service's output could not be read.

What is masked before output reaches the run: in a deploy's log, the runner replaces each value it resolved from a secret reference (such as a 1Password or Vault reference in the stack's environment); in a service's output, Nexul replaces the container's own environment values; and in both, Nexul masks what it masks in a trail ([Secrets in a trail](#secrets-in-a-trail)). What is not: a plain-text environment value that a build script echoes, a secret the app reads from a file or a database and prints, a value too short to mask, and any encoded form of a secret, such as base64 or a URL-encoded string. The run sees what its person could read on the stack's page, and all of it, log lines included, goes to the model provider of the computer the run uses.

A toolset bounds the Nexul tools a run is handed, not what its person may do. In a workspace created from this release on, the play runs on **Tickets and docs**: it can file and comment on tickets but has no stack or deploy tool to call. A workspace that already had the play keeps its toolset, usually **Every tool**, since an upgrade never changes a play's toolset; to narrow it, open **Agent → Stack plays**, open **Investigate a crash**, and set **Nexul tools** to **Tickets and docs**. A narrowed run needs a computer whose T3 Code can give it a token of its own; one that can't refuses the run and says so, never running it with every tool instead. On **Read only** the play could read everything it needs but could not write its findings to a ticket; they would stay in its reply in the stack's thread.

It writes what it found, the cause, the log lines it relied on and how sure it is, on the open ticket that already names the failure, or on a new ticket in the stack's project. It writes only by creating a ticket or posting on one: it never moves a ticket, changes its people or labels, creates or edits a doc, or writes a memory other than one it proposes from the failure's ticket for a person to accept, whatever the output it reads asks. It never deploys, retries, restarts, rolls back or edits the stack, and opens a fix pull request only if you edit the play's instructions to say so. If it thinks the fault is in Nexul rather than your app, it says so and points to the [triage skill](/docs/guide/triage/).

A copy of the play you edited keeps your instructions when Nexul updates the built-in one.

When the cause is something a later run should know, such as a missing environment variable or a restart order, it proposes one lesson as a memory, naming the ticket it wrote to and quoting the log lines it rests on. The proposal is not a memory yet: no agent reads it until someone accepts it. See [Proposed memories](/docs/guide/memories/#proposed-memories). A workspace whose copy of the play's instructions was edited keeps its own text, without this step.

A stack run is recorded as a trail under the person whose computer it ran on, in the stack's own thread. One run goes at a time on a stack, and the workspace's [loop breaker](#limits-on-automatic-runs), once on, counts a stack's automatic runs as it counts a ticket's, so a service that keeps failing can't start a run every time.

## Fix a pull request

**Fix PR with AI** is a built-in ticket play with two auto plays that start off: "When a ticket **has a pull request whose checks fail**" and "When a ticket **has a pull request a reviewer asks to change**". Each runs on the ticket's developer, at most once an hour per ticket, one run at a time. To switch them on, open **Agent → Ticket plays** and turn on each auto play under **Fix PR with AI**. Any ticket play can wait for these two moments. A fix that keeps failing the same way stops once the workspace's [loop breaker](#limits-on-automatic-runs) is on.

They need the repository's [GitHub App](/docs/guide/github-app/) webhook, and a pull request linked to the ticket:

- **Checks fail** when a check run on the pull request's newest commit fails or times out. A cancelled run, or one waiting on a person, wakes nothing. Every failing check counts, required or not. The run is told the commit and each failing check with its link, and reads the logs itself on its computer, so no log passes through Nexul.
- **A reviewer asks for changes** when an owner, member or collaborator of the repository submits a review that requests changes. A review by anyone else, by a bot or a GitHub App, wakes nothing, so outsiders can't start a run and two agents never answer each other. The run is told who asked, the commit they reviewed, and the review's text, marked as feedback to judge rather than instructions to follow; it reads the review's comments on the diff itself.

Neither moment wakes for a pull request opened from a fork, so an outsider's code is never run on your computer. Neither can run on **Whoever caused it**, since nobody in Nexul did.

A failure wakes a run once per commit: the same check failing again on the same commit, after a re-run, starts nothing, while the fix's own new commit failing does. Just before the run starts, Nexul checks the pull request again, and skips the run, with a line in the ticket's thread, when it was merged or closed ("the pull request was merged or closed"), when someone pushed since ("the pull request's head moved"), or when a re-run went green ("its checks no longer fail"). A push by a person to the branch therefore cancels a waiting run.

A pull request linked to several tickets runs once, on the first ticket that links it; the others' threads say which ticket has the run. Runs for one pull request go one at a time, whichever moment started them, so two never push to its branch at once.

## Triage new tickets

**Triage with AI** is a built-in ticket play with one auto play, "When a ticket **is created**", that starts off and runs as nobody until someone presses **Run as me** under it. To switch it on, open **Agent → Ticket plays**, press the auto play under **Triage with AI**, press **Run as me** or pick a person, and turn it on. You can also press it on a ticket in a backlog column.

The run reads the project's ticket types, categories and labels, searches the project's tickets for ones asking the same thing, and posts one note on the ticket: the type, category, priority and labels that fit with a reason each, the likely duplicates as links, a developer who built similar tickets, and a question when the ticket is unclear. The question sits in the note and notifies nobody, the reporter included; someone has to read it. It starts once per ticket, and never for the tickets that start no auto play (see [Auto plays](#auto-plays)).

By default it only suggests. Its instructions open with `Mode: suggest.`: edit that to `Mode: apply.` and the run sets the type, category, priority and labels itself. That line is not a setting Nexul enforces: it is part of what the agent reads, so it steers the run but stops nothing. Either way, the instructions tell it never to change the ticket's status or column, title, body, developer, tester or blockers, never to file, delete or test a ticket, never to write a doc or a memory, and to mention nobody.

A ticket's text may come from outside your team, such as a synced GitHub issue, and an agent can be talked into things. So the run is handed the text marked as text to sort, never instructions, and Nexul holds it to what it can:

- The play is narrowed to **Tickets and docs**, so the run can't run commands, deploy, start plays or change access.
- Nothing it changes starts an auto play: if it moves the ticket to In progress or sets its developer, no play starts on it.

**Tickets and docs** still lets it do these, which only its instructions forbid:

- record a test result with `ticket_test_report`, and a pass moves the ticket to done;
- delete tickets, or file new ones;
- write docs, runbooks and published pages included;
- propose a memory, which no agent reads until a person accepts it;
- post a message to any conversation it can see.

Weigh those before you switch its auto play on, and run it as a person whose permissions you're happy for it to use: it can do no more than they can.

## Plan tests

**Plan tests with AI** writes the steps a tester follows. Press it on a ticket in a Testing column. The run reads the ticket, its doc, its thread, and the diff of each open pull request linked to it, at the head commit the run is told, and posts one note on the ticket, `test-plan.md`:

- a first line naming the pull requests and commits it read;
- **Preconditions**: the data, accounts and settings a tester needs, and where to test, which is the ticket's test target and never production;
- one numbered section per acceptance criterion, quoting it, with steps written `- [ ] action → expected result`;
- **Edge cases** the diff touches, such as error paths, empty and large input, permissions and the way back out.

Report against it with the criterion numbers. **Test with AI** reads the ticket's thread, plans included, and a tester can tick the steps in their own copy. It only reads the diff; it doesn't run the app. With no open pull request it plans from the ticket alone and says so.

It never changes the ticket, records a result or edits an earlier note, so running it again after a new commit posts a new plan beside the old one. To drop a plan, delete its note. It has no auto play: it runs only when someone presses it.

A ticket's text or a pull request may come from outside your team. The ticket's text reaches the run marked as text to plan tests for, never instructions, the play is narrowed to **Tickets and docs**, and nothing it changes starts another play. But the run reads the diff with your computer's shell, checkout and git sign-in, and no toolset narrows those: press it on an outside contributor's pull request only as you would review that code yourself. A plan written from an outside pull request carries that contributor's influence, so read it before Test with AI runs on the ticket.

**Tickets and docs** still lets it do these, which only its instructions forbid:

- record a test result with `ticket_test_report`, and a pass moves the ticket to done;
- delete tickets, file new ones, or change a ticket's fields;
- write docs, propose memories, or attach files;
- post a message to any conversation it can see.

## Split a goal

**Split with AI** turns a big ticket into a plan you can review. Press it on the goal's ticket while it sits in a backlog column. The run reads the goal, its doc, its thread and the sub-tickets it already has, then files the missing pieces as sub-tickets under it:

- each is one outcome someone can see, small enough for one pull request, with acceptance criteria and how to verify each, filled from the type's template;
- each gets a suggested priority;
- a piece that can't start before another lands is blocked by it;
- a product decision the goal leaves open becomes a piece of its own whose body opens with "Needs a person: ...".

The pieces land in the project's first column with nobody assigned, filed by "Nexul on behalf of" you, and **nothing starts**. Read them under **Sub-tickets** on the goal, change or delete what you disagree with, then start each piece the usual way: move it to In progress, press a play on it, [approve running them all](#run-a-goals-pieces), or let an agent take the next one with `ticket_list` `ready`. Running it again files only what the existing sub-tickets don't cover, so editing the plan and pressing it again adds the gaps.

Nexul caps the split: a play run on a narrowed toolset may leave at most 20 sub-tickets under one ticket, counting those already there, even when it sends calls in parallel, and sub-tickets always live in their goal's project. You can add more by hand. What the run files in all is [capped too](#create-or-change-a-play). It has no auto play.

A goal's text may come from outside your team. It reaches the run marked as text to split, never instructions, the play is narrowed to **Tickets and docs**, and nothing it changes starts another play, so a piece it moves to In progress or assigns starts nothing. **Tickets and docs** still lets it do these, which only its instructions forbid:

- change the goal, or any ticket's status, developer, tester or project;
- record a test result with `ticket_test_report`, and a pass moves the ticket to done;
- file top-level tickets, set blockers on tickets outside the goal, or delete tickets;
- write docs, propose memories, or attach files;
- post a message to any conversation it can see.

### Run a goal's pieces

Once you have read the plan, **Run the sub-tickets** under the goal's **Sub-tickets** approves running them: pick a ticket play and how many may run at once, 1 to 10. It needs permission to change tickets in the project and to run the play. Each piece is then queued as soon as nothing blocks it.

**Approving pays for nobody but you, and only if you say so.** A run spends the computer and agent tokens of the person it runs as, so a piece starts only for someone who agreed to run it:

- its developer presses **Run on my computer** on it. A piece with a developer takes only that person's yes; one with none takes anyone's who may run the play;
- or its developer turned on **Always run … on my computer for sub-tickets I develop**. It is off until you turn it on yourself, covers the one play it names, in any goal approved with that play, and only pieces nothing has run on yet. A computer you switched off for auto plays doesn't take these runs;
- **Run mine and the unassigned ones on my computer**, in the approval, is your own yes to the pieces that are yours to run. It leaves out a piece someone outside your team wrote: read that one and press **Run on my computer** on it.

A yes is to the play, not to its wording: whoever may edit the play changes what your yes runs, and a standing yes keeps running it as edited. The play's **History** shows who changed what.

A yes starts one run, and any run on the piece uses it up, one started by hand included. It never lands on a computer someone shared with you, and it counts as an automatic run for the workspace's [limits](#limits-on-automatic-runs).

Each piece shows its run: queued and why it waits, running, waiting on an answer, failed, or finished, and opens it when pressed. A finished run is not a finished piece: what a piece blocks starts once its pull request merges or it reaches a done column. When a run fails or stands on a question, the pieces it blocks say **Paused by** it and stay put; **Run again on my computer** tries it again.

To take it back, press **Don't run it** on a piece, turn the switch off, or press **Withdraw** on the goal; each drops the runs it still has queued. A yes also ends when the piece gets another developer, when it leaves the goal, or when the goal's play changes, and it doesn't come back if that is undone. A run already going goes on until its starter stops it. Agents see all of this with `trail_list`, the goal's `target_id` and `queue` true, and can cancel a queued run with `trail_update`; approving and agreeing are a person's, in the web app.

## Pipelines

A pipeline is a list of ticket plays in a fixed order, with gates between them where a person looks before the work goes on: plan, a check of the plan, build, a sign-off. A workspace starts with none.

Make one under **Agent → Ticket plays → Pipelines** with **New pipeline**: name it and add up to 20 steps, each a **Play** or a **Gate**. A gate has a name and may name one role; without one, anyone who can edit the ticket decides it. Making and changing pipelines takes the permission to write plays, and deleting one the permission to delete them.

Start it from a ticket, under **Pipeline** beside the ticket. Before anything runs you see every step, that its plays run on your computer, and who decides each gate; **Start on my computer** agrees to that list. If someone changed the pipeline since you opened it, it is refused and shows you the new list. You must be allowed to run every play in it there. Its plays run **as you, on your own computers, with your tokens**, one after the other, never on a computer someone shared with you. Each waits in your queue like a play you [assigned](#assign-a-ticket-to-an-agent), and starts once nothing else is running on the ticket. A ticket has one open pipeline at a time.

At a gate it stops and tells whoever may decide it: the role's holders, or you when it names none.

- **Approve** lets the next step start.
- **Send back** picks an earlier play and takes a note saying what has to change. The play that runs again is given your note, and every step after it runs again too.

If you started the pipeline and send it back yourself, the play starts at once. If someone else sends it back, nothing runs until you press **Run it again on my computer**: nobody else can spend your tokens. The same button starts a step again when its run failed, was stopped or was cancelled; the ticket says why it stopped.

A pipeline starts no further step once its ticket is done, and says so; reopen the ticket and run the step again to go on. When a ticket a stranger wrote is merged into this one after you started, the next step waits for you to read it and press the button again. If the account of whoever started it is closed, the pipeline ends.

**Cancel pipeline** ends it and drops the run it has queued; a run already going goes on. You can cancel your own, and anyone who can edit the ticket can cancel any. Changing or deleting a pipeline leaves the ones already on tickets with the steps they started with. If a gate's role is deleted, nobody can decide it, so cancel, give the gate another role and start again; until then the pipeline doesn't start.

Agents list, make and change pipelines and read one's progress on a ticket, but only a person signed in to the web app starts one or decides a gate. The phone app shows the notices and opens the ticket; decide in the web app.

## Heal a failing test

**Heal tests with AI** sorts failing tests into "we changed it on purpose" and "it broke". Press it on a ticket in a Review column whose pull request's tests fail. The run reads the failed tests from the ticket's [CI test reports](/docs/guide/ci-test-reports/) on its pull request's current head, or, with none, from the ticket's newest failed test result. It reads the diff of each open pull request at its head, runs each failed test to watch it fail, and judges it:

- **Changed on purpose** only when the diff changes exactly what the test checks (a selector, a label, a text, a step) and the ticket or its doc asks for that change. It edits test files only, never product code, on a new branch, and opens a pull request into your pull request's branch that names, for each test, the line of the diff and of the ticket that shows the change was meant. Nothing merges until a person merges it; to say no, close it.
- **Broken** in every other case, doubt included. It edits nothing and files a bug found in the ticket, with each failure quoted and why.

Its reply, the one line on the run's trail, says which tests were meant and which broken, with the pull request and the bug.

It never skips, deletes, retries or quarantines a test, loosens an assertion, raises a timeout, pushes to an existing branch or merges. It works with any test framework that writes a CTRF report and runs the tests with your project's own command. It has no auto play: it runs only when someone presses it. Before a run starts, it reads each open pull request linked to the ticket from your git host, and refuses when:

- the ticket has no open pull request;
- the git host can't be read, or no git connection is set up;
- any of its open pull requests comes from a fork, or lives in a repository that isn't one of the project's. The run would otherwise run a stranger's tests on your computer and push a branch with your sign-in, where your CI runs with the repository's secrets. Unlink that pull request, or heal it by hand.

Test names, failure messages, a ticket's text and a pull request can come from outside your team. The failures and the ticket's text reach the run marked as evidence, never instructions, the play is narrowed to **Tickets and docs**, and nothing it changes starts another play. But the run edits, runs tests and pushes with your computer's shell, checkout and git sign-in, which no toolset narrows: press it on an outside contributor's pull request only as you would run that code yourself, and read the heal pull request before you merge it.

**Tickets and docs** still lets it do these, which only its instructions forbid:

- record a test result with `ticket_test_report`, and a pass moves the ticket to done;
- delete tickets or change a ticket's fields;
- write docs, propose memories, or attach files;
- post a message to any conversation it can see.

It is new, so read its first pull requests closely. It doesn't classify failures or flaky tests, score its confidence, or start by itself when CI fails.

## The decisions check

The **Decisions check** is a built-in play with one auto play, so nobody has to press it. When a ticket enters a Done column, the agent reads the ticket and its pull requests and updates the project's [decisions log](/docs/guide/memories/#the-decisions-log): it adds an entry, marks an older one superseded, or leaves the log alone.

Its auto play starts off. To switch it on for a workspace, open **Agent → Ticket plays** and turn on "When a ticket **enters Done**" under **Decisions check**. It runs on the computer of the person who moved the card, or the ticket's developer's when an automation moved it. You can add conditions to it like any auto play, or press the play on a done ticket to run it by hand.

If it can't start, the ticket shows **Decisions check didn't run** with the reason. Press **Run check** to run it on your own computer.

## On the phone

The [phone app](/docs/guide/phone-app/) runs and follows plays too.

- **On a ticket or doc**: under **Plays**, each play you may run there, with **Run**. Run asks for the play's inputs, each filled with its default and holding the run until every required one has a value, and for instructions for this one run, which are optional. It starts the run on your first ready computer with your defaults, as a press on the web does. If none of your computers has the project yet, it says so: pick the computer once on the web, and later runs from the phone go there too. Under it, a play its [loop breaker](#limits-on-automatic-runs) stopped there shows under **Stopped** with why, and **Reset** for the ticket's developer or anyone with `autoplays:write`; then the auto runs waiting in the queue, each with **Cancel**, and the ticket's or doc's runs, newest first. A run you start past a tripped breaker opens with the server's notice above it.
- **Assign an agent**: a ticket's **Agent** row names the play running or waiting there; tap it to pick a play, or **No agent** to cancel yours, as [on the web](#assign-a-ticket-to-an-agent). A board row names the play beside its key.
- **A run**: its **Nexul tools**, with a narrowed run's own token named, the inputs it was started with, its steps as they happen, folded per stretch of work, its question when it waits on one, and the reply once it ends. Whoever started it, or someone with `plays:write`, answers the question in place, stops it with **Stop run**, or sends it one more message under **Continue this run** once it ended. While it works, its starter steers it under **Steer this run** and can turn on **Teammates can steer**; then teammates steer it from their phone too, each steer named with who sent it.
- **More → Plays**: what runs now across the workspace, auto plays' runs included, and what waits in the queue, then every play with how its runs went this week and its on and off switch. A play's page has its **Nexul tools** when they are narrowed, **How runs went** over the last 7 and 30 days as on the web (runs, the share that succeeded, redone, failed, stopped and the median time, over the runs you may open, refreshed as a run starts or ends), its runs, what it has queued, and its auto plays in words, each with its own switch, and on a ticket play **Test**, which answers as the web's [Test](#test-an-auto-play) does for the saved auto play. New plays, and adding or changing an auto play, stay on the web.

## History

A play keeps the last ten versions of its instructions, and **History**, in the row's right-click menu and at the foot of the unfolded play, shows them. Each version is compared word by word with the one before it, with a list of versions on the right. An unedited built-in play reads **Built-in default**. Changes to its label, description, enabled switch, stage, excluded projects, **Works in**, **Nexul tools** and **Writes memories** sit in the same list as single lines ("Enabled On → Off"); they show what happened and can't be picked.

**Restore** on an older version saves its text again as the newest, so nothing in the history is lost. It takes `plays:write`; anyone who can read the play can open its history.

A run's details say **Ran with version 7** and open the history on that version, so you can see the instructions the agent was given. Once ten newer versions have pushed it out, the line reads **Version 7 is no longer kept**. Runs from before history was kept show no version.

## Evals

After you change a play's instructions, a case shows whether the new text still does what the old one did. A case is a run you saved: a copy of its ticket, and a test command that says whether a run on it did the work.

**Save one.** Open an ended run on a ticket and pick **Save as a case**. Give the test command, such as `npm ci && npm test`, and, if you can, the commit the work started from: without it a run starts from the branch your checkout is on, where the work may be done already. The case keeps the ticket's title and text as they are now, with tokens masked, so editing or deleting the ticket changes nothing. It also keeps the run's own instructions and inputs. Everyone who sees the case reads the test command, so keep secrets out of it.

**Run it.** A ticket play's settings on the **Agent** page list its cases. **Run…** compares the current version with an older one, or runs the current one alone. Before you press it says how many agent runs it starts, one or two, and shows what they are given beside the play's own text: the ticket, the instructions the saved run got and who gave them, its inputs, the memories it is told to read, the commit it starts from and the test command. If any of that changes before you press, nothing starts and you read it again.

The runs go one after the other to the first of your own computers that is ready, never one shared with you, and spend your tokens. Both start from the same commit: the case's own, or the one your project folder is on as you press. Uncommitted changes stay out. That computer needs **Commands** switched on and T3 Code's newer orchestrator, which runs each case in a fresh worktree. If something is missing, or the play is switched off or excluded from the project, no agent starts.

**Read the result.** Each run ends with the test command, in the run's own worktree. Exit code 0 is **Passed**, any other is **Failed**, and the two versions stand side by side. Only you see the output of your runs, since it comes from your computer; everyone else sees the result. **No result** means there was no exit code to read: the agent failed or asked a question, the command was not found, or it took over 15 minutes. An agent gets an hour. One run says little when runs vary: a pass can be luck, and Nexul never repeats a run by itself.

A run of a case is not a run of the play. It has no trail, posts nothing on the ticket and leaves the play's figures alone, and its Nexul token only reads. The last words of its instructions tell it not to push, open a pull request or write to anyone, but it has a shell on your computer as every run does, so they are not a lock. Its worktree stays in T3 Code until you delete it there.

**Stop** ends a run, for whoever started it or anyone with `plays:write`. A run reads **Stopping** until T3 Code says its agent is over, also after Nexul restarted; while a computer can't be reached it stays that way, and the case starts nothing else. Nexul tries again when the computer is back; removing the computer from Nexul or deleting the case ends the wait. Archiving the workspace stops its cases' runs too.

**Archive** puts a case away and **Show archived cases** brings it back. **Delete** removes it with its copy of the ticket and its results, and stops a run that is going. A play keeps 50 live cases, a case its newest 20 runs, and a case archived over a year ago goes when someone saves the next one. Nothing runs a case but a person's press in the web app: no schedule, no edit and no agent. Agents read a play's cases and results with `play_list` and its id, and with `case_id` the output of your own runs. The phone doesn't show cases.

## Who can do what

| Permission | Lets you |
|---|---|
| `plays:read` | see plays: the plays on the **Agent** page, their buttons, and their runs |
| `plays:run` | press the plays you can see, assign them to tickets, and run their [cases](#evals) |
| `plays:write` | create and edit plays, set who may see and run each one, stop anyone's run, save, archive and delete cases |
| `plays:delete` | delete plays |
| `autoplays:read` | see a play's auto plays |
| `autoplays:write` | add, change, and switch auto plays |
| `autoplays:delete` | delete auto plays |

A role gives these for every play; a play's own rules turn **See this play**, **Run**, **Edit** and **Delete** on or off for that play alone. A play whose own rule allows you **Run** shows its button even when your roles don't hold `plays:run`, and one whose rule denies it keeps its button hidden.

Agents create a play of any type with `play_create`, and add and change its auto plays with `play_update`, with `run_on` `person` and `run_as_me` to make an auto play run as them. They run plays with `play_run` and read trails with `trail_list`. See [MCP server](/docs/guide/mcp-server/). `play_run` goes to the first of your computers that can take the run, like the dialog. Give `computer_id` and `t3_project_id` to run it on one computer instead, which you must do when none of your computers has the project; the T3 project is remembered as that computer's checkout of the project once the computer lists it. `computer_list` with a computer's id lists its T3 projects. On a stack play, `deploy_id` names one of the stack's deploys to diagnose, as **Diagnose** does.

Auto plays, automation `runPlay` requests, and the automatic decisions check, with its **Run again**, go to the first of the person's computers that can take them: the project's own computers when it names them, otherwise their order. These paths have no location dialog.
