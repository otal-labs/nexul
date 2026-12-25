# A duplicate ticket merges into another, and a person confirms it

People and agents file the same bug twice. Both tickets collect notes, pull requests and links, and the team fixes one
while the other waits. The only tool was a blocked-by link, and nothing suggested the existing ticket while someone
typed a new one.

Decision: Nexul suggests likely duplicates from its own search index, and a merge folds one ticket into another in one
transaction that records what it moved, so un-merge puts back exactly that. An agent proposes a merge; a person makes
it.

- **Suggestions are text search, in SQL.** `ticket_list`'s `similar_to` and `GET /api/tickets?similar_to=` match any
  word of three letters or more of the text (a title being typed, the last word half typed) against titles, bodies and
  thread notes through the FTS5 index, most alike first by bm25, filtered to the projects the reader may open, like
  every ticket list. A few common English words are dropped so an OR does not match the whole board. Only the first
  200 characters are read, and of them the first twelve distinct words: every word is a branch FTS5 ranks over every
  ticket, and a pasted page repeating its words took half a minute over 50,000 tickets. Suggestions skip the count a
  list makes and read one more row to say whether more follow. No embedding service, no new dependency, and no ticket
  text leaves the instance; search by meaning (feature 56) can replace the match later behind the same field. The New
  ticket dialog shows up to five under the title once it settles for 300ms, open and closed alike, each opening in a
  new tab so the draft stays.
- **A merged ticket leaves search and every count of work.** `query` and `similar_to` on the list, the workspace
  search, what shipped (its digest included) and a release's ticket list skip a ticket merged into another: the merge
  closes it with no status change of its own, so its last move would otherwise read as shipping it. Lanes already skip
  done tickets. A run queued on it before the merge is skipped, saying it was merged. It stays on the board, closed,
  and its key still opens it.
- **What a merge moves.** From the duplicate to the survivor: the thread's messages, their files and the note search
  rows, and its participants, into the survivor's thread (made, copying the duplicate's, when it had none); the
  ticket's files and evidence (proof of work and test results); its stack crash subjects and error groups, so a crash
  or an error group that comes back reopens the survivor; its pull request and branch links (the survivor's own win on
  a clash); and the links other tickets hold on it: whoever it blocked now waits on the survivor, its bugs are found in
  the survivor, and its sub-tickets become the survivor's. Its own blockers block the survivor. Its labels are copied
  across, so a doc's feedback label keeps the survivor as that doc's open feedback ticket, and the survivor takes the
  duplicate's source doc and release when it has none. The survivor takes the higher priority, and the mailed mark
  (`reporter_kind = 'email'`, ADR 0243) when either side had it, since a stranger's words now sit on its thread and
  the mark keeps auto plays off it. A survivor merged on carries that thread and those files with it, so the ticket
  at the end of the chain reads as a stranger's too, until the merge that brought them is undone. The duplicate moves to its project's first done-stage column.
- **What stays.** The duplicate keeps its title, body, history, found-in origin, parent, people, due date and labels; a
  link that would block a ticket on itself or close a blocker cycle stays on the duplicate; reviews of pull requests,
  a memory proposal, due reminders and deploys stay where they were filed. So does a GitHub issue sync's link:
  the issue is closed on GitHub (ADR 0578), and a new comment on it lands in the duplicate's emptied thread.
- **What comes later goes to the survivor.** A pull request that names the duplicate's key, or is linked to it by hand, links the survivor, and a mail
  reply to the duplicate posts on the survivor's thread, for as long as the merge holds.
- **Same project, write on both.** A merge needs `tickets:write` on both tickets, which must share a project: moving a
  thread across projects would show it to people the first project hid it from. Move one ticket first. A ticket
  already merged cannot merge again or take a merge: merge into the one it went into. A sub-ticket survivor cannot
  take sub-tickets, which go one level deep. The checks run again inside the write, so two merges at once cannot
  chain.
- **One transaction, quiet.** The whole move, the merge record, a history line on each ticket (`merged_into`,
  `merged_from`) and one event run in one write. The duplicate's close publishes no `ticket.status_changed`, so no
  auto play starts and no status notice goes out; nobody gets a notice for the merge at all. `ticket.merged` (ids,
  project, actor) reaches automations, webhooks and live push, where both tickets refetch.
- **Un-merge.** `DELETE /api/tickets/{id}/merge`, from either ticket's Links rail. It puts back, by the ids the record
  kept, every message, file, note search row and evidence row that moved, and the crash subjects and error groups still
  tied to the survivor (one tied to a newer ticket since stays there); removes from the survivor the participants who
  have not posted there since, the labels, and the pull request and branch links the merge added, and gives the
  duplicate back its own links the survivor still holds (one unlinked from the survivor since stays unlinked); points
  the moved links back; and reopens the duplicate in the column it left, or the project's first backlog column once
  that is deleted. The survivor's priority, source doc, release and reporter go back only if nobody changed them since,
  and the mailed mark stays while another mailed duplicate is still merged in: that duplicate's record then carries the
  reporter to restore, so the last un-merge restores it. What was added to the survivor after the merge, a note on its
  thread included, stays there; what was deleted since stays deleted. A survivor merged on since must be un-merged
  first, so merges undo in the order they were made. There is no time limit: the record lasts until un-merge or until
  the duplicate is deleted.
- **A survivor is not deleted.** Deleting a ticket others were merged into would delete what they brought, cascade
  their merge records away and leave each duplicate a done ticket with nothing to un-merge. So the delete is refused,
  over HTTP and MCP, naming them and saying to un-merge them first; the web's Delete says the same before it sends
  anything.
- **A person decides.** Merging closes someone else's ticket and moves their words, so it is a decision, not a write:
  a merge runs only for a person on their own signed-in device, the rule a doc's delete for good follows (ADR 0248).
  Any other caller (an agent over MCP, a personal access token, a sign-in grant, an automation, someone viewing as
  another) records a proposal instead: `ticket.merge_proposed`, a history line, and **Merge proposed into** on the
  ticket's Links rail with **Merge into …**, which confirms, and a ×, which dismisses (`DELETE
  /api/tickets/{id}/merge-proposal`, `ticket.merge_dismissed`). A newer proposal replaces an older one; a merge
  replaces a proposal. Un-merge is a person's too. This departs from the feature doc, which let agents merge through
  MCP: an agent that merges unasked turns one wrong guess into a closed ticket and a moved thread that a person then
  has to notice and undo.
- **MCP.** `ticket_update` takes `merge_into` (an id or key), applied after its other fields since it closes the
  ticket; from an agent it answers with the proposal. `ticket_list` takes `similar_to`; `ticket_get` returns
  `merged_into`, `merged_from` and `merge_proposed_into`. No new tool. The text fits by cutting the field list from
  `ticket_update`'s description (its schema says it), a worked example from `query`, and naming `found_in_id` and the
  blocker keys in `workspace` ("keys in other fields"); the text fits under `advertisedBudget` without raising it.

Merge records live in `ticket_merges` (migration 0233): the duplicate, the survivor, proposed or merged, who and when,
and `moved`, the JSON of what the merge moved.

Rejected: merging by reading through (the survivor shows the duplicate's rows where they are), which every reader of a
thread, files and links would have to learn; deleting the duplicate, which loses its key and its history; letting an
agent merge with `tickets:write` and leaving un-merge as the safety; meaning search through an outside service; and
merging across projects.

Later: suggestions on a public board; a triage play that proposes merges by itself; merging from the board card's menu
and the phone app.

Decided 2026-12-10.
