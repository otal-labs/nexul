---
title: Write and test plays
description: Create a play or change a built-in one, ask for inputs, limit its tools, go back to an older version, and check a change on a saved case.
sidebar:
  order: 10
---

A [play](/docs/guide/plays/) is a label, a set of instructions and a few settings. This page is for changing them: the text the agent gets, what a run asks for, what it may touch in Nexul, and whether a new version still works.

## Create or change a play

Open **Agent** in the sidebar. It has one tab per type: **Ticket plays**, **Doc plays**, **Stack plays** and **Interview plays**. Each play is a row with how many runs it made in the last 7 days, when the last one started, and a switch that turns it on or off as soon as you flip it.

- **New ticket play**, **New doc play** and so on at the top make one of the tab's type.
- Press a row and its settings unfold under it, with **Save** and **Cancel** at the foot.
- Right-click a row for **Edit**, **Clone**, **History**, **Permissions…** and **Delete**. **Clone** opens a new play filled in from it. On a built-in play it copies the instructions onto a [template](/docs/guide/memories/#templates) instead.

Changing plays takes `plays:write`; see [who can do what](#who-can-do-what).

A play has:

- **Name**, the button text (**Label** when you make one). It is unique in the workspace, ignoring case. An [automation](/docs/guide/automations/#start-a-play) calls a play by it, so renaming one asks first and lists the automations that would fail; **Rename anyway** saves it.
- **Type**: ticket, doc, interview or stack. It can't change later.
- **Button shows in**, the one board stage a ticket play shows in.
- **Description**, shown as the button's tooltip.
- **Instructions**, what the agent should do on every run.
- **Inputs**, the [values a run asks for](#inputs).
- **Works in**, the repository its runs use: **App repository**, or **Tests repository** for a project that keeps its tests in a separate one. A project without one runs it in the app's. A run an automation starts from a git event works in that event's repository instead.
- **Nexul tools**, [what its runs may do in Nexul](#nexul-tools).
- **MCP servers**, [the tools outside Nexul its runs may use](/docs/guide/outside-mcp-servers/).
- **Projects**, the ones its button shows in.
- **Model**, the [model its runs use](#model). **Same as the project** leaves it to each person's settings.
- **Needs**, the [labels](/docs/guide/paired-computers/#your-computers-in-order) a computer must have to take its runs, such as `gpu` or `windows-vm`. A computer missing one is passed over with "laptop doesn't have gpu". With none, any computer can take it.

A built-in play says whether its instructions match the instance's template, with **Reset to instance template** when they don't.

## Inputs

A play can ask for values each time it runs, such as a branch, an environment or a count. Under **Inputs**, give each a name (lower-case letters, digits and `_`), a type (**Text**, **Number**, **Choice** with its options, or **Yes or no**), an optional default, and whether it is required. Refer to it by name in the instructions, such as "deploy the `branch` input to `env`".

The run dialog shows a field per input, and the agent gets the values as a list under "Inputs for this run". A value that doesn't fit, such as a word for a number, is refused before anything starts. A choice takes up to 20 options of up to 100 characters each. The trail keeps the values as ordinary text, so don't use inputs for keys or passwords.

A run nobody presses, from an auto play, an assignment or an automation, takes each input's default. So while one of the play's auto plays is on, a required input needs a default: the play can't be saved without it, and an auto play can't be switched on until it has one. A run that still finds none fails with the reason on its trail.

Agents see each play's `inputs` in `play_list` and pass values as `inputs` to `play_run`, such as `{"branch": "main", "dry": true}`; the same checks apply.

## Model

A play can have its own model and options such as effort, so a review runs on one model while building a ticket in the same project keeps another. Pick it under **Model**, from the models your own computers offer.

It wins over the [project's model and your defaults](/docs/guide/running-plays/#which-model-it-uses), and holds for everyone who runs the play, on their own computers and their own usage. Someone who wants another picks it in the run dialog. A computer that doesn't offer the model is passed over, so pick one your team's computers have. **Same as the project** clears it.

## Nexul tools

**Nexul tools** picks which of Nexul's MCP tools a play's runs get:

- **Every tool**.
- **Read only**: anything it can read, and no changes in Nexul.
- **Tickets and docs**: changes to tickets, docs and messages, memory proposals, pull request reviews, and reads of projects, pull requests and the run's own account. **Writes memories** decides whether its runs may also create, change and delete [memories](/docs/guide/memories/#proposed-memories), or only propose them for a person to accept. It is off for a new play. Of the built-in plays, Interview, Draft interview, Audit and Decisions check have it on.

A play on either of the last two is **narrowed**. Its runs reach Nexul on a token of their own that allows only those tools, works nowhere else, and is revoked when the run ends or Nexul restarts. Your own permissions still apply on top. A narrowed run also:

- can't hand out a credential, such as a bot's webhook URL, and starts no turn with an `@Agent` it posts;
- files at most 50 tickets in all, sub-tickets included and deleted ones still counted;
- starts no [auto play](/docs/guide/auto-plays/) with anything it changes. A ticket it files, moves or assigns shows a **didn't run** line instead, so it never hands its work to a play with more tools. An [automation](/docs/guide/automations/) listening for the change still runs;
- needs a computer whose T3 Code has its newer orchestrator and a Claude or Codex provider. An older one refuses the run with that reason.

**This limits Nexul's tools only.** The run's shell, files and git work as before. The computer's own Nexul token, which serves every tool, sits in plain text in its provider's config (`~/.claude.json`, `~/.codex/config.toml`), where an agent with a shell on that computer can read it. So narrowing keeps an ordinary run to its job; it is not a lock against a run determined to get around it.

A run keeps what its play said when it started.

## History

A play keeps the last ten versions of its instructions. **History**, in the row's right-click menu and at the foot of the unfolded play, lists them, each compared word by word with the one before it. **Restore** on an older version saves its text again as the newest. It takes `plays:write`; anyone who can read the play can open its history.

Changes to its other settings sit in the same list as single lines, such as "Enabled On → Off". They show what happened and can't be restored.

A run's details say **Ran with version 7** and open the history on that version. Once ten newer versions have pushed it out, the line reads **Version 7 is no longer kept**.

## See how its runs went

Open a play's row on the **Agent** page. Its **Runs** section has one line for the last 7 days and one for the last 30: the runs, the share that succeeded, how many were redone, failed or stopped, and the median time from start to end, waits for an answer included. Where agents counted their tokens, it adds the total, the number of runs it is of, and the median per run.

- A run **succeeded** when it ended done and the play didn't run on the same target again within a day. One that did is **redone**. Runs an auto play started on a schedule or on a doc change don't count as doing it again.
- A run that ended done in the last day is in neither yet.
- Only runs you can open are counted, and a run that never reached a computer isn't. The number in the play's row, **Runs · 7d**, counts every run that started; when the two differ, a line under the figures says how many reached no computer.
- Tokens are input and output together up to each run's last reply, cached input included. Only runs with a [complete count](/docs/guide/running-plays/#follow-a-run) are in them.

These figures can't say whether the work was right; a ticket's **Evidence** says that. Agents read the same figures as `run_stats` from `play_list` with a play's id.

## Evals

After you change a play's instructions, a case shows whether the new text still does what the old one did. A **case** is a run you saved: a copy of its ticket, and a test command that says whether a run on it did the work.

### Save a case

Open an ended run on a ticket and pick **Save as a case**. It takes `plays:write`.

- Give the test command, such as `npm ci && npm test`. Everyone who sees the case reads it, and Nexul refuses one that holds a secret it recognises: read secrets from the computer's environment.
- Give the commit the work started from if you can. Without it a run starts from the branch your checkout is on, where the work may be done already.

The case keeps the ticket's title and text as they are now, with tokens masked, and the run's own instructions and inputs. Editing or deleting the ticket changes nothing in it.

### Run a case

A ticket play's settings on the **Agent** page list its cases. **Run…** compares the current version with an older one, or runs the current one alone. It takes `plays:run`.

Before you press, it says how many agent runs it starts, one or two, and shows everything they are given: the ticket, the instructions the saved run got and who gave them, its inputs, its memories, the starting commit and the test command. If any of that changes before you press, nothing starts and you read it again.

The runs go one after the other to the first of your own computers that is ready, never one shared with you, and spend your tokens. That computer needs its [**Terminal**](/docs/guide/paired-computers/#commands-on-the-computer) switch on and T3 Code's newer orchestrator, which runs each case in a fresh worktree. Both runs start from the same commit, without your uncommitted changes. If something is missing, or the play is switched off or excluded from the project, no agent starts.

### Read the result

Each run ends with the test command, in the run's own worktree. Exit code 0 is **Passed** and any other is **Failed**, with the two versions side by side. **No result** means there was no exit code to read: the agent failed, asked a question or took over an hour, the command was not found, or it took over 15 minutes. Only you see the output of your runs; everyone else sees the result.

One run says little when runs vary: a pass can be luck, and Nexul never repeats a run by itself.

A run of a case is not a run of the play. It has no trail, posts nothing on the ticket and leaves the play's figures alone, and its Nexul token only reads. It is told not to push, open a pull request or write to anyone, but it has a shell on your computer as every run does, so that is not a lock. Its worktree stays in T3 Code until you delete it there.

### Stop, archive or delete

- **Stop** ends a run, for whoever started it or anyone with `plays:write`. It reads **Stopping** until T3 Code says its agent is over. While the computer can't be reached the case starts nothing else; removing the computer from Nexul or deleting the case ends the wait.
- **Archive** puts a case away and **Show archived cases** brings it back.
- **Delete** removes it with its copy of the ticket and its results, and stops a run that is going.

A play keeps 50 live cases, and a case its newest 20 runs. A case archived over a year ago goes when someone saves the next one. Archiving the workspace stops its cases' runs.

Only a person saves or runs a case, in the web app: no schedule, no edit, no agent, and not the phone. Agents read a play's cases and results with `play_list` and its id, and with `case_id` the output of your own runs.

## Who can do what

| Permission | Lets you |
|---|---|
| `plays:read` | see plays: the plays on the **Agent** page, their buttons, and their runs. A run on a ticket also takes `tickets:read` in the ticket's project, unless it is your own |
| `plays:run` | press the plays you can see, assign them to tickets, and run their [cases](#evals) |
| `plays:write` | create and edit plays, set who may see and run each one, stop anyone's run, save, archive and delete cases |
| `plays:delete` | delete plays |
| `plays:rules` | change the [rules for agents](/docs/guide/rules-for-agents/); an Owner's until a role is given it |
| `autoplays:read` | see a play's auto plays |
| `autoplays:write` | add, change, and switch auto plays |
| `autoplays:delete` | delete auto plays |

A role gives these for every play. To change them for one play, right-click its row, pick **Permissions…**, and set **See this play**, **Run**, **Edit** or **Delete** to **Allow** or **Deny** for a role or a person; see [Permissions on a project, a folder, a doc or a play](/docs/guide/people-and-access/#permissions-on-a-project-a-folder-a-doc-or-a-play). A play whose own rule allows you **Run** shows its button even when your roles don't.

Running a play needs seeing it. A play someone can't see is gone for them: from the **Agent** page, the buttons and menus, its auto plays and queued runs, and their agent's `play_list`, and its auto plays never run on them. Runs it already made stay readable to whoever started them.

## From an agent

Agents create a play of any type with `play_create`, and change it and its auto plays with `play_update`. A save an agent makes shows in the play's history with the agent.
