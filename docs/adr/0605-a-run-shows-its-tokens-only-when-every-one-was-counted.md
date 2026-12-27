# A run shows its tokens only when every one was counted

ADR 0245 and ADR 0272 left token counts out, because T3 Code's count could be partial and Nexul read none. T3 Code 0.1.17
sends `turnTokenUsage` on each `provider-turn.updated` event and in the thread's snapshot, with a status.

Decision: a run's count is stored when it ends, and only when it is every token the run used. Anything less leaves it
blank, on every surface. A number that is sometimes short would be a guess, and nobody could tell which ones were.

What a complete count takes, all of it:

- **Every provider turn of the run says `complete`.** That is every try of every T3 run the turn followed, the ones its own
  work woke included. `partial`, `unavailable`, no usage at all (an older T3 Code, protocol 1) and a local command's
  counters are blank.
- **The provider's own ledger is added.** T3's count is the main agent's alone. `otherUsage` is the growth of the provider's
  ledger over the turn less the main agent's count, so the two together are exactly that growth: subagents, compaction and
  the small calls Claude Code makes by itself. Claude keeps such a ledger, so a Claude turn without `otherUsage` is blank:
  the main agent's count alone is usually short. For another provider it is needed only when the turn had a subagent or
  compacted its context.
- **No subagent worked across the turn's start or end,** since the ledger puts its tokens in whichever turn is under way.
- **No work was handed to a thread of its own.** A delegated task's tokens are counted there, not here.
- **Nexul saw the turn from its start to its end.** One it joined at a later run after a restart is blank, and so is one that
  ended without T3 Code's word.

- **Kept per turn, in one column.** `play_trails.usage` is JSON: each turn's start, end and count, and the total once the run
  ended with every turn counted. A run from before is NULL; continued, it gets a turn without a count, so its total stays
  blank rather than leaving the old turns out. A turn that never reached the computer is not kept.
- **Input includes the cached part.** The cached part is its own number, absent when `otherUsage` holds input, because T3 Code
  does not split that.
- **Surfaces.** The trail on the web and the phone, `trail_list`, `play.run_finished` and the live frame carry `usage`, absent
  when unknown. `RunStats` stays one statement and gives `counted_runs`, `total_tokens` and `median_tokens`; the total
  always reads with the number of runs it is of.
- **Traces.** The run's span and each turn's carry `gen_ai.usage.input_tokens`, `gen_ai.usage.output_tokens` and
  `gen_ai.usage.cache_read.input_tokens`, absent when unknown and never zero. A trace's turn starts at a person's message, so
  one the harness answered inside a longer turn of its own, such as a steer, has none.
- **No model-call spans.** T3 Code reports counts per turn and no single model call, so there is nothing to build them from.
- **No money.** Nothing turns a count into a price, a rate or a currency.

Known limits: a run stopped or failed is mostly blank, because T3 Code calls its count partial. So is a run someone went on
with inside T3 Code after it had ended.

Rejected: showing a partial count marked as such, which is the guess again; summing the delegated threads, which can run on
another machine; a rollup table, which the bounded index read does not need.

Decided 2026-12-27.
