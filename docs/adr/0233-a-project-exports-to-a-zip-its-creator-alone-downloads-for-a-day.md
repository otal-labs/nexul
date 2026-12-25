# A project exports to a zip its creator alone downloads for a day

A team that cannot take its data out does not trust where it puts it, and an export is also the easiest way to carry a
whole workspace out of the instance. The scheduled instance backup copies the whole database for restoring it; this is
the per-project, readable counterpart, and shares no code with it.

Decision: `internal/exports` writes one project to a zip, as a background job, for a new permission:

- `workspaces:export` ("Export projects") sits on the grid's workspaces row and is owner-only like creating or deleting
  a workspace: the Administrator template leaves it out, so only the Owner holds it until someone grants it. Starting an
  export also takes `tickets:read` in the project; the loop checks both again as the creator before it writes.
- The job reads as its creator, so the zip holds only what they read: the project's tickets with their labels,
  `blocked_by` and `found_in` links, column, type, category and people's display names; each ticket thread's live
  messages; the live docs `DocsWith` lets them read; and, with `attachments:read`, the files on those tickets, threads
  and docs. Nothing else is queried: no other project or workspace, no DM or channel, no archived doc, no deleted
  message, no session, token, sealed secret or key. A test greps every byte of a written zip for planted markers.
- Layout: `manifest.json` (format `nexul.project-export`, version 1, the Nexul version, who and when, counts),
  `tickets.ndjson`, `comments.ndjson`, `docs.ndjson` with each doc's body in `docs/<folder path>/<title> <id tail>.md`,
  and `files/<attachment id>/<name>`. The lines are named after the import framework's records (ADR 0201), with
  `source_id` the Nexul id, so a later import source can read them, but only part maps onto its sink today: a ticket's
  title, body, status, labels, assignee, category, due date, `blocked_by` and `parent`, and a doc's title and body. That source
  must handle the rest itself: files are paths inside the zip where the sink fetches HTTPS links from allowed hosts, a
  doc's folder is a nested path where the sink takes one folder name, comments are their own lines keyed by
  `ticket_source_id`, and the key, reporter, tester, type, `found_in` and a comment's attachment have no field there. A
  new field keeps the version; a changed meaning bumps it.
- A thread's file goes in only while a live message in that thread names it: deleting a message keeps its upload, and
  a deleted screenshot must not leave the instance.
- One export is queued per workspace at a time (a partial unique index). The loop, woken by the commit broadcast, reads
  every table in keyset pages of 200 outside any write transaction, so it never holds the single writer; each page's
  labels, links, names and files come in one statement each, and a file's bytes are read one file at a time. The NDJSON
  streams wait in temporary files beside the zip, which takes one entry at a time. Pages are not one snapshot: a record
  written during an export may be in it or not. A restart rewrites a queued export from the start.
- The zip lives beside the database in `exports/` for 24 hours, then the loop deletes it and keeps the row as history.
  Exporting a project again expires the same person's earlier zip of it, and an export is refused, or fails before
  writing, while the disk under the database has under 1 GB free, since a full disk fails every SQLite write
  (`syscall.Statfs`; Windows, a development platform, skips the check). The id, which names the file and the link, is
  130 random bits.
- The download needs the creator's own browser session (a device session, never a personal access token, an agent's
  sign-in grant or a view-as) and their `workspaces:export` and `tickets:read` in the project still held, the second only
  while the project exists: a token or grant would make one call a bulk way out. Anyone else, and an expired export, gets not found. An agent starts and reads an export; a person downloads it.
- HTTP: `POST /api/exports`, `GET /api/exports?workspace_id=`, `GET /api/exports/{id}`, `GET /api/exports/{id}/download`.
  MCP: `workspace_update` takes `export_project_id` or `export_id` alone, rather than a new tool. Its text raises
  `advertisedBudget` from 213,380 to 213,706 characters, exactly what the two fields cost. `export.completed` and
  `export.failed` carry the export to its creator's socket and to automations.

Rejected: a whole-workspace export in the first version (chat and memories have their own readers to decide); history
versions and the audit log (large, and the audit log is the instance's); a long read transaction for one snapshot (it
pins the WAL for the whole export); a link without a sign-in (it would outlive the permission behind it); a cap on total export bytes (one zip per
project per person and the free-space floor bound it without a setting).

Decided 2026-12-10.
