# A noisy log window is read as patterns

Extends ADR 0155. A read of the instance's logs answers with lines, at most 500 a page, so whoever debugged a busy hour
paged through thousands of lines that differ in an id to learn which five messages they were.

Decision: `group: "patterns"` on the same read answers with the distinct messages of the window, the parts that vary
masked, and how many lines each stands for. It takes the same filters, use-case and `logs:read`; without it the answer is
what it was.

- **OpenObserve counts, Nexul masks.** One search groups the window by message, level, source and error with a count and
  the first and last time, the 1,000 most frequent first. Nexul masks and merges those rows. No line is fetched, whatever
  the window's size.
- **The error is part of the pattern.** Most of Nexul's own messages are constant and say little without their error, so the
  pattern is the masked message with the masked error, and each is compared by itself: a long equal message never carries two
  different errors into one pattern. The error is the line's `error` or `err`, or its `exception_message`, where the log
  bridge puts an attribute whose value is an error.
- **Masks, then one careful merge.** A pass over the message's first line masks values by their shape. The names in a JSON
  object stay, since nothing else tells one object from another. What still differs is merged when source, level, word count
  and first word are the same and 60% of the words are equal, a real word among them, message and error each. Differing words
  show as `<*>`. The most frequent one seeds the pattern, and later ones are compared with what the merges left of it, so a
  pattern can't drift.
- **Secrets are redacted before anything is masked.** A mask over part of a token would hide its shape from the redaction.
  The placeholder of a redacted secret then counts as one more mask.
- **A pattern says how to find its lines.** `text` is its longest stretch without a mask, checked against every message it
  was made from, because a masked pattern matches nothing.
- **What is left out is said.** `lines` has the lines that matched and the lines the patterns cover.

Patterns are worked out as they are read and stored nowhere, so the masking can improve. The fingerprints of error groups
are stored and must never move, so the two share no code.

Trade-offs: the limit counts messages before they are masked, so 3,000 lines that each name another id fill it, and the
pattern then counts too few of them; `lines` shows that, and a narrower window answers it. Two constant messages one word
apart can merge, and so can two causes of one error; the `<*>` says so. Two JSON messages with the same names are one pattern
whatever their values say.

A browser's message is cut at 2,000 characters when it is written, as a runner's is, so 1,000 of them fit in one answer. An
answer over 32 MB is refused, and the refusal says to narrow the read.

Rejected: masking in the search's SQL, which leaves Nexul one message of each group and so no way to check that `text`
finds the rest; cutting messages in the search, before the redaction, which would leave half a token without the shape
it is known by; fetching a sample of lines, which counts nothing; and a tool of its own, for what one field says.

Decided 2026-12-24.
