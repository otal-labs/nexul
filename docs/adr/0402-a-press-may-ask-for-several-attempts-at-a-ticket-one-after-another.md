# A press may ask for several attempts at a ticket, one after another, and a person keeps one

A hard ticket often fails on the first run. People then press the play again by hand and compare the results by eye, and
nothing groups the tries or puts away the ones not wanted.

Decision: **attempts**. Pressing a ticket play may ask for two or three (`POST /api/plays/{id}/attempts`, `play_run`
`attempts`). The dialog says how many runs that is before the press.

- **One after another, not side by side.** A ticket has one agent at a time (ADR 0281), and its thread, its claim, a Stop,
  an answer and a follow-up in T3 Code all rest on that. So each attempt is an assigned run of the presser in the queue
  that exists, with its caps, loop breaker, computers' room and cancelling. The next is queued once the one before it
  ended, by a query the dispatcher makes before each pass, so the pass after a restart queues it too. A restart while one is
  being kept can leave pull requests open that keeping meant to close; nothing closes them later.
- **Nothing gets between two attempts.** While a press has attempts left, the insert every queued run of a person goes
  through (a goal's piece, a pipeline's play, an assigned play) refuses the ticket. A press and a pipeline (ADR 0391) are never
  open on one ticket together, asked in the write that starts either, since each would wait for the other. An auto play may
  still take its turn between two, and a person may press one.
- **The presser pays, for a number they saw.** Every attempt runs as them on computers they may use. At most three, counted
  in the row the press wrote. An automation cannot ask for them, and an auto play starts one run.
- **The press is a yes to the ticket as its person read it.** A stranger's ticket merged in later starts no further attempt,
  as it holds a pipeline's next play (ADR 0391); pressing again does. A ticket a stranger wrote all along runs each one.
- **Stopping means stop.** Stopping an attempt, cancelling a queued one, or one the queue refused (a cap, a rule) starts no
  more, and neither does a ticket that is done: in a done column, or finished by a merge. A failed one goes on to the next,
  which is what they are for.
- **Each starts clean:** a harness thread of its own, a fresh worktree, and a branch named by Nexul
  (`ref-12-attempt-a1b2c3-1`). Its prompt tells it to work on that branch alone, to leave the pull request open and the
  ticket where it is, and does not say that there are others. That is an instruction, not a wall: an agent that looks at
  the ticket can find an earlier attempt's pull request.
- **Keeping one is its presser's decision, on their own device** (ADR 0309), since they paid and it closes work. The others
  stop, their runs are archived (out of the ticket's list, steps kept), the ticket's thread goes on in the kept one's agent
  session, and their open pull requests are closed: only
  those linked to the ticket whose branch is exactly another attempt's, in the project's own repositories, for someone who
  may change the ticket and read the repository. Nothing is merged and no branch deleted. An attempt that is picking its
  computer meanwhile is refused by the write that would record its run.
- **A pull request on an attempt's branch closes whoever worked on it.** The agent pushes with its person's own git login,
  and Nexul stores neither who pushed a commit nor when, so it cannot tell a person's work apart. The question before
  keeping says so.
- **It is taken back whole:** the runs come back and the pull requests Nexul closed open again. The list is saved before the
  first one closes and follows each, so a take back works wherever keeping was cut off, and one from another tab wins: what
  closes after it is opened again. A failed request is not taken for an answer: the pull request is looked at, and what
  Nexul says is that it is still open, or that nobody knows. A person finishes it on GitHub.
- **One read of GitHub for each repository** when the ticket's page lists attempts, and only while there is a run to compare
  and none is kept. `trail_list` reads none, so it carries no pull requests.
- **Only a play with every tool.** A narrowed one opens no pull request, so there is nothing to compare.

The tool list's limit did not rise: the new field is paid for by shortening `play_run`'s text.

Left for later: attempts side by side, which need a thread per attempt; a judge that proposes one; a model or instructions
per attempt; attempts on auto plays; the phone.

Rejected: a sub-ticket per attempt (it fills the board with copies), and letting the agents close each other's pull requests.

Decided 2026-12-22.
