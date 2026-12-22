# A play drafts a release's notes, held to what every reader of the doc may open

ADR 0254 left the notes themselves, their button and deleting a release for later. A release may span projects some
readers of its doc cannot open, and "List in a doc" leaves those tickets out because the server writes the list. An agent
writing notes runs as the person who pressed, who may open more than the doc's readers, so instructions alone would let a
hidden title into the doc.

Decision: a built-in doc play, **Draft release notes** (`draft-release-notes`), run on the doc a release is listed in,
from a button on the release's page. A person edits and approves what it writes; nothing is published, posted or sent.

- **The run's token cannot open the rest.** As the run starts, the server works out which of the release's tickets every
  reader of the doc may open, with the check "List in a doc" uses. The run is handed that list, and its token is held to
  the projects those tickets and the doc sit in (ADR 0249), so a ticket of any other project is not found to it, though
  its person could open it. The hold is on the trail, so an answer or a continued run keeps it.
- **As of now, not as of the list.** A ticket that joined after the doc was written is in; one whose project a new reader
  cannot open is out.
- **Never on a public doc.** A published folder's or a share link's readers include anyone, whom no member check counts
  (as for retrospectives), so a run starts on no such doc. Someone may publish it while the run works, so the save asks
  again, inside its own write: a run of this play saves on no public doc, whichever doc it is, and may put none in a
  published folder or bring one back, though its person holds `docs:publish`. The refusal tells the run to put the notes
  in its reply, which only the doc's readers see. The run is known by the trail its token names; one whose play was
  deleted meanwhile is refused too. Every other run and person saves to public docs as before.
- **Refused before it spends a turn** also when the doc is no release's, is locked, when no ticket is left to write about,
  when the person could not change the release themselves (`tickets:write`), or when some reader of the doc cannot open
  the tickets of its own project: the token must reach that project for the doc, so the run could read what they may not.
- **Fenced and narrowed.** Ticket and pull request titles may be a stranger's, so the list sits between fresh markers as
  text to describe, and the play runs on **Tickets and docs**, even under instance instructions an admin rewrote.
- **Its doc is not locked.** Other doc plays lock their doc as they start (ADR 0107); this one's job is to write it.
- **Ships switched off, with no auto play**, in new workspaces and, by a migration that only adds the row, in existing
  ones. The release page's menu points whoever may change plays to it.
- **No new route and no new tool.** The button lists the release into a doc when it has none, then runs the play on that
  doc; an agent does the same with `release_update` and `play_run`.

Deleting a release removes the row and its tickets' membership, never a ticket or the doc. It needs `tickets:delete` in
the release's project, the permission that already guards what cannot be undone there, and publishes `release.deleted`.
Agents pass `delete` to `release_update`, which asks first wherever `ticket_delete` does: a tool of its own would cost more of the tool list than the act is worth.

What this does not stop: the readers are checked as the run starts, so someone let into the doc while it works may read a
line about a ticket they cannot open. A run shares its computer with that computer's full token (ADR 0228). A copy of the play is an ordinary play a
person wrote: it is handed no list and held to nothing.

Rejected: holding the token to the listed tickets (every list, thread, file and link that names a ticket would need the
check), a release as a play target of its own (a fifth target type through every surface, for one play), letting the
run read `ticket_list` with `release_id` (it would list what its person sees), and the server writing the notes from
titles (that is the list, which exists).

Decided 2026-12-22.
