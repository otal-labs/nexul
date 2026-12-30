---
title: Memories
description: Write down what agents should know about a project, and choose which notes every agent turn reads first.
sidebar:
  order: 11
---

A memory is a note for agents, not for people: a coding rule, a library choice, how to run the tests. Requirements, scope, and acceptance criteria go in a doc. Guidance meant to steer the build goes in a memory, even when it's a long report.

Open **Memories** under the project in the sidebar. Every memory belongs to one project and reaches only that project's agent turns. A rule meant for several projects is cloned into each.

## Write a memory

1. Press **New memory** and pick the **Project**.
2. Give it a **Title** and a one-line **When to use**, such as "writing React code". Agents decide whether to read a memory from this line, so make it specific.
3. Switch on **Always included** if every agent turn in the project should read it.
4. Write the body and save.

To edit one, open it, change the title, **When to use** line, or body, and press **Save** at the top right. A memory isn't edited live like a doc: every save that changes the title, **When to use** line, body or **Always included** adds a version under **Versions**, beside the body on a wide window and under it on a narrow one.

If someone else saves the memory while you have unsaved changes, a notice above the body names them, the version they saved and when, and the version your edits started from. **Load theirs** drops your changes and shows their version; **Save mine** saves yours over the version the notice names. If someone saves yet again before yours lands, Save mine is refused too and the notice moves to the newest version. **Save** at the top stays careful: it is refused while a newer version exists, so nothing is overwritten by accident. With no unsaved changes, the page just shows the newer version. Agents and scripts get the same check with `expected_version` on `memory_update` and `PUT /api/memories/{id}`: when the memory has moved past that version, the save is refused with a conflict and changes nothing.

The line under an open memory's title holds its two settings, which save as soon as you change them: its folder (**Main** or **Footer**, see below) and **Always included**. The same switch sits on each row of the list.

### History

A memory keeps its last 10 versions, and a save that changes nothing adds none. Pick a version under **Versions** to open the same **History** dialog a doc has: the text as it read next to the list of versions, each compared word by word with the one before it, with **Restore** naming the picked version's time. Restoring saves that version again as the newest, so nothing in the list is rewritten. It needs `memories:write`, and anyone who can read the memory can open the dialog.

## Review memory changes

By default, every save goes to agents at once, whoever makes it: an agent saves what it learned and the next run reads it. A project can require a person to look first. At the top of the project's **Memories** list, someone holding `memories:publish` sees **Review memory changes**, off until they turn it on. Only an Owner holds that permission until a role is given it, and the switch only flips in the web app, signed in as yourself.

With review on, a memory has two copies: the one you save, and the published one agents read. The line under a memory's title says which copy agents read:

- **Published**: agents read what you see.
- **Unpublished changes · agents read version N**: someone saved since it was published; agents keep reading version N until it is published again.
- **Draft · agents don't read it yet**: it was never published, so no agent turn names it and `memory_list` leaves it out.

Your own save goes out at once when you hold `memories:publish` and save in the web app. Any other save waits as a draft: an agent's, anything over MCP or a token, and the save of someone who may write memories but not publish them. Accepting a [proposed memory](#proposed-memories) is a publish too: it waits as a draft unless the person accepting may publish. A memory with unpublished changes has an amber dot on its row, and the top of the list counts them.

To publish, open the memory and press **Publish** at the top right. Open **Versions** first to see what changed: each version is compared word by word with the one before it. Publish sends the version you are looking at. If someone saved after you opened it, Publish is refused and the page shows the newer version, so nothing goes out that you didn't see. **Discard** puts the published copy back as the newest version. A draft that was never published has nothing to go back to, so delete it instead. Both need `memories:publish` and the web app, signed in as yourself: no token, agent sign-in or view-as can publish or discard.

On the phone, **Memories**, in the menu, lists the workspace's memories with the same amber dot, and a memory opens with the same line under its title and its text. The phone reads memories only: publishing, discarding and editing stay on the web.

Turning review off publishes nothing by itself. Drafts that are waiting stay drafts, still counted at the top of the list, until someone who may publish publishes or discards each one. Until then a save to that memory stays a draft too; from then on every save goes out at once, as before.

