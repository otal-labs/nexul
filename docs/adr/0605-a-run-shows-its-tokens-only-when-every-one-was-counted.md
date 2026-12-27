# A run shows its tokens only when every one was counted

ADR 0245 and ADR 0272 left token counts out, because T3 Code's count could be partial and Nexul read none. T3 Code 0.1.17
sends `turnTokenUsage` on each `provider-turn.updated` event and in the thread's snapshot, with a status.

Decision: a run's count is stored when it ends, and only when it is every token up to the run's last reply. Anything less
leaves it blank, on every surface. A number that is sometimes short would be a guess, and nobody could tell which ones were.
The last reply is where the provider's own count stops. Claude makes one more call after it, to suggest the next message,
which T3 Code puts in the next turn or nowhere; it was a median of 5 percent of the turn in 20 turns, and 23 at most.

What a complete count takes, all of it:

- **Every provider turn of the run says `complete`.** That is every try of every T3 run the turn followed, the ones its own
  work woke included. `partial`, `unavailable`, no usage at all (an older T3 Code, protocol 1) and a local command's
  counters are blank.
- **The provider's own ledger is added.** T3's count is the main agent's alone. `otherUsage` is the growth of the provider's
  ledger less the main agent's count, so the two together are that growth: subagents, compaction and the small calls
  Claude makes by itself. Claude keeps such a ledger, so a Claude turn without `otherUsage` is blank: the main agent's count
  alone is usually short. For another provider it is needed only when the turn had a subagent or compacted its context.
- **The ledger's growth is all the run's.** It is measured from the last result of the turn before, not from this turn's start.
  What Claude spent in between is in it: a call after the reply, such as the next message it suggests, a background subagent's
  last work, and all of a turn that was stopped, since a stopped turn can end without a result and the ledger is restored when
  the session is resumed. On 0.1.17 about two in three Claude turns that followed another carried such tokens, and few first
  turns did. So a count stands only from its session's first turn on, or right after a turn the same run has already counted.
  Turns are placed by their number on their provider thread.
- **The turn carried on from left no background task going.** When such a task ends, Claude sends an empty result, also as a
  resumed session's first. T3 Code takes the ledger's new start from it and drops it, and the growth up to it is in no count.
  Each turn's end comes with the provider thread's `pendingBackgroundTasks`. A turn that left one keeps its own count, but a
  run continued after it is blank, and so is a run that such a task woke. So is one continued on a Claude older than 2.1.280,
  which starts its ledger at zero when a session is resumed.
- **No subagent of the run worked past its last turn, and no work was handed to a thread of its own.** Those tokens are counted
  elsewhere.
- **Nexul saw the turn from its start to its end.** After a dropped connection or a restart T3 can send a window of the thread
  that leaves out older subagents, hand-offs and compactions. A window that does not reach back to the turn's own message
  leaves it blank, as does a turn joined at a later run or ended without T3 Code's word.
- **T3 Code 0.1.17 or newer.** Before 0.1.14 a resumed Claude session counted its earlier turns again, and before 0.1.17 a late
  Codex report could count twice. Nothing in the count tells, so an older version's is not read.

How it is kept and shown:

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
  one the harness answered inside a longer turn of its own, such as a steer, has none. Nor has a Claude turn that carries on
  from the one before it, whose late calls its count holds; the run's total is right for the two together.
- **No model-call spans.** T3 Code reports counts per turn and no single model call, so there is nothing to build them from.
- **No money.** Nothing turns a count into a price, a rate or a currency.

Known limits: a run stopped or failed is mostly blank, because T3 Code calls its count partial. So is a Claude run that goes on
in a T3 thread used before, such as a ticket's second run, and one someone went on with inside T3 Code after it had ended.

Rejected: showing a partial count marked as such, which is the guess again; summing the delegated threads, which can run on
another machine; a rollup table, which the bounded index read does not need.

Decided 2026-12-27.
