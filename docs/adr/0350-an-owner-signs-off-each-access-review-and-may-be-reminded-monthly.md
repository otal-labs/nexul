# An Owner signs off each access review, and may be reminded of it monthly

Builds on ADRs 0247, 0282 and 0309.

The access review shows who holds what, but nothing said that anyone had looked. An auditor asks for a record that a
person reviewed access on a schedule, and nobody opens a page they are never reminded of.

Decision: the end of **Settings → Team → Review** records a sign-off, and holds a monthly reminder that ships off.

- **A sign-off is one row: who and when**, in `access_review_sign_offs`. No route edits or deletes one, and it holds the
  account's id with no foreign key, so it outlives the account. It changes nobody's access and does not store the rows
  that were on the page; what was removed is in the audit log, and so is the sign-off.
- **It is a person's decision**, so the use-case takes `identity.OwnDevice` (ADR 0309): a token, a run and an agent's
  sign-in are refused. So is changing the reminder, since an agent that could silence it could end the reviews.
- **The instance Owner's alone**, to make and to read. Someone who only holds `accounts:read` still reads the review, as
  before. An agent acting as the Owner reads the record with `account_list`'s `sign_offs`.
  The three events reach automations as `session.*` and `passkey.*` do, so who writes one can learn that a review was
  signed off, by whom and when.
- **The reminder is one switch for the instance.** The row in `access_review_reminder` is the switch and the receipt:
  none until an Owner turns it on, and `sent_through` is the start of the last month reminded of. Turned on, it starts
  with the next month.
- **A month starts on the 1st at 00:00 UTC.** The loop waits on one timer and on commits to that table, never polls.
  Marking the month and writing `access_review.due` are one transaction, so a restart announces nothing twice, and a
  server that was down for months announces only the current one.
- **The notifier tells the instance Owners** from that event, so who is an Owner is read when the month starts. Every
  month shares one subject, so a reminder still unread is lifted to the top, not doubled.

Not built: the review play the first version named. Its run would have to read every person's tokens over MCP, which
ADR 0282 left closed as a new exposure, and who may see that is not decided.

Decided 2026-12-22.
