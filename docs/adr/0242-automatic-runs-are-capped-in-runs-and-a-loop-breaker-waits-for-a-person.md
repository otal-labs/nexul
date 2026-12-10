# Automatic runs are capped in runs, and a loop breaker waits for a person

Amends ADR 0214 ("the daily cap goes") and answers ADR 0223's "a stop after N failed fixes is left to the spend caps".

Auto plays, sweeps and automations' runPlay can start runs all night. A play that loops on one ticket, or a schedule
that matches more tickets than anyone meant, spends a person's agent turns with nobody watching, and since ADR 0214 the
only brake is each computer's runs at once.

What "spend" can mean here: Nexul never sees a model bill. Runs happen on a person's own paired computer under their own
harness sign-in. The server observes runs started, how each ended and with which error, and how long it took. T3 Code's
newer protocol carries a per-turn token count marked partial, the older one none, and Nexul reads neither; a cap on a
number that is sometimes missing and sometimes partial would be a guess. So caps count runs started, and nothing in
Nexul names a price, a currency or a cost.

Decision:

- **Two caps per workspace, both off until someone sets them.** `auto_run_caps` holds `monthly_runs` (automatic runs the
  workspace may start in a calendar month, UTC) and `breaker_runs` (the loop breaker); 0 or no row is off, so an upgrade
  changes no play. Setting them needs `workspaces:write`, through Agent, Limits, `PATCH /api/plays/caps` or
  `workspace_update` `auto_run_caps`; reading them needs `autoplays:read`, and `workspace_list` with an id returns them
  with this month's count.
- **Counted where runs start.** Every automatic run starts at the front of the play queue, so the check sits there, after
  the run's other checks and before its computer is picked. An automation's token is refused by the routes and tools
  that start or continue a run directly (`play_run`, `trail_update` `continue`), and its `@Agent` mention starts no
  turn: an automation queues a play with `runPlay`, or it would pass both limits. "Started" is a `play_queue` row in status `started`; the
  monthly count reads those since the 1st through a partial index. Runs a person starts are never counted or capped.
- **Fail closed.** A read of the caps or the breaker that fails leaves the run queued, to be tried on the next pass,
  never started.
- **A refused run is visible.** It becomes a didn't-run with a failed trail whose reason names the cap and how to lift
  it, so the ticket's thread shows it and the person whose computer it would have used is told, as for any run that
  could not start. Whoever last set the caps is told once at 80 percent of the month and once at the cap
  (`auto_play.cap_crossed`, an inbox notice), when the count first reaches or passes each, so a cap lowered below the
  month's count still says so; the share already told is kept on the caps row. Someone who may no longer change the
  workspace's settings leaves the notice to the instance's Owners.
- **The loop breaker is per play and target.** With `breaker_runs` N set, a play that already started N automatic runs on
  one ticket, doc or stack in 24 hours, or whose last two automatic runs there failed with the same error (compared without numbers and without anything from
  " (" on, which carry ids and a usage limit's reset time), trips its
  breaker (`play_breakers`, `auto_play.breaker_tripped`). A tripped breaker refuses every further automatic run of that
  play there, past the 24 hours, until a person resets it: the ticket's developer or an `autoplays:write` holder, from
  the rail's Plays section, `POST /api/plays/breakers/{id}/reset` or `trail_update` `reset_breaker`
  (`auto_play.breaker_reset`). Counting starts again from the reset. Switching the breaker off un-trips every breaker in
  the workspace in the same write, so none shows as stopping runs, and switching it on again starts from no trip. A person who starts that play there by hand is told
  in the thread, in a toast and in `play_run`'s `notice`, and the run goes ahead.
- **A run already going is never stopped.** A cap or a breaker only decides whether the next automatic run starts.

The cost: one primary-key read per automatic run at the front of the queue, plus, with a cap set, one indexed count of
the month's started runs and, with the breaker on, a read of the target's breaker, a count and the two newest runs of
that play on the target. The MCP surface grows by about 610 characters (`auto_run_caps` on `workspace_update` and
`workspace_list`, `reset_breaker` on `trail_update`), and the advertised budget moves to 216,216, just above the new size.

A run's own token acts as the person it runs on, often the ticket's developer, so a run can reset its own breaker over
MCP; Nexul cannot tell a run from a person yet. So, with approval gates (ADR 0236), a reset with `trail_update`
`reset_breaker` and a change with `workspace_update` `auto_run_caps` are always asked for a token with any ask-first tool.

Left for later: the token counts on the trail that the feature's first version asked for, until Nexul reads T3 Code's
per-turn usage and it stops being marked partial.

Rejected: caps in tokens or money, for the reasons above; a cap per project, play or person (later, once a workspace's
cap is in use); stopping a run mid-turn at the cap, which would leave a half-pushed branch; a breaker that lifts itself
after a day, which lets a loop resume overnight; and counting a run that was refused toward the breaker, which would
keep a breaker tripped by its own refusals.

Decided 2026-12-10.
