# What shipped is a read, and its weekly digest is each reader's own inbox item

People ask what shipped this week. The records already exist: a ticket's `finished_at` (its pull request merged and none
is left open), its moves in `ticket_changes`, the pull requests linked to it, and each deploy with the commit it built.
The feature doc asked for a read over a project and a window, and for a scheduled play that posts a summary to a channel.

Decision: what shipped is a read over those records, never a copy of them, and the scheduled part is a weekly inbox
item per reader that the server assembles itself.

- **Shipped means** a ticket of the project finished in the window, or one that sits in a done-stage column now and
  whose last move falls in the window (a ticket only started in the window and done later shipped later), each with its linked pull requests and their state; and a deploy of one of the project's base
  stacks (no branch deployments, no builds) started in the window that ended healthy or failed. Failed deploys count:
  a digest of wins only would mislead. Plays and crashes stay out; a crash already files a ticket.
- **One use-case, three adapters.** `workspace.Service.Shipped` serves `GET /api/projects/{id}/shipped?since=&until=`,
  `project_get`'s `shipped_since` and `shipped_until`, and the workspace home's **Shipped this week**. A window defaults
  to the seven days before `until` and holds at most 92 days. Each section carries 50 rows and a total.
- **Filtered in SQL as the reader.** Tickets come only from projects where the reader holds `tickets:read`; deploys
  only from stacks their `deploys:read` reaches, stack rules included (`CallerStacks`, the clause the deploy list
  uses). A project they cannot open is not found. Counts and rows are two statements each, whatever the size.
- **No channel post.** A message in a channel shows one view to everyone in it, so a digest built from one person's
  access leaks to the rest, and one built from the narrowest member's says little. Outside destinations (ADR 0227)
  carry no ticket titles at all. So the weekly digest is each reader's own: one inbox item per project where something
  they can read shipped, its title counts only ("Shipped in Web last week: 4 tickets, 2 deploys"), so missed-item mail
  (ADR 0224) and phone pushes name no ticket. Opening it reads that week again through the same use-case, as the
  reader can now. The item's subject is the project, so the inbox hides it from someone who lost the project.
- **No run writes it.** Titles and counts need no agent, so no play, no toolset and no run limit is involved; a
  written summary can come later as a draft a person posts.
- **Off until each person turns it on**, in Settings → Notifications or with `notification_update`'s
  `shipped_digest`. One new table, `shipped_digests (user_id, sent_through)`, is the switch and the receipt: a row is
  "on", and `sent_through` is the end of the last week filed. Turning it off deletes the row; the first week filed is
  the one that ended last.
- **A week ends Monday 00:00** in the person's own timezone, UTC without one. The loop waits on one timer, the next
  week's end across every reader, and on commits to `shipped_digests` and `users`, never polls. A server that was down
  files only the latest week. An item's id names the reader, project and week, and its kind never lifts on repeat, so a
  pass that dies between filing and marking files nothing twice after a restart. While the week before's item is still
  unread, the new week takes it over and lifts it, as the inbox does with any repeat. A timezone moved a few hours west
  ends the same week later, so a week ending within 48 hours of the last one filed is skipped, and a new week starts
  where the last one ended, so it can hold up to nine days. The item keeps where its days begin
  (`notifications.covers_since`) and its title says "since your last digest" when they are more than the week, so the
  count, the title and the list it opens are the same days. One filed before that column reads the seven days before it. An empty week files nothing and is still marked.

MCP text: `project_get` gains `shipped_since` and `shipped_until` and one sentence, `notification_update` gains
`shipped_digest`; after trimming, `advertisedBudget` rises by the 391 characters they cost.

Later: a chosen cadence or day, workspace or team scope, a per-person standup, doc or email delivery, a draft
summary written by a run, and feeding release notes.

Decided 2026-12-10.
