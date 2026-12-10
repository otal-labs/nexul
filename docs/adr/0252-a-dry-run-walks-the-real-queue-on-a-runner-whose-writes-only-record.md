# A dry run walks the real queue on a runner whose writes only record

Teams leave an auto play switched off because they cannot see what it would do. A preview is only worth having if it
says what a real run would do under every rule that decides a run: its conditions, its moment, its once-within window,
who it runs on and whether they may, the workspace's monthly cap and loop breaker (ADR 0242), where it would land
(ADR 0165), and the ask-first tools its token would wait on (ADR 0236). A second copy of those rules would drift from
the first the next time one changes.

Decision: a dry run of a ticket play's auto play calls the same code a real run goes through: `matchOne` and `offer` (a
schedule's `Sweep`), then `dispatchItem`, `checkCaps` and `launch`. It calls them on `Runner.dry`, a runner built for that
one dry run whose ports that read are the real ones and whose ports that write, send or start are recorders.

- **One seam, every write.** `dry_seam.go` swaps the queue, trails and plays repos for wrappers that hold back each write
  (and refuse the play writes no step makes), the threads port for one that opens and posts nothing, the turn runner
  for one that keeps the turn request and ends it at once, and the harness resolver for pairing's `PreviewRun`, which
  says where a run would land from what Nexul last heard without asking any computer. The live hub, doc locks, rounds
  and interview answers are left unset, and every caller already skips them when unset. Nothing a dry run does
  publishes an event, writes an outbox row, posts to a thread, mints a token or reaches a computer.
- **Guarded twice.** An integration test on real SQLite counts queue rows, trails, breakers, outbox rows, started runs,
  thread posts and turns before and after a dry run that would start one run and be refused the next by the cap, and
  fails on any difference. A second test calls every method of the shared repo ports that is not on a named list of
  reads on the dry wrapper over a store that panics when reached, so a write method added to a port later fails until
  the dry wrapper holds it back.
- **It answers as if its writes were saved.** The month's count adds the runs the dry run itself started, so a cap it
  reaches part way through says so for the rest, a breaker it would trip reads as tripped, a lock its first start holds
  makes the next match wait as one at a time, and a trail insert counts its starts on a computer as the store's insert
  counts saved ones, so a full computer makes the next match wait and its line says the test's own earlier match fills
  it. The pick itself is pairing's preview, which sees only saved runs: a person with a second computer would have the
  next match start there, which the test reports as a wait.
- **The auto play under test is switched on** for the dry run, and may be unsaved: the editor sends the edit, and
  `play_update` `dry_run` lays its `update_auto_plays` changes over the saved ones. It is checked as a save would check
  it.
- **"Now" stands in for the moment.** A test asks which tickets the rule would take as they stand: a moment's own
  condition (unblocked, in the stage) is read from the ticket, and the person who would cause the moment is the caller.
  So it says nothing about a narrowed run's writes (ADR 0228's mark on events), which is a property of an event, not of a
  ticket.
- **The approval gate is read, not copied.** `pairing.OwnTokenRun`, which decides whether a run goes on its computer's
  own token or one minted for it, and `auth.Service.RunAskTools`, the list a run token is minted with, are the functions
  the real start calls; the dry run reads the computer token's list or that list.
- **Bounded.** The first 20 matches are walked through the queue and launch; the rest only say they match, and the
  answer lists at most 200 tickets. The workspace's tickets are read once, one batch per project, a schedule's sweep
  included, and a review play's pull request heads are not asked of the git host: its prompt says it would check them.
  Tickets in projects the caller cannot open are never checked; the answer says only whether there were any, since a
  count would let someone test conditions to learn what those projects hold. It needs `autoplays:write`, as editing
  the auto play does.
- **What a run is handed** is the play's part of its prompt, composed by the agent package's own composer from the turn
  request the launch built: instructions, link blocks and memories. Nexul's intro, footer and the target line are the
  same for every turn and left out. The launch reads them as the run's person, so the prompt and the ask-first tools
  show only when the caller is that person; anyone else is told who the run would go out as and where. Rebuilding the
  prompt from the caller's reads would show a prompt the real run never gets.
- **A dry run asks nobody.** `play_update` with `add_auto_plays` or `update_auto_plays` counts as `play_run` for a token
  with ask-first tools (ADR 0236); with `dry_run` it counts as nothing, since it refuses every field that would save
  and starts nothing, so an agent can test a rule it wrote without waiting on its person.
- `play_update`'s `dry_run` adds 59 characters to `tools/list` after cutting a sentence of `play_update` that
  `enabled` and `play_delete` already say; the budget moves from 216,986 to 216,992, just above the new size.

Not in this decision: replaying a real event through an automation's handler. A handler is code of its own on the
automations host, and the brief that the dry run sends nothing out cannot be kept by recording `fetch` and the API
alone while the handler can open a socket or start a process. That needs a worker with no network of its own first.
Doc and stack plays' auto plays, which match docs and stacks, not tickets, come later too.

Rejected: a separate preview function per rule (the drift above); running the real path inside a database transaction
rolled back at the end, which would still have reached computers, threads, the live hub and the agent, and held the
single writer for the whole walk; and a `dryRun` flag threaded through the queue's functions, which every later write
would have to remember to check.

Decided 2026-12-10.
