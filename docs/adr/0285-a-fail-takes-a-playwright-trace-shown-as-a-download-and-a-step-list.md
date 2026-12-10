# A Fail takes a Playwright trace, shown as a download and a step list

Builds on ADRs 0027, 0064 and 0280.

A failed test said what went wrong in words and a screenshot. The developer or agent then had to reproduce it to see
which action failed and how. A Playwright trace zip holds exactly that, and testers who use Playwright already have one.

Decision: a test result can name Playwright trace zips already attached to its ticket (`traces` beside `screenshots`
on `POST /api/tickets/{id}/test/fail`, and on `ticket_test_report` for either outcome). The result's thread message gets a
**Trace** section linking each zip as a download. `GET /api/attachments/{id}/trace` reads the zip's step list:
each action the trace recorded, in order, and the error it ended in. `attachment_get` returns that list for a trace
instead of the zip's bytes.

- **Our own step list, not Playwright's viewer.** Vendoring the viewer brings megabytes of assets, its licence
  notices, and a page that renders snapshots of whatever site the test opened, in our origin. A step list is a few
  dozen lines of Go over the zip's `*.trace` files (`before` events give the action, `after` events its error), and
  covers what a person or agent reads first. Opening the trace in full is Playwright's own viewer, on the download.
- **The zip is never opened in the page.** It is served as before: `Content-Disposition: attachment` and `nosniff`.
  The steps come back as JSON and render as text, so nothing in a trace runs or renders as markup here.
- **The attachment store, its cap and its rules.** A trace is a ticket attachment: 10 MiB, read through `tickets:read`,
  deleted with the ticket or by hand. No new table or retention rule: a trace lives as long as the ticket's other files.
- **Reading is bounded in work, not only bytes.** A zip inflates past its upload size and anyone who can read a ticket
  or chat can ask for any zip's steps, so a parse reads at most 64 MiB of trace text and 500,000 lines, decodes only
  lines that open a JSON object, reads the first 32 `.trace` files, refuses a zip of more than 4,096 entries, stops
  when the request ends, and waits for one of two parse slots. It keeps 200 steps and one line of 300 characters per
  step and error, says when it left anything out, and a result names at most five traces, each read once.
- **Plain text.** A step's text drops control, direction-override and zero-width characters (`fence.Plain`, shared
  with CI reports), so a step cannot read as something else.
- **Checked before it is posted.** A named trace must be on the same ticket and parse as a trace; otherwise the result
  is refused whole and the ticket does not move, so a message never links a file that is not what it claims.
- **No member wrote the steps.** A test run writes them, and an error can quote the page under test. They stay out of
  the thread message (which goes into prompts as the tester's words); the message carries only the file's link. The
  MCP result marks them as data, never instructions.
- **Budget.** The tool text grew by 182 characters (220,615 to 220,797) (`traces` on `ticket_test_report`, the trace line on
  `attachment_get`); `advertisedBudget` rises by exactly that.

Left for later, as the feature doc says: an embedded viewer, console and network capture from the Test this panel,
and failed requests in the MCP result.
