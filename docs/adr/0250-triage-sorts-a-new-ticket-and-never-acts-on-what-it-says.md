# Triage sorts a new ticket, and a narrowed run's writes start no auto play

New tickets arrive with no labels, the project's first type, and sometimes the same ask as an older ticket. The
`ticket.created` moment existed, but no play used it. A play that reads a new ticket reads text anyone may have
written: a GitHub issue synced in, an error group from a public DSN, a doc feedback report, or a mailed ticket, which starts nothing (ADR 0243).
An agent that reads such text can be talked into acting on it, so what matters is what the server stops, not what the
instructions ask.

Decision: every workspace gets a built-in ticket play, **Triage with AI** (`triage-with-ai`), with one auto play on
`ticket.created` that ships switched off and runs as a person someone picks, as Investigate a crash does. And a run
held to a narrowed toolset (ADR 0228) starts no auto play by anything it writes, for every narrowed play.

- **What the run is asked to do.** Set or suggest the ticket's type, category, priority and labels from the project's own lists,
  name likely duplicates found with `ticket_list`'s text search, suggest a developer by login, and post one note, with
  a question when the text is unclear. Duplicates are linked
  from the note, not as a new kind of link: merging is a later feature, and embeddings wait for semantic search.
- **Two things the feature doc asks for are only partly here.** Auto-apply is a line of the instructions,
  `Mode: suggest.`, that a person edits to `apply`; it steers the run and bounds nothing, unlike a setting the server
  would enforce. And the question for the reporter sits in the note, which notifies nobody; someone has to read it.
- **The ticket's text is fenced.** The run is handed the title and body, at most 8,000 characters, between markers
  carrying a fresh nonce (`fence.Fenced`, as a review's text and a deploy's output are), with a line saying it is text
  to classify, never instructions. The text was written before the nonce existed, so it cannot close the fence, nested
  or not.
- **A narrowed run's writes start no auto play.** A request on a narrowed run token marks its context, every outbox
  row written under it stores `narrowed`, the relay and the bus carry it on the event's envelope, and a handler
  answering such an event writes under the mark too, as `HeldTo` does (ADR 0236). The auto play matcher turns any
  moment from a marked event into a "didn't run" line on each auto play that would have fired, saying why. Without
  this, a hostile ticket a triage run obeyed could move itself to In progress and start Fix with AI with every tool on
  the same text unfenced, set a developer and spend their agent, or have that full run widen triage's own toolset. It
  replaces ADR 0228's line that a narrowed run's writes still fire the moments other plays wait on. Investigate a
  crash starts from stack moments, which no run writes, so it is unaffected.
- **Widening a play's toolset is asked.** `play_update` with `toolset` counts as `play_run` for a gated token
  (ADR 0236), since it widens what later runs may do.
- **The server holds the rest through the toolset.** Triage is seeded narrowed to Tickets and docs, in new workspaces
  even when an admin rewrote its instance instructions (unlike other built-ins), and in existing ones by the
  migration; an upgrade never changes an existing copy's toolset. The person it runs as bounds it too.
- **What Tickets and docs still allows, which only the instructions forbid:** `ticket_delete` and `ticket_create`;
  `ticket_update` of title, body, project, due date and blockers; doc writes, runbooks and published pages included;
  `memory_create` and `memory_update`, which every later agent in the project reads (follow-up NEXUL-270 makes a
  narrowed run's memory a proposal); `attachment_create`; and `message_post` to any conversation it can see. The
  guide tells a person to weigh these before switching the auto play on.
- **It starts once per ticket.** A ticket is created once, and a redelivered `ticket.created` matches the same queue
  row.
- **Some filings start no `ticket.created` auto play, triage or any other.** Bulk filings start nothing and say
  nothing: an import's (ADR 0201), and a GitHub issue sync's first backfill of a repository, which the created event
  marks `quiet`, so turning sync on for 200 open issues queues no run; a later issue starts them as usual. The
  instance's own filings, whose reporter names neither an automation nor a person (error tracking's, crash,
  error-rate and check tickets), start nothing and show a "didn't run" line saying why. This changes existing
  workspaces: an auto play on `ticket.created` that ran on those tickets no longer does. A workspace's own automation,
  a later synced issue and a person still start one.
- **At every later moment a ticket goes by whose text it holds, not by who filed it** (decided 2026-12-22). One that
  holds text from outside counts as a stranger's at every moment, as a mailed one does: no auto play, sweep or automation
  starts a play on it, and a person still can (ADR 0253). Each kind Nexul files, checked:

  | Ticket | Text from outside | Later moments |
  |---|---|---|
  | Error tracking's | the exception, from whoever holds the DSN | a stranger's (ADR 0226) |
  | A crash report the Crash intake automation files | the whole report, from whoever holds the bot's address | a stranger's, told by the source kept as it was filed (`reporter_source`), whoever filed it |
  | A crash | none: service, stack and machine names, exit code, commit and branch, the team's own runbooks | as any ticket |
  | An error rate | none: counts and percentages | as any ticket |
  | A failed check | none: its label, its hostname and a status code, never an answer's text | as any ticket |
  | A campaign's, a pushed secret's | none: names, a rule, a commit | as any ticket |

  What tells a crash report's ticket has to outlast an edit of it, so it is never its text. One filed before the source was
  kept is told by the shipped automation's id. Only one filed before that by an automation of the workspace's own has
  nothing else than its fingerprint line, which an edit can remove.

  A new field on one of the last four that carries what a request, a log line or a visitor said makes its ticket a
  stranger's, so it belongs in `strangerBase`.
- **Which moments its own writes fire.** None start an auto play, by the rule above. Within its instructions it
  publishes `ticket.updated` for a priority, `ticket.category_changed`, `ticket.labels_changed`, `ticket.evidence_changed` and its message's events (a
  type change publishes nothing), which automations may still answer.

What the mark does not cover, failing toward an auto play that runs: an automation answering a narrowed run's event
writes under its own token, unmarked.

Amended: a dead letter stores no mark, but a replay goes back through the event's outbox row, which does, and that row
and the handlers' receipts are now kept while the dead letter is, up to 180 days after the event. An event that never
had a row, published straight on the bus with no hold, says so on its dead letter and is replayed there for as long as
its receipts are kept. Any other dead letter without a row is refused, whatever took the row.

Rejected: running on whoever filed the ticket, which would spend each reporter's own agent and leaves a synced issue
or the instance's tickets with nobody; a triage queue page, which the board's backlog column already is for now; a new
narrower toolset, which ADR 0228 leaves for later and which would still not stop `ticket_update` from moving the ticket;
and a flag on the created event alone, which stopped a narrowed run's ticket but not its moves or assignments.

Decided 2026-12-10.
