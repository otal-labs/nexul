# A visual check's pictures are handed over, and a person approves the baseline

Builds on ADRs 0027, 0251, 0309 and 0371.

A change that passes its tests can still move a button at 768 pixels. Nothing on a ticket showed what a page looked like
before and after.

Decision: a project lists up to 20 pages. Whoever tests a ticket's preview hands over a PNG of each at 768, 1024 and 1440
pixels, and the server compares it with the picture a person last approved for that page and width, the baseline
(migration 0390, four new tables; no existing row changes).

- **The server takes no pictures.** It has no browser, and one on the server or the runner is a dependency every install
  would carry. A play's run already opens the preview and takes screenshots; a person can upload one. So the check stores
  and compares, and a page nobody pictured shows as missing instead of as fine.
- **Off until a page is listed.** With none, no ticket shows a tab and no run is asked for a picture. `ticket_get` says how
  to hand one over only when there are pages, so other projects pay no tokens for it.
- **Pictures have a table of their own, not `attachments`.** Old ones must go by themselves, and a query that deletes from
  `attachments` could reach a file someone uploaded. An agent hands over through `attachment_create` with `visual_page`,
  which stores the check's picture and leaves no attachment. They are served as attachments' images are, to whoever may
  read the project's tickets.
- **A picture is a stranger's bytes.** PNG only, 4 MiB, and 8 million pixels read from the header before anything is
  decoded; 16-bit files are refused; one is decoded at a time on the server. Go's own decoder does it, so there is no new
  dependency.
- **What is stored is what was compared.** A browser plays an animated PNG and applies a colour profile, which Go's decoder
  skips, so a file could read as the approved picture and show another. Only `IHDR`, `PLTE`, `tRNS`, `IDAT` and `IEND` are
  kept, before the picture is decoded, hashed or stored.
- **Equal pixels are one picture.** The hash is of the decoded pixels, so the same page compressed another way is the same.
  Any other difference counts, however small. A tolerance would be a guess until people have used it.
- **The browser marks the differences** by blending the two pictures; the server only counts them.
- **Approving and undoing are a person's**, so they take `identity.OwnDevice` and `tickets:write`, as passing a test does.
  No new permission. The request names the picture and the baseline on screen, and is refused when either was replaced.
- **A baseline is the project's, not the branch's.** Approving on one ticket changes what every other ticket is compared
  with, before the change merges. The page then shows as different on tickets that lack the change. So the row says it beside
  Approve, names the baseline's ticket and person, asks once more before replacing the baseline of another ticket that has
  not merged, and offers the undo on every ticket.
- **What goes, and when.** A ticket keeps the newest picture per page and width for 30 days; a project's pictures
  weigh 512 MiB together, each once and baselines included: its tickets' oldest go first, then approvals already replaced,
  never a current baseline; the last three approvals per page and width stay otherwise, so undo works; a page taken off the
  list keeps its baselines for 30 days. A picture nothing points to is deleted.
- **A renamed page is a new page.** The list is paths, and telling a rename from a replacement would be a guess that could
  carry a baseline to the wrong page.
- **There is no Reject.** Fail on the ticket already sends it back with a reason.

One topic, `visual_check.changed`, covers the page list, a picture, an approval and an undo. `project_get`,
`project_update`, `ticket_get`, `attachment_create` and `attachment_get` carry the rest; their text raises
`advertisedBudget` by its own cost, 335.

Left for later: light and dark and touch runs, widths of a project's own, masks for moving parts, component baselines, a
tolerance, and the phone app.

Decided 2026-12-22.
