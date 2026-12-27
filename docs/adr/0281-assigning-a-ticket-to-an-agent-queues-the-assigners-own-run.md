# Assigning a ticket to an agent queues the assigner's own run

Builds on ADR 0132 (the play queue), ADR 0242 (caps and the loop breaker), ADR 0253 and ADR 0262 (tickets a stranger wrote) and ADR 0260 (claims).

A team that wants "an agent does this one" has to press the play on each ticket while its computer is free, so the
handoff depends on someone remembering. The tracker's Developer field is a person, and a run always executes as a person
on that person's paired computer, so an agent cannot be an assignee the way a person is.

Decision: assigning a play to a ticket queues that play's run on the ticket as the person who assigned it. The
assignment is the queued run, not a field.

- **A queued run, not a column.** `POST /api/plays/{id}/assign` and `play_run` with `queue` true call one use-case,
  `AssignPlay`, which writes a `play_queue` row with the moment `ticket.assigned`, run on the caller (`run_on` causer),
  with no auto play and no automation behind it. The card reads the play acting on each ticket from the board's one
  batch read (`GET /api/plays/runs/active` gains `play_labels`), the running run's or else the first waiting one's. A
  stored assignee would be a second mark beside the queue's own state, and the two could disagree; the row is already
  live (`play.queued`, `play.queue_updated`), already shown on the ticket's Plays section with its reason, and already
  cancelled with `POST /api/plays/queue/{id}/cancel` or `trail_update` `cancel`, which is how one is unassigned.
- **Only your own agent.** The run lands on the caller's own computers, with their permissions (`plays:run` on the play,
  checked again at the front of the queue). Assigning someone else's agent would spend their turns on their computer
  without their say; a standing consent switch for that is left for later, so the first version is self-assignment.
  An automation's token is refused and pointed at `runPlay`.
- **The queue decides.** When the run starts, and whether it starts at all, is the dispatcher's: runs at once, the
  monthly cap and the loop breaker (an assigned run counts as automatic, since it starts with nobody pressing), one at a
  time, and no computer ready. Nothing new decides beside it. The run is not an auto play, so the assigner's own computer that
  refuses auto plays (ADR 0213) still takes it, as they chose it. A computer shared with them under Run agents whose
  owner refuses auto plays passes it over: nobody there chose a run that may start hours later, unattended.
- **One agent per ticket.** Assigning is refused while another run goes on the ticket or waits there, with the play, its
  person and the way out (stop it, or cancel it from the ticket's queue). The caller's own waiting assignment is
  replaced instead, which is reassigning; assigning the same play again answers the waiting run. The checks are read
  first for their message, and again in the statement that writes the row (`INSERT … SELECT … WHERE NOT EXISTS` over
  waiting or dispatching rows, active trails and a held claim), so two people assigning at once, or a claim landing
  between the read and the write, never leave two agents on one ticket.
- **Any stage.** The list offers every enabled ticket play the person may run in the project
  (`GET .../plays/applicable?type=ticket&stage=any`): a play's show-when stage places its button, and a queued run already
  ignores it (ADR 0132).
- **A stranger's ticket takes a person's press, never an agent's.** ADR 0253 and ADR 0262 keep auto plays and
  `runPlay` off a ticket a stranger wrote (mailed in, or filed from a chat message no person wrote) but let a person run
  a play on it by hand. An agent that has just read the stranger's text is exactly who should not press, so the
  use-case that starts, queues or continues a run on a ticket (the run dialog, `play_run` with or without `queue`, a
  continue by token or by a mention in the run's thread, the decisions check's run again) refuses it there unless the caller is a person signed in to
  their own device (`identity.Actor.OnOwnDevice`), with the way out: open the ticket and run the play yourself. This was
  open before assigning existed and is closed for pressing too. A person's assignment there is that press made ahead
  of time, and its prompt fences the ticket's text as for any run.
- **The question is asked again at the front of the queue.** A run waits, sometimes for hours, and a person may merge
  a stranger's ticket into its ticket meanwhile, which makes the survivor a stranger's (ADR 0265). The dispatcher
  therefore skips a waiting run whose ticket is a stranger's when it reaches the front, for an auto play's run, an
  automation's and a token's assignment alike. The one run that still starts is an assignment a person made from their
  own browser session, marked on its queue row (`own_device`, migration 0273): they chose to run it there.
- **Nothing on its own.** An assignment starts nothing a person did not ask for, so there is no switch to ship off.
  Moving a ticket to In progress does what it did.
- **A claim and an assignment are one notion** (ADR 0260): an agent on the ticket. Assigning is refused while the
  ticket holds a live claim, naming its holder and the way out (release it). A lapsed one refuses nothing (amended below). A claim is refused while an
  assigned run waits on the ticket or any run is being dispatched there, and `ticket_list`'s `ready` leaves such a
  ticket out, as it already left out one a run is going on. An auto play's run waiting in the queue holds nothing: it
  may wait forever on an offline or unpaired computer, and hiding its ticket from agents all that time would be a stuck
  hold, not a choice; an assignment is a deliberate one. The claim side sits in the claim's one conditional statement and the ready filter's SQL, so the card
  never carries a lock and an assigned play from two different agents. A run that has started may still claim its own ticket:
  the two marks then name the same agent.

When the run finishes, the ticket goes where the play's footer memories take it, as for any run (ADR 0112); the card shows
its person again. The MCP text did not grow: `queue` was paid for by dropping the `play_run` description's repeat of the
`decisions_check` parameter.

Rejected: an agent as a kind of user, which needs its own permissions and computer (later); the Developer field taking a
play, which reshapes a field the phone app reads; extending `ticket_update`, since starting work is its own tool
(practices/mcp.md); and assigning another person's agent without their switch.

Left for later: assigning to a specific computer, the agent handing the ticket back to the last person, a board filter
by agent, and a person's standing consent to runs others assign them.

Amended 2026-12-27: a lapsed claim no longer refuses an assignment. It had to be released by hand first, while another
agent's claim took it over at once, so a ticket whose agent had died stayed closed to the one way a person hands work on.
The statement that queues the run now checks for a live lease only, and the same transaction takes the lapsed claim off
and publishes `ticket.claim_released`: left on, its holder could renew it with the old `claim_id` beside the assigned
run. A goal's next piece follows the same rule. An assigned run still waits for nobody's claim once queued, because none
can be taken there.

Decided 2026-12-10.
