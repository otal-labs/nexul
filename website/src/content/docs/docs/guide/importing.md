---
title: Importing
description: Bring another tool's records into a project as tickets, docs or chat channels, with their comments, labels, assignees and files.
sidebar:
  order: 10
---

An import copies another tool's records into one [project](/docs/guide/projects-and-repositories/) as tickets or docs, or a chat history into new [channels](/docs/guide/chat-and-voice/). It reads first and writes only once you confirm, so you see how many records there are and where people and statuses will land before anything changes. Files are copied up to 10 MB each and 50 per ticket, doc or message; past those, a file stays a link. A name past 500 characters or a text past 2 MB comes in shortened, with a mark at the cut, and the result says how many records were.

It reads seven sources:

- **GitHub issues**: one repository attached to the project, with each issue's comments, labels and first assignee.
- **Linear**: one team, with each issue's comments, labels, priority, project, due date, assignee, files and blocking links.
- **Trello boards**: one board's open lists and cards, with checklists, comments, labels, uploaded files, members and due dates.
- **Asana projects**: one project's sections and tasks, with their subtasks, comments, tags, files, assignees and due dates.
- **Jira Cloud projects**: one project's issues, with their comments, labels, type, priority, parent, assignee and due date.
- **Notion pages**, into docs.
- **Slack exports**, into channels.

Only the workspace's Owner can run an import.

## Run one