While a draft waits, only its author keeps saving on it. Another agent's save to that memory is refused, whether it sends one field or the whole text, and it reads the published copy meanwhile. In the web app you read and edit the draft itself.

To take back a bad change, restore an older version from **Versions** and publish it. With review on, a restore an agent makes waits as a draft too.

The interview memory and the decisions log are always published as they are saved, with one exception: with review on, a decisions log an agent starts waits as a draft until a person publishes it once.

## How agents find memories

An agent turn never carries a memory's text. It names memories for the agent to read:

- **Required** memories (the switch on each row) are named in every agent turn in the project, after the [interview memory](/docs/guide/interview/), which always comes first.
- A play's run dialog lets you add more for that run.
- The agent finds the rest itself by their **When to use** line.
- A plain chat with no ticket or doc names no memories.

Because only names travel, a long memory never stops a turn.

A run's trail lists the memories it found and read itself under **Read by itself**, apart from the ones it was told to read; one deleted since keeps its name there, without a link. Each memory says when a run last read it, on its row and on its page, or on its page that no run has yet. That is how you tell a **When to use** line that works from one no run ever opens.

Every computer's [setup](/docs/guide/computer-setup/) installs the nexul-memory skill (and nexul-triage, which [files bugs in Nexul itself](/docs/guide/triage/)), which tells agents how to look memories up and when to write or update one. Agents may write memories too; every save keeps its author, and with [review](#review-memory-changes) on, an agent's save waits as a draft until someone publishes it. `memory_get` gives agents the published copy, with `unpublished_changes` set when a draft waits; the draft is the newest of its versions.

## Default memories

Memories are a project's skills, so a new project starts with five, one for each step of the work:

| Memory | What it holds |
|---|---|
| Writing a doc | what a doc proposing a feature says before it is cut into tickets |
| Writing tickets | how to file a ticket someone else could build and prove done |
| Building a ticket | how to build one: read it whole, reproduce a bug, test first, prove it, open the pull request |
| Reviewing a change | how to review a pull request against its ticket and the project's rules, with proof for each finding |
| Finishing a ticket | always included, in Footer: whether to merge, the note to post, and which column the ticket moves to |

From then on they are ordinary memories: edit, delete or replace them like any other, and nothing rewrites them later. A project made before they existed got them only if it had no memories of its own.

What a new project starts with is the instance's to change, under **Memories** in **Settings → Templates** (see below). Each is written as a `SKILL.md`: frontmatter with `name` (the title), `description` (the **When to use** line) and, optionally, `always_included` and `footer`, set to `true` or `false`, then the body in markdown. **New default memory** adds one of the instance's own, which **Delete** removes again; the five that ship reset instead.

## Proposed memories

