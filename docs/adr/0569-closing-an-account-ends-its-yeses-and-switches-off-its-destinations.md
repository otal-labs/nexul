# Closing an account ends its yeses and switches off its destinations

Amends ADR 0227 and ADR 0344.

Disabling an account stops what acts for the person: tokens, automations, queued runs, scheduled messages. Two things went
on. Their notification destinations, whose owner is whoever last pointed them somewhere, kept sending. And a yes to run a
goal's pieces counted for nothing while the account was closed but still stood, so every piece that came free meanwhile
started on the person's computer the moment the account was active again.

Decision: closing an account ends both, and opening it again brings neither back.

- **In the write that changes the account** (`endWhatActsForAccount`), whichever way it is closed: disabled, removed, or
  disabled because its sign-in moved to another account. The yeses, to a piece and standing, are deleted. The
  destinations are switched off and their queue is skipped, not deleted, since a team may rely on one.
- **A closed owner's destination is off whatever its row says.** Its reads, its queue and the relay ask the owner's
  account. That holds between the queue's read and the send too.
- **Accounts closed before this are held by the same reads**, so the upgrade rewrites and deletes nothing. The write runs
  again as an account comes back, which ends for good what such an account still had.
- **Whoever switches on a closed account's destination becomes its owner.** A destination sends what its owner may read
  (ADR 0227), and a closed account reads nothing. If the account is active again, its owner stays.
- **People hear of it.** The question that disables or removes an account, or moves its sign-in, names the destinations
  that stop where the asker holds `destinations:read`, and counts the others; `account_update` and `account_delete` answer
  the same as `destinations_off`. Everyone in the workspace who may read its destinations gets the notice a destination
  that failed too often already sends its owner. Nexul doesn't know who read a Slack channel, so that is the closest it
  gets to who relied on it.

At the upgrade nobody is told about destinations of accounts closed before: the list shows them off, and the upgrade notes
say so.

Rejected: pausing both until the account is back, which is how the yeses surprised their person; and a migration, which
would delete and rewrite rows that the reads already hold still.

Decided 2026-12-22.

Extended 2026-12-23: leaving one workspace ends the same yeses for its plays, and the access to Nexul the person gave its
stacks (ADR 0520), in the write that removes them. Their rules and private channel seats already ended there, so that coming
back starts from nothing.