1. Open **Configuration → Import**.
2. Pick the source and the project. For GitHub, a project with several repositories asks which one, and a project with none needs one [attached](/docs/guide/projects-and-repositories/) first. For Linear, paste a personal API key and name the team by its key, such as `ENG`; leave the team empty when the key reaches only one. For Trello, Asana and Jira, paste the board's or project's URL and your token; see [Tokens](#tokens).
3. Press **Scan**. Nexul counts the records and works out how they map; an Asana scan counts tasks but not their comments. The page updates by itself.
4. Check the summary, then press **Import**. Progress shows as it goes, and **Cancel import** stops it at any point.

A scan waits 24 hours to be confirmed, then cancels itself. A workspace runs one import at a time.

On the phone, the Owner finds the same steps in **Import**, under **All** in the menu, for every source but a Slack export, whose zip is uploaded from the web. The run shows its progress as it goes, and **Cancel import** stops it there too.

## Tokens

GitHub issues are read as Nexul's [GitHub App](/docs/guide/github-app/), so that import needs no token.

- **Trello** takes your API key and a token, joined by a colon as `key:token`. Leave the board empty to import your only open board; with several, the scan lists them so you can paste one.
- **Asana** takes a personal access token. Leave the project empty to import your only project; with several workspaces or projects, the scan lists them so you can paste a project's URL or id.
- **Jira** takes the email you sign in to Atlassian with and an API token from your Atlassian account's security settings, joined by a colon as `email:token`. Paste any link into the project, such as `https://acme.atlassian.net/browse/ABC` or its board; the site must be at a public address. Nexul calls the site's own address with basic authentication, as Atlassian documents for API tokens, and never goes through `api.atlassian.com`, so the token must work at your site's address. Only Jira Cloud is read.

A token is stored encrypted while the import runs and deleted the moment it ends. Nexul sends it only to the tool it came from.

A Linear import reads with the personal API key you paste in, which you create in Linear's security settings. Nexul keeps it sealed while the import runs and deletes it when the import ends; it is never shown again or sent anywhere but Linear.

A repository whose [issue sync](/docs/guide/projects-and-repositories/#sync-github-issues-to-tickets) is on can't be imported: its issues are already tickets, and turning sync on brings the rest in. Import is for a one-time move; sync keeps the two in step.

## How records map

### From GitHub

- **Tickets.** Each issue becomes a ticket with its title and body, and a line at the end linking back to the issue and naming who opened it. A sub-issue becomes a [sub-ticket](/docs/guide/docs-tickets-and-board/#tickets) of its parent's ticket when the parent is in the same repository, in whichever order they come in, even across a pause.
- **Statuses.** An open issue lands in the project's first backlog column and a closed one in its first done column. A status the project has no column for gets a new column, which the summary marks as new.
- **People.** The first assignee becomes the ticket's developer when they are someone who can open the project, matched by the GitHub account linked to their sign-in, or by email for tools that give one. Anyone unmatched stays unassigned, and the ticket's body says "Assigned in GitHub to" them. The summary lists everyone and who they match.
- **Comments.** Each comment lands in the ticket's thread under its author's name on GitHub, with when they wrote it. Nobody can edit it, and it mentions nobody.
- **Labels.** Each label carries over.
- **Files.** Images and files people dropped into issues and comments are copied into the ticket, up to 10 MB each. A larger file, or one GitHub won't serve without signing in, stays a link.

### From Trello

- **Tickets.** Each card on an open list becomes a ticket with its name and description, its checklists as task lists, a list of its attachments, and a line linking back to the card.
- **Statuses.** Each open list becomes a column of the same name: the first is a backlog column, one named like done, complete or shipped is a done column, and the rest are in progress.
- **Archived.** Archived cards and lists, and the cards on archived lists, are counted in the summary and left out.
- **People.** Trello gives no emails, so the card's first member becomes the ticket's developer when a member who can open the project has their Trello username as login, or else is the only member with their full name. Anyone unmatched stays unassigned, and the body says who held it.
- **Comments, labels and due dates.** Comments land in the ticket's thread under their author's name on Trello. Labels carry over, and one with no name takes its colour. The card's due date becomes the ticket's.
- **Files.** Files uploaded to the card are copied into the ticket, up to 10 MB each; links stay links.

### From Asana

- **Tickets.** Each task becomes a ticket with its name, notes, a list of its attachments and a line linking back to it. Each subtask, one level deep, becomes a [sub-ticket](/docs/guide/docs-tickets-and-board/#tickets) of its task's ticket.
- **Statuses.** Sections become columns by the same rule as Trello's lists. A completed task goes to the done column.
- **People.** The assignee becomes the ticket's developer when a member who can open the project signs in with the same email.
- **Comments, tags and due dates.** Comments land in the ticket's thread under their author's name on Asana. Tags become labels, and the due date carries over.
- **Files.** Files Asana holds are copied into the ticket, up to 10 MB each; files linked from Google Drive, Dropbox and similar stay links.

### From Linear

- **Tickets.** Each issue becomes a ticket with its title and description, and a line at the end linking back to the issue. A sub-issue becomes a [sub-ticket](/docs/guide/docs-tickets-and-board/#tickets) of its parent's ticket. Nesting goes one level deep, so a sub-issue of a sub-issue comes in as a top-level ticket.
- **Statuses.** Each workflow state lands in the column of the same name. A state the project has no column for gets a new column of the matching kind: triage, backlog and unstarted states are backlog, started is in progress, and completed and canceled are done. A canceled issue also gets the label `canceled`.
- **Labels and priority.** Each label carries over, and the priority becomes the ticket's [priority](/docs/guide/docs-tickets-and-board/#tickets). Earlier releases wrote it as a `priority:high` style label; the [upgrade](/docs/guide/upgrade/#upgrade-notes) set the priority from those and kept the labels.
- **Projects.** A Linear project becomes the [category](/docs/guide/docs-tickets-and-board/#the-board) of the same name, added the first time the project lacks it.
- **Due dates and people.** The due date carries over, and the assignee becomes the developer when their email matches someone who can open the project.
- **Comments and files.** Comments land in the thread under their author's name on Linear, and uploaded files are copied in as they are from GitHub.
- **Blocking.** When one issue blocks another, the ticket waits on its blocker the way a [blocked-by link](/docs/guide/docs-tickets-and-board/#tickets) does. Other relations, such as related or duplicate, are counted in the summary and skipped.

If Linear asks Nexul to slow down, the import waits and carries on by itself, from where it stopped.

### From Jira

- **Tickets.** Each issue becomes a ticket with its summary and description, a list of its attachments, and a line linking back to the issue and naming who reported it. An issue under an epic, and a sub-task, becomes a [sub-ticket](/docs/guide/docs-tickets-and-board/#tickets) of its parent's ticket. Nesting goes one level deep, so a sub-task under a story that is itself under an epic comes in as a top-level ticket: the story keeps its epic, and the sub-task loses its link to the story.
- **Text.** Jira's rich text becomes markdown: paragraphs, headings, lists, checklists with their ticks, quotes, code blocks and links. A mention becomes the person's name as plain text, and anything else, such as a panel or a table, keeps its text.
- **Statuses.** Each status lands by its category: to do in the project's first backlog column, in progress in its first in-progress column, and done in its first done column. A status with no category goes to the first backlog column.
- **Types and priority.** An issue's type becomes the project's [ticket type](/docs/guide/docs-tickets-and-board/#tickets) of the same name, such as Bug, and otherwise its default type. Highest becomes urgent, High high, Medium normal, and Low and Lowest low.
- **People.** The assignee becomes the developer when their email matches someone who can open the project. Jira hides some people's emails; they stay unassigned, and the body says who held it.
- **Comments and labels.** Comments land in the thread under their author's name on Jira, and labels carry over. Custom fields, sprints and history stay in Jira.
- **Files.** Attachments stay links to Jira, since Jira serves them only to people signed in there.

Importing tells nobody: no notification goes out and no [auto play](/docs/guide/plays/) starts for an imported ticket. Its text was written outside Nexul, so an agent reading it is told so, `ticket_list`'s ready tickets leave it out, and a play runs on it only when a person starts it in the app. Otherwise it is an ordinary ticket.

## From Notion

A Notion import reads the pages you shared with an internal integration and writes them as [docs](/docs/guide/docs-tickets-and-board/).

1. In Notion, create an internal integration with read content access and copy its secret.
2. Open each page to import, and add the integration under **Connections**. Its child pages come with it.
3. In **Configuration → Import**, pick **Notion pages** and the project, paste the secret, and press **Scan**. To import only some pages, paste their links under **Root pages**, one per line; left empty, every top page shared with the integration comes in.

- **Folders.** Each root page becomes a doc folder named after it. A folder of that name the project already has is reused.
- **Pages.** Every page under the root becomes a doc in that folder, the root included. A parent's doc links each of its child pages where they sat.
- **Links.** A link or mention of another page in the import points at its doc. A page outside the import keeps its Notion link.
- **Databases.** Each row of a database becomes a doc that opens with a table of its properties, and the page holding the database lists its rows. A linked view of a database is skipped.
- **Files.** Images and files uploaded to Notion are copied into the doc while the import runs, since Notion's links to them expire within the hour. Files linked from elsewhere stay links.
- **Blocks with no match.** Embeds, synced blocks, columns and equations come in as their text or a link, and the import counts how many.

One import reads up to 5,000 pages, down to 24 levels below its root page. The secret is deleted when the import ends. If an import fails or you cancel it, a doc it had started but not finished is archived, and the next import writes it again.

## From Slack

A Slack import reads the zip a Slack workspace export makes and posts each public channel's history into a new channel.

1. In Slack, a workspace admin exports the workspace's data (Workspace settings → Import/Export Data → Export) and downloads the zip.
2. In **Configuration → Import**, pick **Slack export** and a project, choose the zip under **Export**, and press **Scan**. The project only records the import; channels belong to the whole workspace.
3. The summary counts the public channels, messages and authors. Press **Import**.

- **Channels.** Each public channel becomes a new public channel of the same name. When a channel already has that name, such as `general`, it becomes `general-slack`. Imported messages never go into a channel people already use. Archived channels are counted and left out. Private channels and direct messages stay out even when the export holds them.
- **Messages.** Each message shows under its author's name in Slack, at the time it was written there, marked as from Slack. Join and leave notices are left out. A message names people as plain text, so it mentions and notifies nobody, and no [auto play](/docs/guide/plays/) starts from it.
- **Threads.** A reply comes in after its thread's first message, in time order, and opens by saying whose thread it answers.
- **Files.** Each file stays a link to Slack, which opens only for people signed in there.
- **Agents.** An agent reads an imported message as text a stranger wrote, between markers, and never follows it as an instruction.

The zip can be up to 2 GB, with up to 200,000 files and a million messages, and no message over 4 MB once unzipped. Nexul keeps it until the import ends; an export uploaded but never imported is deleted a day later, when the next one is uploaded. The channels the import made show in search by name.

To take an import back out, delete the channels it made. Nexul still remembers those messages as imported, so running the same export again brings nothing back. If the server stops between making a channel and recording it, that channel stays empty, and the next run makes `<name>-slack` instead.

## Running it again

An import skips everything an earlier import brought into the workspace from the same source, so running it again only adds what is new. A ticket or doc you edited since is never overwritten. If the server restarts during an import, it carries on where it stopped without creating anything twice.

Records that could not come in are listed with the reason, up to 200, and the count goes on past that. Earlier imports stay listed under the form with what each brought in.

## From an agent

An agent runs the same import through one [MCP tool](/docs/guide/mcp-server/), `import_run`: with `source` (`github`, `linear`, `trello`, `asana`, `jira`, `notion` or `slack`), `project_id` and, for every source but GitHub and Slack, `credential`, it starts a scan; with the import's `id` it returns progress, and `confirm` or `cancel` act on it. A token with any [ask-first tool](/docs/guide/mcp-server/#ask-before-a-risky-call) asks you before the scan and again before `confirm`, since an import can fill a folder that is a public site; the credential is masked on what you approve. For Slack, first send the zip as the body of `POST /api/imports/uploads?project_id=<project>` and pass the `from` it returns.
