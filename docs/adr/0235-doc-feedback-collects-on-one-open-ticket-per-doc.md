# Doc feedback collects on one open ticket per doc

A member who finds a wrong doc had two choices: write a ticket by hand, or message someone. Most did neither, and a
wrong doc stayed wrong. A report from the doc page, or from an agent reading it, should reach the board in one step,
without turning every click into a ticket.

Decision: **Report a problem** in a doc's menu, `POST /api/tickets/doc-feedback` and `ticket_create` with
`feedback: true` all call one use-case, `tickets.Service.ReportDoc`.

- **Members only.** The reporter must be able to read the doc (the existing `SourceDocs` seam, which now also names
  the doc's project) and hold `tickets:write` in that project. Reading the doc alone is not enough, so a role that may
  read docs but not file tickets files nothing. Reports from anonymous readers of published pages wait for public
  docs (feature 27), and they would need their own rate caps, mention stripping and reporter kind.
- **The doc's project.** The ticket goes on the board of the project that owns the doc, as that project's first
  ticket type. If that type is `bug`, its origin is marked unknown, since a report has no ticket it was found in.
- **One open ticket per doc.** A report looks for the doc's oldest ticket labelled `doc-feedback` that is not in a
  done-stage column (`tickets.doc_id` is indexed). If it finds one, the report goes on that ticket's thread as a
  message from the reporter. Otherwise it opens a new ticket: labelled `doc-feedback` in the same write, `doc_id` set,
  and the report as its body. Reports are serialized in the process, so two at once cannot open two tickets. Moving
  the ticket to a done column closes the loop, and the next report opens a fresh one.
- **The passage, not the doc.** A report can quote a passage, prefilled in the web dialog from the text selected in
  the doc body. It goes into the ticket as a blockquote above the report. The ticket's title is the reporter's first
  line, never the doc's title, because a ticket reader may be denied the doc by a doc rule. The ticket's doc chip
  already reads the doc through its own permission check, so such a reader sees "Linked doc" and nothing else.
- **Caps.** 4000 characters for the report and 2000 for the passage, checked in the use-case and mirrored in the
  dialog.
- **Nothing new starts by itself.** The ticket is the reporter's own ticket (reporter `user`, or `user:mcp` through
  MCP), so "ticket created" auto plays treat it as they treat any ticket that member files by hand. It lands in the
  project's first column, never in progress.

The `feedback` parameter adds 181 characters to tools/list, and `advertisedBudget` rises by the 177 it lacked.

Later: public reports, a report count on the card, notifying the doc's watchers, and an auto play that runs Update
doc via AI on `doc-feedback` tickets.
