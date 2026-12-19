---
title: Releases
description: Group the tickets that ship together, mark the release shipped, and list what is in it into a doc.
sidebar:
  order: 10
---

A release is a named group of tickets that ship together, such as `2.4`. It belongs to a project and has an optional day and a state: **Planned** until someone marks it **Shipped**. Open **Releases** under the project in the sidebar.

## Make one

**+** in the Releases list adds a release with a name and, if you know it, a day. Pick it to open it. The **⋯** menu edits the name and day, and **Archive** takes it out of the list; the archive button in the list's header shows archived releases, and **Restore** brings one back. An archived release keeps its tickets but takes no new ones. There is no delete yet: archiving is the way out.

## Add tickets

A ticket is in one release at a time. Add it either way:

- On the release, **Add ticket** lists tickets of the release's project; type two characters or more to search every project in the workspace.
- On the ticket, the **Release** row lists its project's releases. **No release** takes it out.

A release can hold tickets from any project in its workspace, so a team that ships several projects together keeps one release. Each person sees only the tickets they can open: someone who can't read one of those projects sees the rest, and the count shows only what they see. If a ticket you can edit is in a release you can't see, its **Release** row says **No release**, and picking one takes it out of the other. Each row shows the ticket's key, title, developer and pull requests, and the **×** takes the ticket out. The page updates as tickets change. A ticket moved to another workspace leaves its release.

## List it in a doc

**List in a doc** writes a new doc in the release's project that lists each ticket as a link to it, with its pull requests that merged or are still open. A pull request closed without merging is left out. It is a list of what is in the release, for you to write the notes from: the server writes no notes, no agent runs, and nothing is sent, posted or published. **Open list** takes you to the doc, which you edit like any other.

**Who can read it.** Anyone who can read the doc can read the titles in it. So the list leaves out every ticket that someone who can read the doc couldn't open, and its first line says how many it left out. If people who read the project's docs can't open its tickets, nothing is listed. Moving the doc to a folder fewer people can read doesn't change a list already written: list again to recount.

Once the doc exists, a second list is refused, so your edits are never overwritten. To start over, delete the doc and list again.

## Ship it

**Mark shipped** sets the state and nothing else: no message goes out. **Mark planned** sets it back.

## On the phone

In the phone app, the gear beside the project's name on the **Board** opens **Project settings**, and its **Releases** row lists the project's releases with their dates and whether each is planned or shipped. Open one to see its tickets you can open, each with its key, who built it and its pull requests; tap a ticket to open it. A ticket's screen names its release, and search finds releases too. The lists follow changes as they happen. Making releases, adding tickets and listing them in a doc stay in the web app.

## Who can do what

Seeing a release needs **Read tickets** in its project. Adding, editing, shipping and archiving it, and adding tickets, need **Create and update tickets** there, and adding a ticket also needs it in the ticket's own project. Taking a ticket out needs it only in the ticket's project. Listing into a doc needs **Create and update docs** in the release's project as well.

## Agents

`project_get` lists a project's newest live releases. `release_update` creates one when given no `id`, and otherwise renames, re-dates, ships, archives or restores one; `draft_notes: true` lists it into a doc. `ticket_update` with `release_id` adds or removes a ticket, and `ticket_list` with `release_id` lists a release's tickets. Each change publishes `release.created`, `release.updated` or `release.shipped`, which automations and webhooks can follow.
