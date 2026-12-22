# A narrowed run only proposes memories, unless its play opts in

Amends ADR 0228 and closes the gap ADR 0238 left open. A memory steers every later agent turn in its project. A run on a
narrowed toolset often reads text a stranger wrote (a log line, a synced issue), and it could still call plain
`memory_create` or `memory_update`, always included too, so that text could become standing guidance with nobody reading
it.

Decision: a play has **Writes memories** (`writes_memories`), off unless someone turns it on. Without it, a run held to
a narrowed toolset is refused every memory write, and may still propose one from a ticket for a person to accept.

- **The use-case refuses.** The memories domain checks it where it checks the project, so creating, copying, changing,
  restoring and deleting a memory, the decisions log, and the interview's answers, sources and drafts are all covered,
  and so is a write added later. The refusal names both ways on: propose, or ask a person to turn the switch on.
- **The run's token carries it**, beside its toolset. A run keeps what its play said when it started, on its trail, so a
  later answer or follow is held the same way.
- **The run is told.** Every prompt asks an agent to save durable facts, so a held run's prompt says to propose instead.
- **Built-in plays whose instructions write memories ship opted in**: Interview, Draft interview, Audit via AI and
  Decisions check. It matters only once someone narrows them, since they ship with every tool.
- **An upgrade rewrites no play.** The new column is empty for a play from before it. A person's own play then counts as
  opted in, so it keeps working; a built-in play counts as a new workspace's copy would, so Triage, Split, Plan tests,
  Heal tests, Classify and Investigate a crash can only propose from the upgrade on. The first save writes the answer.
- **Every-tool runs are unchanged.** On their person's own computer they hold that person's token, which could write
  memories anyway.

What it does not stop: a narrowed run may still upload a file to a memory, which no agent is shown until the memory's
text names it, and it runs as its computer's user, who can read that computer's full token (ADR 0228).

Rejected: a toolset of its own for writing memories (every toolset would then exist twice), and leaving the refusal to
the tool list (proposing is the same tool, and a listed argument is only advice).

Decided 2026-12-22.
