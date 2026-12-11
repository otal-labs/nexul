# A seeded simulation runs the use-cases against a small model

Two days of features were each tested on their own branch, and reviews kept finding the same shape of bug after the
tests passed: a rule that holds on the path its feature added and not on the path another feature opened beside it. A
token that may not create a doc in a folder that requires review could move one in. A draft memory no agent may read
showed its title in another tool's version list. No example test finds these, because nobody thinks of the sequence.

Decision: one harness in `server/cmd` (`sim_*_test.go`) plays long random sequences of use-case calls and checks, after
every step, rules against a small in-memory model of what must be true.

- **In process, over the real wiring.** It lives beside the composition root because only there can it call
  `wireCoreServices`, the event subscriptions, the agent pipeline and the play queue as the server does, over a private
  copy of the migrated SQLite database. Nothing is faked but the harness client, whose turns the simulation ends.
- **A virtual clock.** Each run is a `testing/synctest` bubble: every `time.Now` in the services and the store reads
  the bubble's clock, a `wait` step moves it by up to a day, and `synctest.Wait` after each step is the deterministic
  drain of the outbox relay, the bus's consumers and the timer loops. The relay's five-second fallback poll is left
  out, since a day of virtual time would spend itself polling; a commit still wakes it. The cast is seeded before any
  loop starts: a write past the store's one-writer lock beside a loop's own leaves that loop in SQLite's busy wait,
  which a virtual clock never ends.
- **A cast, not users at random.** An Owner, two writers (one denied a folder), a reader and a non-member in their
  browsers, a personal token over MCP, a token held to one project, an automation, a narrowed play run, and a session's
  bearer over MCP. A stranger arrives by mail, the intake form and the feedback board. A step names its actor and two
  numbers it reads as indexes into what exists by then, so a sequence stays runnable when a shrink drops steps.
- **Rules, each a sentence.** A step checks what its call answered against the model (who may, which refusal), and
  `simRules` check the store itself after every step: a claim is a lease that lapses and keeps its holder; a ticket has
  one run and one waiting assignment at most, never beside a claim; a stranger's ticket is marked whatever door it
  came in by and while it stays merged into another, starts no automatic run, and reaches a prompt only between
  markers; a doc in a folder that requires review holds no word a person neither wrote nor accepted, and a trashed doc
  is read by nobody; a memory's published copy is exactly what a person published or a save made with review off, and
  no prompt names a memory that was never published. A use-case that answers with an error no adapter can
  map, or panics, breaks a rule too. The model predicts what must hold, never when the dispatcher takes a row: where
  timing decides, the step reads the queue's own state and the rule checks what must hold around it.
- **A failure is a seed and a short sequence.** A broken rule is replayed with steps dropped, by halves down to single
  steps, while the same rule still breaks. The shrunk sequence goes into `simRegressions` with the fix, and the normal
  suite replays every one.
- **Seconds in the suite, hours behind a flag.** Four fixed seeds of 150 steps run with the package's tests.
  `-sim.seeds=from:to`, `-sim.steps` and `-sim.procs` run a range instead; `-sim.procs` splits it across copies of the
  test binary, because the pure-Go SQLite engine's process-wide allocator lock keeps one process from using many
  cores. Its database sits in `/dev/shm` when the host has one, as a commit's fsync on a shared disk costs more than
  the step.

Rejected: driving the HTTP and MCP adapters instead of the use-cases, which adds a serialisation layer to every step
and tests the rules no better, since both adapters call the same use-case; an injected clock on every service, which the store's own `time.Now` calls would
still miss; controlling goroutine scheduling, which the runtime does not offer, so a race is hunted with many seeds and
the race detector rather than one replayable interleaving; and a property-testing dependency, since generating, running
and shrinking a list of steps is a few dozen lines.

Added 2026-12-11, in the same files:

- **The world can be read, not seeded.** `-sim.db` starts each run from a copy of a database file instead of an empty
  one (with `-sim.secret` for what that data was sealed with): the cast becomes its largest workspace's Owner, the
  members with the most and the fewest rights in its busiest project, and someone outside it, and the model loads the
  roles, memberships and every rule on projects, folders and docs from the store. A rule the data already breaks is
  noted at the start and not reported.
- **More machines.** Test results (a pass or an unlabelled fail recorded over MCP names an image on its ticket, a
  person's label is changed only by a person, results follow a merge, only the newest counts toward proven); run caps
  and the loop breaker (no automatic run starts past either, or while a breaker is tripped); agent-to-agent asks, sent
  three at once (one open per pair, five a day, an ask is fixed once posted); random rule changes on the project, its
  folders and its docs, by whoever the step picks, against the model's own answer; and what a token reads of a memory
  while a draft waits, through every tool and route.
- **A person's decision is a proof.** A use-case that takes `identity.OwnDevice` is called with the proof only a
  person on their own device yields; any other caller meets the refusal the HTTP adapter gives.

Left for later: approvals (a held call never runs before its decision) and random role changes.

Decided 2026-12-10.
