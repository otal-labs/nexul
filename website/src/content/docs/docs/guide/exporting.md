---
title: Exporting
description: Download one project's tickets, comments, docs and files as a zip.
sidebar:
  order: 10
---

An export writes one [project](/docs/guide/projects-and-repositories/) to a zip you can keep, move to another tool, or check into a repository. It holds only what you can read in Nexul.

Only the workspace's Owner can export, unless the Owner grants **Export projects** to a role on the [Access page](/docs/guide/people-and-access/).

## Run one

1. Open **Configuration → Export**.
2. Pick the project and press **Export**.
3. The zip is written in the background and the page updates by itself. Press **Download** once it reads **Ready**.

A workspace runs one export at a time, and exporting a project again replaces your earlier zip of it. Only the person who started an export can download it, while they can still read the project's tickets, from the web app, and only for 24 hours; after that the file is deleted and the row stays as a record. An export is refused while the disk Nexul stores its database on has less than 1 GB free.

## What's in the zip

- `manifest.json`: the format and its version, the Nexul version, when and by whom, and how many of each record it holds.
- `tickets.ndjson`: one ticket per line, with its key, title, body, column, labels, type, category, assignee, tester, reporter, due date, priority, the project's own ticket fields by name, the tickets it's blocked by, its parent if it's a sub-ticket, and its files.
- `comments.ndjson`: one message per line from each ticket's thread, with the ticket it belongs to and its author's name.
- `docs.ndjson`, and each doc as a markdown file under `docs/`, in folders like the project's.
- `files/`: every file attached to those tickets, threads and docs.

Archived docs, deleted messages and the files they showed, chat outside ticket threads, and anything another person keeps private stay out. So do sessions, tokens and secrets.

## On the phone

**Exports**, under **All** in the menu, lists the workspace's latest exports for whoever may export, each with its project, state and what it holds; your own exports update as they finish. Your own ready export has **Download on the web**, which opens Configuration → Export in the browser: starting an export and saving its zip stay on the web.

## From an agent

`workspace_update` with `export_project_id` starts an export; with `export_id` it returns the export, and once it's written its `download_url`. The download opens only in the web app, signed in as yourself: an access token or an agent's sign-in can't download a project.

## Importing it again

The lines are named after the records an [import](/docs/guide/importing/) brings in, so a later import can read them. Today a ticket's title, body, column, labels, assignee, category, due date, priority, blockers and parent, and a doc's title and body, have a counterpart there; files, nested folder paths and comments will need that import's own handling.
