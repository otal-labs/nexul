# A retrospective is drafted by a run held to its doc, and a person approves each ticket

ADR 0271 writes an episode's timeline into a doc and leaves the narrative to a person. Its lines were chosen so that
every reader of the doc may open them. An agent drafting the narrative runs as the person who pressed, who may open far
more, so instructions alone would let a hidden ticket's text into the doc. And a stranger's comment sits in the timeline
it reads.

Decision: a built-in doc play, **Draft retrospective** (`draft-retrospective`), drafts What happened and Why it happened
in the doc, and calls `ticket_create` once for each item a person wrote under What we change.

- **The run is held to one doc.** A held-to list (ADR 0236) may carry `doc:<id>`. The MCP adapter serves a call made
  under one only `doc_get` and `doc_update` of that doc and `ticket_create`, each with a named set of arguments: edits to
  the text, never the whole body, a move, an archive or an unlock. No resource, ticket or memory is served, so the run
  cannot read what a reader of the doc could not. The entry rides the list that is already on trails, tokens and events,
  so an answered or continued run keeps it and no column was added. It is held to the doc's project too (ADR 0249).
- **A person approves each ticket.** The same list holds `ticket_create`, so every call waits in the starter's Inbox with
  its exact arguments, and one call files one ticket. No second kind of proposal, page or table: this is the approval
  gate. A denied call is not made; an unanswered one expires.
- **Blocked by the crash ticket.** `ticket_create` takes `blocker_ids`, resolved before anything is created, so the
  blocker is on the card the person approves rather than in a second call with a second approval. The run reads the
  crash ticket from the doc's own header, where it is only when every reader may open it.
- **Its text is fenced**, no memory is named to it, and the play is narrowed to Tickets and docs even under instance
  instructions an admin rewrote.
- **Refused before it spends a turn** on a doc that is no episode's retrospective, a locked one, one anyone can
  open (a published folder or a live share link), or for someone who cannot write it. A doc made public while the run
  works refuses its save, as it refuses a notes run's (ADR 0342), and the draft goes in the run's reply. Its doc is not locked as it starts (ADR 0107): writing it is its job.
- **Ships switched off, with no auto play**, in new workspaces and, by a migration that only adds the row and two partial
  indexes, in existing ones. The button is on the episode's page; the doc's Plays menu leaves it out.

What this does not stop: the run has a shell and its computer's full token (ADR 0228), and a checkout of the project. The
instructions keep it off them. That a proposal carries the blocker rests on the instructions and on the person reading
the card. A copy of the play is an ordinary play a person wrote, held to nothing.

Rejected: a table of proposed tickets with its own page (the approval gate already shows a call and runs it once); a
toolset of its own (toolsets are a person's choice on any play, and this hold names a doc); and holding the run to the
project alone, which would let it read tickets and docs some readers cannot.

Decided 2026-12-22.
