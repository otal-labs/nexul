# Outliers rank what sets slow or failed work apart

Extends ADR 0155 and ADR 0596. Since ADR 0595 every finished request and tool call can be compared with the others, but
whoever asked why the instance was slow still read lines and guessed which field mattered.

Decision: `group: "outliers"` on the same read compares selected work with the rest, field by field, and ranks the fields by
how differently their values are spread. With `slower_than` the selected are the lines at least that slow, without it those at
warn or above. It takes the same filters, use-case and `logs:read`; the answers of the other reads are what they were.

- **Only finished work.** Both sides are lines with a `duration`. Any other line would differ by being another kind of line.
- **Like with like.** A tool call has a tool and an actor, a request a route and a status. When most slow work is tool calls and
  most work is requests, every one of those fields differs, and none more than the message. So the rest is weighed to the
  selected side's mix of the two before the fields are compared, and the mix itself is told apart, as `kinds`. A kind with
  fewer than 5 lines in the rest is left out, and the note says so.
- **The score** is the total variation distance between the two spreads: the share of the work that would have to change its
  value for the sides to agree. A line without the field has a value too, "absent".
- **Chance is left out value by value.** A value counts by itself only when a likelihood-ratio test (the G-test) over the two
  sample sizes finds more than chance; every other value joins one "other". That one rule drops long tails, small samples and
  fields that don't differ. The bar is high (10, where 2 is the usual one in twenty), because one read tests hundreds of values.
  The test is made within each kind and added up, or five tool calls would count for as much as the 900 requests beside them.
  Below 5 lines on a side nothing is ranked, and the answer says so and shows the lines.
- **What is left out.** What names one line (`request_id`, `trace_id`, `path`, `stack`, and any field with its own value on more
  than half of the lines that have it), how a line was logged (`sample_rate`, `suppressed`), and what the selection is made by:
  `duration` for slow work, and for failed work the message, level, status, outcome and error. Slow work keeps those, since that
  the slow ones fail is an answer. Secret-named and bookkeeping columns are never asked for, and every value passes the
  redaction and the cut of a line.
- **Weights.** A line counts for the `sample_rate` requests it stands for, or slow requests, which are all written, would be
  compared with a tenth of the quick ones. The test counts such lines at their effective number. `suppressed` can't be laid to
  any route, so it is ignored: in a flood the shares are those of the lines written.
- **Bounded reads.** Up to 1,000 selected lines, and up to 1,000 of the rest for each kind the selected have: one sample of the
  whole rest would hold hardly any tool call among an hour of quick requests. What has more is thinned to about 900 by a hash of
  each line's time, so the sample covers the window as evenly as its lines do, and asking again gives the same one. That is 4
  searches, or 5 when both kinds are selected. OpenObserve sums up the rest's mix, so `kinds` is the window's and not a sample's.
- **The way on is in the answer.** No filter finds lines by route or tool, so `examples` holds up to 5 with the winning value.

`duration` arrives as an integer of nanoseconds, but one sender's text in a column turns the whole column into text in
OpenObserve, and a plain comparison then finds nothing, so it is cast. A fraction turns the column into floats, which are read
as whole numbers.

Trade-offs: a cause made of two fields, such as one tool for one actor, shows as both and not as the pair. Lines are taken as
independent, so a burst of one client's calls counts as much as as many clients would. An error text with an id in it is nearly
unique and is left out. A failure is a line's level, so a refusal, written at info, is on the other side.

Rejected: `ORDER BY random()`, which OpenObserve at times answered with the newest lines; the newest 1,000, which lets one busy
minute decide; counting every field's values in SQL, one unbounded search for each; and a threshold on the score alone, which
three slow requests always pass.

Decided 2026-12-24.
