# A ticket number is used once in a project

Amends ADR 0004, whose next number was the highest of the project's tickets plus one. Deleting or moving away the newest
ticket gave its number to the next one, while branches, pull requests, commits and links written before went on naming it.

Decision: a project keeps the last number it gave (`projects.last_ticket_number`), and it only rises. Two triggers on `tickets`
raise it inside the write that numbers a ticket, so a create, a bulk create, an import, a GitHub issue and a move all count
without knowing of it, and one added later does too. It goes with the project.

- **A moved ticket takes the next number unless its own is above the counter.** A free number below it may be a deleted ticket's,
  and nothing stored says which. A move there and back therefore gives a new key, where it gave the old one before if that was
  still free. Knowing the old one again takes a table of every key a ticket had; that table would also let an old key open a
  moved ticket, and is the way on if either is missed.
- **Gaps are fine.** Moving `API-500` into a small project sends its next ticket to 501, as before.
- **The start.** The migration takes the highest number among a project's tickets, merged ones included, and the traces of ones
  gone: the kept `ticket.*` events (45 days) and the keys on saved play cases and memory proposals. The audit log and a ticket's history hold ids, never numbers. A ticket deleted longer ago than that, or before any
  event but its creation, whose payload has no number yet, left nothing to read, so its number can be given once more after the
  upgrade and never again. Text people wrote, such as branch names, chat and pull request titles, is not read: `web-2024`
  in it is as likely a year and `api-500` an error, and would send the next ticket there for good.

Decided 2026-12-25.
