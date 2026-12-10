# A deleted doc waits in the trash for thirty days

Deleting a doc destroyed it at once, with its versions, thread and files, and agents delete things: one wrong call, or
one slip of a person, lost writing for good. Archive did not help, because it is a different act: an archived
doc stays readable, linked, mentioned and listed under Show archived, and only leaves search and the default list.

Decision: delete becomes recoverable for a period, rather than a third state beside archive and delete.

- `docs.deleted_at` and `deleted_by` (migration 0213) mark a doc in the trash. Every read that used to find the doc
  treats a trashed one as gone: `GetDoc` and the lists filter it out in SQL, as do search, the mention picker and chips,
  stack runbooks, project exports, doc settles, play runs and a doc thread's title. Access answers every action on a
  trashed doc as denied except `docs:delete` (`access.DocScope.Trashed`), through both of its doc checks, `CanDocs` and
  `HasPermission`, so whatever checks a doc by id (history, watchers, clarification, attachments, the collaborative
  editor, a ticket's source check, doc feedback, a run's trail and queue) meets not found without a check of its own.
  A trash list's items carry `can_open` false. A ticket's `doc_id` keeps the id and its source row reads "Doc unavailable"; a chip falls back to
  its own label; nobody learns the title from either.
- The trash keeps the doc whole: body, versions, attachments, thread, rules, folder, watchers, and the ticket and
  runbook links, so restore needs to write back only `deleted_at`. Deleting a folder moves only live docs, so a trashed
  doc keeps the folder it was deleted from; restoring it when that folder is gone puts it in the project's default
  folder and says so (`folder_gone`).
- Only who may delete a doc sees it in the trash, restores it or deletes it for good: all three take `docs:delete` on the
  doc, through a role or a rule, and the trash list filters by `DocsWith(docs:delete)` in SQL. The doc's first version
  asked restore to take `docs:write`; that would show a doc to someone who could not delete it, so it takes delete.
- Deleting never destroys in one step: deleting for good (`DELETE /api/docs/trash/{id}`) only takes a doc already in
  the trash. It is consent a person gives, so it takes their own signed-in browser session: never over MCP, a personal
  access or run token, an agent's sign-in grant, or while viewing as someone, as an export's download (ADR 0233). This
  departs from the feature doc's Surfaces line, which gave `doc_delete` a `permanent` flag: an agent that could trash
  and then purge in two calls would make "an agent's delete never skips the trash" mean nothing. Agents still move a
  doc to the trash with `doc_delete` and take it back with `doc_update restore`.
- The web's Delete asks nothing; its toast stays ten seconds with Undo and Open trash, and the foot of the docs list
  shows Trash with its count to whoever holds `docs:delete` in the project.
- Retention is 30 days, fixed (`docs.TrashRetention`), shown on each trashed doc as `purge_at`. The daily retention sweep
  (`integrations.PurgeEvents`, ADR 0138) deletes those past it in its bounded batches, so no loop is added.
- Deleting for good, by a person or the sweep, is one transaction: it clears `tickets.doc_id` of the tickets filed from
  the doc (they used to refuse the delete), deletes the rules on it (no FK), and deletes the row, whose versions, thread,
  attachments, watchers, settle and runbook links go by cascade, then publishes `doc.deleted` as before. A doc in the
  trash still holds its project, which refuses deletion until the trash is emptied.
- Events: `doc.trashed` (id, project, actor, `purge_at`, no title) and `doc.restored` (the doc, `folder_gone`). The
  live `doc.trashed` frame reaches only who may delete the doc or could read it before it was trashed
  (`access.ReadBeforeTrash`), so nobody else learns its id. The phone's doc queries follow both topics. A phone app
  that predates them keeps a trashed doc listed until its next refetch, where it reads as not found: the server sends
  no `doc.deleted` for a trash, because that topic tells automations and webhooks a doc is gone for good, and the fix
  reaches installed apps in their next over-the-air update.
- MCP: `doc_list` takes `trash`, `doc_update` takes `restore`, applied before its other fields, and `doc_delete` says
  only a person deletes for good. The approval table counts trashing as `doc_delete` and a restore as neither. The text fits the existing `advertisedBudget` by cutting what said twice that archived docs are hidden
  (`doc_list`'s description and query field, `doc_update`'s description beside its archived field) and the old refusal
  paragraph of `doc_delete`. HTTP: `GET /api/docs/trash`, `POST /api/docs/trash/{id}/restore`,
  `DELETE /api/docs/trash/{id}`; `DELETE /api/docs/{id}` now trashes.

Rejected: a third state with its own table (a copy would have to carry every row that points at a doc); a configurable
retention (no team asked; a constant is shown and testable); a chip marked deleted (it would tell anyone who sees the
mention that the doc exists and was deleted, which a reader of the mention may not have been able to learn); the same
for tickets and memories, a workspace-wide trash, bulk restore, and the doc's Empty trash action (one call that purges a
project's trash; only per-doc Delete for good exists), which wait for this one to be used.

Decided 2026-12-10.
