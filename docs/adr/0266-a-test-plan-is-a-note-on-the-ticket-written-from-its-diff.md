# A test plan is a note on the ticket, written from its diff

Tickets reach Testing with a thin "How to verify" section, or none, and the tester invents steps from the diff. Writing
a good plan takes as long as running it, so it gets skipped.

Decision: every workspace gets a built-in ticket play, **Plan tests with AI** (`plan-tests-with-ai`), shown on a ticket
in a Testing column. A run reads the ticket, its doc and the diff of each open linked pull request at its head commit,
and posts the plan as one note on the ticket, `test-plan.md`.

- **A note, not a doc, the body or a new table.** The tester is already on the ticket, Test with AI already reads its
  thread with `message_list`, and a note keeps a plan per run beside the commits it was written for. The body is the
  spec a person owns, with its acceptance criteria and definition of done; a play that rewrote it would overwrite a
  person's edits, and `ticket_update` says to change it only when a person asks. A doc would outlive the ticket but sit
  one click away from where testing happens. Per-case results need a table; plain steps do not.
- **Its shape is one to report against.** A first line naming the pull requests and heads it read, then preconditions,
  then one numbered section per acceptance criterion with `- [ ] action → expected result` steps, then edge cases the
  diff touches. `ticket_test_report`'s `checked` takes one line per criterion, so the numbering lines up. Test with AI reads the
  ticket's thread, so it sees the plan; its text is unchanged, since changing a built-in's text means rewriting
  existing copies, which an upgrade never does.
- **Nobody's edit is overwritten.** The run never edits the ticket or an earlier note. A person who wants a different
  plan posts their own note or runs the play again, which posts a new plan; neither changes an earlier one.
- **It reads, it does not run the app.** Running the app needs a deploy target and costs time; the diff and the
  ticket's test target are enough to plan. Exploring the branch preview is later.
- **Pressed only.** It has no auto play, so it spends nobody's agent until someone presses it. Running it as a ticket
  enters Testing is later, and would go through the auto play matcher like every other auto play, mailed tickets
  included.
- **What the server holds, and what it does not.** The ticket's text may be a stranger's (a synced issue) and a diff
  may be an outside contributor's, so the run is handed the title and body inside the per-prompt nonce fence (ADR
  0250), capped at 8,000 characters, as text to plan tests for, and the play is seeded narrowed to **Tickets and
  docs**, even under instance instructions an admin rewrote. Nothing a narrowed run writes starts an auto play. Its
  open pull requests are named with their heads the way Review with AI's are, and it reads each diff with git in its
  checkout, since no Nexul tool hands out a diff. That means the run uses the presser's computer's shell, checkout and
  git sign-in, and no toolset narrows those: press it on an outside contributor's pull request only as you would
  review that code yourself. A plan written from such a pull request carries its author's influence, so a person reads
  it before Test with AI runs on the ticket.
- **Existing workspaces get it by migration**, under the next free label, as Triage did; an upgrade never changes an
  existing play's toolset or text.

What Tickets and docs still allows, which only the instructions forbid: recording a test result with
`ticket_test_report`, where a pass moves the ticket to done; deleting or filing tickets; editing a ticket's fields; doc
and memory writes; attachments; and posting to any conversation it can see.

Rejected: writing the plan into the ticket body under a heading, which would overwrite a person's text on a rerun and
needs body edits the play otherwise never makes; a plan doc linked to the ticket; and a template people add instead of
a seeded play, which leaves the play where nobody finds it.

Decided 2026-12-10.
