# Priority labels become the priority field once, and stay

ADR 0246 added the priority field and converted nothing, so tickets a Linear import had labelled `priority:high` read as
having none, sorted last and were picked up last.

Decision: migration 0537 sets the field once, on upgrade, on every ticket still at no priority that carries
`priority:urgent`, `priority:high`, `priority:medium` or `priority:normal` (both Normal), or `priority:low`, in any
case; the highest wins. A ticket with a priority keeps it.

- **The labels stay.** Saved views, filters and automations name them. The field and the label can then disagree once
  someone changes one, which is the price; keeping them in step would make a label a second way to write the field.
- **Quiet, but in the history.** Each ticket gets one history row by the `upgrade` actor and its revision goes up, so a
  save that read it before is refused as after any change. `updated_at` doesn't move and no event is written: thousands of
  tickets would otherwise jump to the top of every list, and start automations, mail and pushes to GitHub.
- **A migration, not a background job.** It is one pass over the labels: 50,000 converted tickets took 1.4 seconds. The search trigger is dropped and put back around the update, since it re-indexed every description for nothing and took 4.
- **Crash intake's `high-priority` is left.** A workspace can rename that label, so its meaning is not ours to guess.

Rejected: a repeating sync of label to field, since a label added today is a person's or an automation's own; and
publishing `ticket.updated` per ticket, for the flood above.

Decided 2026-12-22.
