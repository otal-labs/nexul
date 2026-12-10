# A deleted doc waits in the trash for thirty days

Deleting a doc destroyed it at once, with its versions, thread and files, and agents delete things: one wrong call, or
one slip of a person, lost writing for good. Archive did not help, because it is a different act: an archived
doc stays readable, linked, mentioned and listed under Show archived, and only leaves search and the default list.

Decision: delete becomes recoverable for a period, rather than a third state beside archive and delete.

- `docs.deleted_at` and `deleted_by` (migration 0210) mark a doc in the trash. Every read that used to find the doc
  treats a trashed one as gone: `GetDoc` and the lists filter it out in SQL, as do search, the mention picker and chips,
  stack runbooks, project exports, doc settles, play runs and a doc thread's title. Access answers every action on a
  trashed doc as denied except `docs:delete` (`access.DocScope.Trashed`), so whatever checks a doc by id (history,
  watchers, clarification, attachments, the collaborative editor, a ticket's source check) meets not found without a
  check of its own. A ticket's `doc_id` keeps the id and its source row reads "Doc unavailable"; a chip falls back to
  its own label; nobody learns the title from either.
- The trash keeps the doc whole: body, versions, attachments, thread, rules, folder, watchers, and the ticket and
  runbook links, so restore needs to write back only `deleted_at`. Deleting a folder moves only live docs, so a trashed
  doc keeps the folder it was deleted from; restoring it when that folder is gone puts it in the project's default
  folder and says so (`folder_gone`).
- Only who may delete a doc sees it in the trash, restores it or deletes it for good: all three take `docs:delete` on the
  doc, through a role or a rule, and the trash list filters by `DocsWith(docs:delete)` in SQL. The doc's first version
  asked restore to take `docs:write`; that would show a doc to someone who could not delete it, so it takes delete.
- Deleting never destroys in one step, for a person or an agent alike: deleting for good (`DELETE
  /api/docs/trash/{id}`, `doc_delete permanent`) only takes a doc already in the trash.
- Retention is 30 days, fixed (`docs.TrashRetention`), shown on each trashed doc as `purge_at`. The daily retention sweep
  (`integrations.PurgeEvents`, ADR 0138) deletes those past it in its bounded batches, so no loop is added.
- Deleting for good, by a person or the sweep, is one transaction: it clears `tickets.doc_id` of the tickets filed from
  the doc (they used to refuse the delete), deletes the rules on it (no FK), and deletes the row, whose versions, thread,
  attachments, watchers, settle and runbook links go by cascade, then publishes `doc.deleted` as before. A doc in the
  trash still holds its project, which refuses deletion until the trash is emptied.
- Events: `doc.trashed` (id, project, actor, `purge_at`, no title) and `doc.restored` (the doc, `folder_gone`).
- MCP: `doc_delete` takes `permanent`, `doc_list` takes `trash`, `doc_update` takes `restore`, applied before its other
  fields. The text fits the existing `advertisedBudget` by cutting what said twice that archived docs are hidden
  (`doc_list`'s description and query field, `doc_update`'s description beside its archived field) and the old refusal
  paragraph of `doc_delete`. HTTP: `GET /api/docs/trash`, `POST /api/docs/trash/{id}/restore`,
  `DELETE /api/docs/trash/{id}`; `DELETE /api/docs/{id}` now trashes.

Rejected: a third state with its own table (a copy would have to carry every row that points at a doc); a configurable
retention (no team asked; a constant is shown and testable); a chip marked deleted (it would tell anyone who sees the
mention that the doc exists and was deleted, which a reader of the mention may not have been able to learn); the same
for tickets and memories, a workspace-wide trash and bulk restore, which wait for this one to be used.

Decided 2026-12-10.
