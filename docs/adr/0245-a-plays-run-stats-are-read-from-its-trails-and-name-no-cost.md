# A play's run stats are read from its trails, and name no cost

A team letting plays run all day could not say how long a play takes or how often it fails. The feature asked for
minutes, model and tokens or cost per run, and a success rate and median duration on the play.

What Nexul observes: each run's trail (who, where, model, state, start and end), and, for automatic runs, the play
queue. It never sees a model bill; runs happen on a person's own paired computer under their own harness sign-in. T3
Code's newer protocol carries a per-turn token count marked partial, the older one none, and Nexul reads neither (ADR 0242
reached the same conclusion for the caps on automatic runs). So this is the time-and-outcome part of the feature:
nothing here names money or a token.

Decision:

- **Read, never stored.** `RunStats` is one SQL statement over the play's trails in the last 30 days, on
  `idx_play_trails_play`, giving a 7-day and a 30-day window: runs, succeeded, redone, failed, stopped, and the median
  start-to-end seconds of the runs that ended. No rollup table: the window is bounded by the index and the statement
  count does not grow with the runs (a guard test counts statements and asserts the plan). Deleting a trail removes it
  from the figures; nothing outlives it.
- **Which runs count.** Runs that reached a computer (`computer_id` set). A run refused before it ran, by a cap (ADR 0242) or
  with no computer ready, is a failed trail that says nothing about the play, so it is left out. Runs still going count in
  `runs` but in no outcome.
- **Succeeded is not finished.** A run succeeded when it ended done, a day has passed since, and the same play did not
  start on the same target within that day; one that did is **redone**. A rerun is what Nexul can see of someone not
  being satisfied: a person pressing the play again, a Fix PR with AI run on the next failed head (ADR 0223), a play
  looping on one target, which ADR 0242's loop breaker stops. A next run that a `schedule` or `doc.changed` auto
  play started is no redo: those come back to
  the same target by design, so counting them would show a healthy scheduled play near 0 percent. It is read from the
  run's started queue row through `idx_play_queue_trail`, inside the same statement. A done run that ended within the
  last day is neither succeeded nor redone yet: it counts in `runs` and stays out of the share until its day is over.
  It cannot know whether the work was right (the ticket's evidence, ADR 0225, and its lanes, ADR 0241, say that, per
  ticket and commit, not per run); a rerun for new work, such as reviewing a later push, reads as a redo; and a run
  nobody reran because people gave up reads as a success. Failed and stopped (interrupted) are the trail's own states,
  final when they happen. The share is of the runs whose outcome is settled.
- **Time is wall-clock.** Start to end, waiting on an answer included: it is what a person waited, and Nexul has no
  harness-side working time. The median is the middle ended run's (the lower one for an even count).
- **Who sees it: the narrowest reading.** Whoever can see the play, counting only the runs they could open (the same
  scope as the play's runs list: projects they open, and doc runs only where they may see the doc's thread). No figure
  per person: a per-person success rate about someone else is a management metric nobody asked for yet.
- **Surfaces.** `GET /api/workspaces/{ws}/plays/{id}/stats` returns both windows, so it needs no window parameter;
  `play_list` with `id` returns them as `run_stats`; the web shows them as a **Runs** section at the top of a play's
  unfolded row on the Agent page, keyed under the play's runs so a run's state change refetches them. The trail already
  shows its own duration and model; no event changes, since nothing new is recorded.

The cost: one indexed statement per read of a play. `play_list`'s description grows by its `run_stats` mention, paid for
by shortening the same description, so the advertised budget is unchanged.

Left for later: token counts, once Nexul reads T3 Code's per-turn usage and it stops being marked partial; per-ticket
and per-project rollups; flags on a run that runs long; the phone's figures.

Rejected: success as "ended done", which counts a run whose work was redone; success read from a ticket's evidence,
which is per ticket and commit and only for ticket runs; a stored rollup, which the bounded index read does not need; and
any figure in money.

Decided 2026-12-10. ADR 0605 adds the token counts.
