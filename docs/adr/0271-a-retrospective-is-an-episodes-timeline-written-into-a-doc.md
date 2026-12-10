# A retrospective is an episode's timeline written into a doc

After an outage the facts are already gathered, on the episode's page (ADR 0259), but the write-up starts from a blank
doc and often never happens.

Decision: a resolved episode's retrospective is its timeline, as `deploy.Service.EpisodeTimeline` reads it for the
person who asks, written once into an ordinary doc with empty sections for a person to fill: What happened, Why it
happened, What we change. No second gathering of the same facts, and no drafted narrative in this first version: the
drafting play and follow-up tickets proposed for approval, both in the feature's first version, are not built (see
"Not yet").

## Who reads what

A doc is read by everyone who can read its folder, so it may hold only lines every one of them could open at their
source. This is the rule a release's listed draft (ADR 0254) and crash tickets naming runbooks (ADR 0230) already
follow, and it runs through the same check: the doc is created first with no line in it, then every member of the
workspace who may read that doc is asked, once per source, whether they hold it.

- The stack's own lines (the deploy before it, deploys during it, errors first seen) need every reader to hold
  `stacks:read` on the stack, its rules included. The crash ticket and its comments need `tickets:read` in the
  project the ticket is in now. The episode's own opening, acknowledgement and recovery go in with either, as the
  page's header shows to readers of either.
- Play runs, the lesson proposed from the ticket and notification sends never go in: a run's readers turn on its
  play's rules, no agent reads a proposal until a person accepts it (ADR 0238), and a send is about a destination not
  every reader may see.
- It fails closed: a workspace past 200 members holds nothing checked, and a check that cannot read its rules answers
  no. The count of lines left out is the doc's first line and is in the answer.
- Ticket titles, comments, error titles and deploy refs are anyone's words. They sit in one `text` block made by
  `internal/platform/fence`, one line each, cut at 300 characters; only the episode page's and the ticket's links,
  built from ids, are markup. The doc title names the service and stack, which members and the repository wrote.

## One per episode, and the way back

The doc's id is kept on the episode's own row (migration 0236), as its acknowledgement is. A second press returns the
linked doc to a caller who may read it, and refuses one who may not without naming it. A doc in the trash, or deleted,
counts as none: the page stops linking it and the next press writes a new one, which a restore from the trash does not
undo. Linking is conditional on the link read at the start, so two presses at once link one doc and the loser's goes
to the trash.

## Who may write it

A person or agent who reads the stack (`stacks:read`) and may write docs where it goes (`docs:write`, asked by the docs
domain itself). It goes into the stack's project, the default folder unless one is named. A published folder is refused,
even to a publisher: its readers include anyone on the internet, whom no member check counts, so the raw timeline is
written privately, edited, and moved there by a person, which takes `docs:publish` (ADR 0255). An open episode is refused with its reason, and an instance
stack, which has no project, is refused too.

## Surfaces

`POST /api/stacks/{id}/episodes/{episode_id}/retrospective` (`folder_id` optional) answers 201 with a new doc, 200 with
the one written. Agents use `doc_create` with `episode_id`, rather than a new tool, and read the link on `stack_get`'s
episode as `retrospective_doc_id`, which only a reader of the doc gets. `stack.episode_retrospective_written` refetches
the episode's open pages and names no doc; a trashed or deleted doc's own frame refetches the page that linked it.
`doc_create`'s new parameter fits inside today's `advertisedBudget`.

## Not yet

- A built-in play that drafts the narrative from the timeline, seeded switched off; no computer is paired to verify a
  run against.
- Follow-up tickets proposed from "What we change" for a person to approve, an auto play on resolve, a recurring-cause
  view and a memory suggestion.

Rejected: a retrospective table copying the timeline, which goes stale and re-checks access per copied line; writing
every line the author can see, which would show a stranger's crash ticket to everyone who reads the folder; and
refusing to write while any reader lacks a source, which would make one locked-down member block every retrospective.
