# Chinese, Japanese and Korean text has a search index of its own

Extends ADR 0012 and ADR 0028. The full-text index splits text at spaces and punctuation, and these scripts write none between
words, so 登录超时问题 was one word to it: 登录 found the ticket and 超时 did not.

Decision: tickets, docs and notes each have a second FTS5 index (`tickets_fts_cjk`, `docs_fts_cjk`, `ticket_notes_fts_cjk`) that
holds only the items with such text, with each character a word. A run of them in a search is a phrase, so any part of a word
matches at any length, one character included. Everything else in those items is indexed as usual.

- **The first index and its answers stay as they were.** Its ranking counts how long and how many the other texts are, so one
  index for both would have moved Latin results wherever the two scripts meet. A search holding these scripts asks the second
  index alone, which has every item that can match. Any other search asks the first and then the second, whose further finds, such as `API` in
  调用API失败, come after.
- **An instance without such text pays nothing** but a look at each saved text: its second indexes are empty.
- **Two functions of the server's own, `has_cjk` and `cjk_spaced`, are called by the triggers.** SQLite can't split text into
  characters. A tool that writes a title or a text to the database without them is refused with "no such function"; reading
  needs neither.
- **The text is taken in one form** (NFKC), so half-width katakana and a Korean name decomposed by a Mac are found. A sentence's
  punctuation stands as a word nobody can type, so no phrase reaches across it.
- **What is matched by name only** (pull requests, stacks, channels, memories and the rest) and a public site's search follow the
  same rule in Go. Chat messages have no full-text search in any script.

Measured on 50,000 tickets of about 1 KB, half of them Chinese, with as many docs: the upgrade held the server 3.4 s and the
indexes took 60 MB beside 229 MB; a rare word answers in 1 ms and one in half of all tickets in 52 ms, as a Latin one does. All in
English, the upgrade took 0.4 s and searches what they did. An upgrade that would add 64 MB or more says so, and refuses to
start without the disk for it (ADR 0581).

Rejected: SQLite's trigram tokenizer, which can't match two characters, the usual length of a Chinese word, took 2.5 times the
space and 4 times as long to build; pairs of characters as words, 1.6 times the space and 2.8 times as long for answers that
were fast already; and a dictionary, which is a large dependency per language and still splits names wrongly.

Not covered: Thai, Lao, Khmer and Burmese, also written without spaces; simplified against traditional characters.

Decided 2026-12-25.