A lesson learned from a failure can arrive as a proposal instead of a memory. The [Investigate a crash](/docs/guide/built-in-plays/#investigate-a-crash) play proposes one when the cause it found is something a later run should know, and any agent can propose one from a ticket of the project that records a failure. A proposal is inert: no agent turn names it, no search finds it, and it changes nothing until someone accepts it.

Everyone who can write memories in the project gets an inbox item, and the top of the project's **Memories** list says how many wait, with **Review**. Each proposal shows:

- the ticket it came from, with when it was proposed and when it expires;
- the **evidence**, the log lines or errors it rests on, quoted as they were. Evidence stays on the proposal and is never copied into the memory, so text from a log can't become guidance by itself;
- the **Title**, **When to use** and **Lesson** the memory would get, which you can edit first.

**Accept** saves it as an ordinary memory in **Main**, never always included (with review on, a draft unless you hold `memories:publish`); switch that on afterwards if every turn should read it. **Dismiss** drops it. Either needs `memories:write`, and accepting needs the web or phone app, signed in as yourself: an agent can propose, but no token, agent sign-in or view-as can accept. On the phone, the inbox item opens the project's open proposals with **Accept** and **Dismiss**; it accepts the lesson as proposed, and editing it first stays on the web.

The title, **When to use** and lesson can't hold invisible characters (zero-width characters, text-direction controls and the like), which a browser draws as nothing but an agent reads, and a title is at most 120 characters. In the evidence such characters show as `\u{…}`. The lesson and the evidence may come from text someone outside the team wrote, such as a log, an error message or a mailed ticket, so read both before you accept.

A play run held to fewer **Nexul tools** can only propose: it is refused creating, changing and deleting memories until someone turns on **Writes memories** on [its play](/docs/guide/writing-plays/#create-or-change-a-play). An agent with every tool, whose person may write memories, can still write one directly with `memory_create` or `memory_update`.

To keep proposals from piling up, a ticket gets at most one, ever, so a failure that keeps happening or a dismissed lesson isn't proposed again; a project holds at most five open proposals at a time; and a proposal nobody decides expires after 14 days. Agents propose with `memory_create` and its `proposed_from_ticket` and `evidence` fields.

## Main and Footer

The list has two folders. **Main** holds everyday memories. **Footer** holds memories that conclude a play run: the agent reads them once the work is done, for example to decide which column the ticket belongs in now. Move a memory between them with the folder under its title, or **Move to** in its right-click menu. A play's run dialog lists footer memories in their own section.

## Clone or delete

**Clone** in the right-click menu, or **Clone to…** in an open memory's `…` menu, copies it into another project in any workspace you belong to. The copy is independent from then on. **Delete**, in the same menus, removes it and its versions for good: there is no trash for memories. Only a person does it, in the web app, signed in as themselves and holding `memories:delete`. An agent, a token or viewing as someone is refused, so an agent corrects a memory with `memory_update` or asks you to delete it.

## The decisions log

A project can have a decisions log: a memory listing only the tickets that changed how the project works, such as a new pattern, a dropped library, or a reversed decision. Each entry is at most three lines: the date and the decision, `Why:` in one line, and a link to the ticket. When a later decision reverses an entry, the old one is marked `(superseded by <ticket>)`.

The [decisions check](/docs/guide/built-in-plays/#the-decisions-check) writes it as tickets reach Done. You can edit it like any memory. It is never always included, so its row and its page show a lock instead of the switch; agents look it up when they need the why. The interview memory shows the same lock, because it is always included.

## Templates

Some text starts each workspace or project off: the interview questions, how a ticket mention chip looks, each built-in play's instructions, each default ticket type's body template, and each default memory. Each has an instance version every new workspace and project starts from. Two more, the Intro and Footer that open and close every agent prompt, live only at the instance.

Edit the instance's in **Settings → Templates**, under Instance settings, with `templates:write`. Each opens in its editor with **Save**, **Reset to default**, and **Clone to…**.

| Template | Where a workspace or project edits it | Follows instance changes? |
|---|---|---|
| Interview | **Configuration → Interview template** | yes, until edited |
| Mention chip | **Configuration → Mention chips** | yes, until edited |
| Play instructions | each built-in play on the **Agent** page | no, copied when the workspace is made |
| Ticket body | a ticket type in project settings | no, copied when the project is made |
| Default memories | the project's **Memories** | no, copied when the project is made |

A mention chip's format is built from the fields `{ticket.Project}`, `{ticket.Ticket}`, `{ticket.Status}`, `{ticket.Type}`, `{ticket.Developer}` and `{ticket.Due}`, added with the **+** buttons under it. Fields with only a space between them show with a `·` between, as in `ATL-12 · Fix login redirect loop · In progress`, and a field with no value is left out with its dot; any other text you type between fields shows as typed.

A copied template shows whether it matches or differs from the instance's, with **Reset to instance template** when it differs. **Clone to…** copies a template over another of the same kind, at the instance, a workspace, or a project, and asks before overwriting one with its own text. A built-in play lands on that workspace's copy of it under whatever name it has there, so cloning **Fix with AI** into a workspace that renamed it to **Implement with AI** replaces the instructions of **Implement with AI**.

## Permissions

`memories:read`, `memories:write`, `memories:delete`, `memories:clone`, and `memories:publish`, each checked on the memory's project. Only an Owner holds `memories:publish` (publish, discard, and the review switch) until a role is given it. Cloning also needs `memories:write` on the project it lands in. Proposing, seeing, accepting and dismissing a proposed memory need `memories:write`. Agents use the same permissions through `memory_list`, `memory_get`, `memory_create` and `memory_update`; `memory_delete` tells them that only a person deletes one.
