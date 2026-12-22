---
title: Releases
description: Group the tickets that ship together, mark the release shipped, and list what is in it or draft its notes into a doc.
sidebar:
  order: 10
---

A release is a named group of tickets that ship together, such as `2.4`. It belongs to a project and has an optional day and a state: **Planned** until someone marks it **Shipped**. Open **Releases** under the project in the sidebar.

## Make one

**+** in the Releases list adds a release with a name and, if you know it, a day. Pick it to open it. The **⋯** menu edits the name and day, and **Archive** takes it out of the list; the archive button in the list's header shows archived releases, and **Restore** brings one back. An archived release keeps its tickets but takes no new ones. **Delete** in the same menu removes it for good, after saying how many tickets you see in it: they stay as they are, in no release, and its doc stays too.

## Add tickets

A ticket is in one release at a time. Add it either way:

- On the release, **Add ticket** lists tickets of the release's project; type two characters or more to search every project in the workspace.
- On the ticket, the **Release** row lists its project's releases. **No release** takes it out.

A release can hold tickets from any project in its workspace, so a team that ships several projects together keeps one release. Each person sees only the tickets they can open: someone who can't read one of those projects sees the rest, and the count shows only what they see. If a ticket you can edit is in a release you can't see, its **Release** row says **No release**, and picking one takes it out of the other. Each row shows the ticket's key, title, developer and pull requests, and the **×** takes the ticket out. The page updates as tickets change. A ticket moved to another workspace leaves its release.

## List it in a doc

**List in a doc** writes a new doc in the release's project that lists each ticket as a link to it, with its pull requests that merged or are still open. A pull request closed without merging is left out. It is a list of what is in the release, for you to write the notes from: the server writes no notes, no agent runs, and nothing is sent, posted or published. **Open list** takes you to the doc, which you edit like any other.

**Who can read it.** Anyone who can read the doc can read the titles in it. So the list leaves out every ticket that someone who can read the doc couldn't open, and its first line says how many it left out. If people who read the project's docs can't open its tickets, nothing is listed. Moving the doc to a folder fewer people can read doesn't change a list already written: list again to recount.

Once the doc exists, a second list is refused, so your edits are never overwritten. To start over, delete the doc and list again.

## Draft the notes

**Draft notes** has an agent write the release's notes into its doc, for you to edit and approve. It is a [play](/docs/guide/plays/), **Draft release notes**, and it is off until someone who can change plays turns it on: **Turn on drafted notes** in the release's **⋯** menu opens it. It runs on your paired computer as you, only when you press it. Nothing it writes is sent, or published for anyone outside your workspace to read.

A release that isn't listed in a doc yet is listed first. While the run works, the button shows **Draft release notes** with a spinner and opens the run, with **Stop** beside it. When it ends, **Open notes** opens the doc, and **Draft again** runs it once more, keeping what people wrote. Read the notes before you use them: tickets and pull requests can hold text from outside your team, and an agent can get a change wrong.

**What it can read.** The run is given only the tickets everyone who can read the doc can open, worked out as it starts, so a ticket added since the doc was listed is in. Its access to Nexul covers only the projects those tickets and the doc are in, so it can't open a ticket in a project hidden from one of the doc's readers, even if you can. If anyone who reads the doc can't open the tickets of the release's own project, or the doc is locked, it doesn't start and says why.

**Never on a public doc.** Notes come from tickets the public can't open, so a person reads them before the internet does. While the release's doc is in a [published folder](/docs/guide/public-docs/#publish-a-folder) or has a live [share link](/docs/guide/public-docs/#share-one-doc-by-link), drafting doesn't start: move the doc out and revoke its links first. If someone publishes or shares the doc while the run works, Nexul refuses to save the notes: the doc keeps what it held, and the run is told to put the notes in its reply, which you read in the run and in the doc's thread. The run can't move its doc into a published folder either, though you could. Once you have read the notes, publish the doc or share it yourself.

## Ship it

**Mark shipped** sets the state and nothing else: no message goes out. **Mark planned** sets it back.

## On the phone

In the phone app, the gear beside the project's name on the **Board** opens **Project settings**, and its **Releases** row lists the project's releases with their dates and whether each is planned or shipped. Open one to see its tickets you can open, each with its key, who built it and its pull requests; tap a ticket to open it. A ticket's screen names its release, and search finds releases too. The lists follow changes as they happen. Making and deleting releases, adding tickets, listing them in a doc and drafting notes stay in the web app.

## Who can do what

Seeing a release needs **Read tickets** in its project. Adding, editing, shipping and archiving it, and adding tickets, need **Create and update tickets** there, and adding a ticket also needs it in the ticket's own project. Taking a ticket out needs it only in the ticket's project. Listing into a doc needs **Create and update docs** in the release's project as well, and drafting notes also needs **Run plays**. Deleting a release needs **Delete tickets** in its project.

## Agents

`project_get` lists a project's newest live releases. `release_update` creates one when given no `id`, and otherwise renames, re-dates, ships, archives or restores one; `draft_notes: true` lists it into a doc and `delete: true` deletes it. `play_run` with the Draft release notes play on that doc drafts the notes. `ticket_update` with `release_id` adds or removes a ticket, and `ticket_list` with `release_id` lists a release's tickets. Each change publishes `release.created`, `release.updated`, `release.shipped` or `release.deleted`, which automations and webhooks can follow.
