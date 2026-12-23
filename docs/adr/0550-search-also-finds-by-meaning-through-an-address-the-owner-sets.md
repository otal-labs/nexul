# Search also finds by meaning, through an address the Owner sets

Settles NEXUL-577. Supersedes ADR 0012 in part, and builds on ADR 0028, ADR 0140, ADR 0309 and ADR 0329.

Search matched the words typed, so a question in other words found nothing. Finding by meaning needs a model that turns
text into vectors, and Nexul ships none: the Owner names an address that speaks the OpenAI embeddings format, their own
(Ollama) or a paid one. It is off until they do, and the card says that ticket and doc text, and what people and their
agents search for, go there. Secrets are masked first, as in logs. Setting, testing and removing it take the Owner on their own device.

Decision:

- **Words first, meaning after.** Word matches keep their order; at most ten tickets and ten docs that hold none of the
  words follow, the closest first. `ticket_list` and `doc_list` mark each `by_meaning` and leave them out of `total`, so 0 still
  says that nothing holds the words; `has_more` pages on into them. The triage play is told that such a row is no
  duplicate by itself. The browser asks twice:
  the first answer never waits on the address or on a vector, the second brings the rest. Everything else waits one second
  at most, once: a search that waits in vain marks the address slow, and nobody waits on it until it answers in time
  again. After a failure no search asks for 30 seconds.
- **Access is in the statement that reads the vectors.** The same conditions that page a list pick the vectors compared,
  and the closest are chosen among those alone. Picking the closest of everything and filtering after would let the
  number of results tell of a hidden item. What counts as close is read off the same visible items, and no score leaves
  the server.
- **Two reads of the vectors at once.** On a large index each holds one of the eight connections the server shares for a
  tenth of a second. With 20 searches a second over 25,000 tickets, another read's 95th percentile was 1,040 ms without
  the limit, 197 ms with it and 177 ms with word search alone. A search that gets no turn in the time it may wait answers
  by words.
- **Triggers, not an event consumer, keep the index to the text.** A changed, archived, trashed or deleted item loses its
  vectors in the write that changes it, and is queued if it still has a text to find. A consumer would leave a moment, or
  a dead letter, in which an old text is still found. Vectors made of a text that changed while it was away are not
  stored, and a refusal of a text that changed is dropped: both writes compare the text.
- **One generation at a time.** Saving another address or model drops every vector, and queues every item, in the same
  write; vectors and searches name their generation, and only equal ones compare. Until the new index fills, search finds
  words. The same address and model keep what they made, so a new key costs nothing.
- **A paced fill.** Batches of eight items, one request at a time, with a pause as long as the batch took. A failure
  backs off from 5 seconds to 5 minutes and says why on the card. A text the address refuses on its own is set aside until
  it changes.

## Size

Measured on the running server held to four cores, with 18,095 tickets and 2,031 docs of about 2,500 characters, two
vectors each: ten times an estimated 2,000 items on a busy instance today.

| Search | Off | On, first answer | On, with meaning |
| --- | --- | --- | --- |
| Two words | 46 ms | 37 to 42 ms | 209 to 296 ms |
| A question of eight words | 111 ms | 92 to 98 ms | 271 to 279 ms |

Reading and comparing 40,000 vectors alone, by the size of a vector at one byte a number:

| Numbers | Time | On disk |
| --- | --- | --- |
| 512 | 90 ms | 26 MB |
| 768 | 94 ms | 39 MB |
| 1,024 | 126 ms | 78 MB |
| 1,536 | 130 ms | 78 MB |

So a vector keeps its first **768** numbers, one byte each, and a longer one is cut. Models trained to be cut lose little;
an old one that was not loses some quality, never correctness. An item has at most **16** vectors of 1,500 characters, and
the index holds **50,000**; what is past either limit is found by its words, and the card says when the index is full. In a full index an item whose text changes keeps its room,
ahead of the items that never had one, and gets more only from what is left: its text past that is found by its words.
Tests hold all three numbers; raising one needs this measurement again.

## Considered Options

- **A vector extension for SQLite.** Rejected: it needs C, and the server is built without it.
- **The comparison as an SQL function in Go.** Measured: twice as slow as reading the rows into Go.
- **Vectors kept in memory.** Four times faster to compare, but a second copy to keep in step with every write and
  every deletion, which is the promise hardest to keep here.
- **One blended ranking.** Rejected for now: the order of word matches would move while someone types.

## Consequences

- An item being edited is found by its words alone until 30 seconds after the last change.
- A question that has nothing to do with anything still brings its nearest items: models differ too much for one line
  that says "unrelated".
- An archived workspace's items are sent too; no search finds them there.

The marks add about 230 characters to `tools/list`, which raises its budget by that.

Decided: 2026-12-23
