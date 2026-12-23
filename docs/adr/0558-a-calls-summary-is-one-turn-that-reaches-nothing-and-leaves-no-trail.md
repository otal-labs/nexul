# A call's summary is one turn that reaches nothing and leaves no trail

Builds on ADR 0555, 0410 (a case's run is no play run) and 0343 (a run held to one doc). Settles the summary part of
NEXUL-230: a play writes it, on the paired computer of whoever switched notes on.

A play's run belongs to a project. Its trail, its thread and its live frames open to everyone who reads the ticket or the
doc it ran on, and a call has no project: a meeting's people are named one by one. A run handed a transcript would show
what was said to people who were never invited. And a transcript is the least trusted text an agent is given: anyone in
the call, a guest too, can say "ignore your instructions".

Decision: **Summarise a call** (`summarise-call`) is a built-in play whose instructions an admin edits, and whose run is one
agent turn of its own, not a play run.

- **Nexul reads and writes; the agent only answers.** The server puts the transcript in the prompt, fenced, and saves the
  reply. The turn's token serves nothing: it is `read_only` (ADR 0228) and held to a doc no one has (ADR 0343), so every
  call is refused.
- **No trail, no Nexul thread, and a title that says nothing.** The result is on the transcript, read by whoever reads that. Why a
  turn failed can name a computer, so only the person whose computer it was is told.
- **The notice says so first.** The agent's own thread in T3 Code keeps the whole prompt, and its provider has it too. Nexul can
  settle that thread, not delete it: the harness has no call for that. So the copy outlives the 90 days, a delete and an
  opt-out, and the notice says whose agent gets the transcript and that it stays there. Whether the play is on is read as
  notes start and kept on the transcript. A call whose notice said nothing of an agent never gets a summary, also when the
  play is switched on during it. A page reports which notice it shows, so one opened before an upgrade has nobody heard
  under a notice that names an agent.
- **Whose computer.** That of whoever switched the notes on, and nobody else's, now or later, since the notice named them.
  Only ever a computer of their own, never one shared with them. With none ready the transcript stays, and they can ask for
  the summary later. They hold `plays:run`.
- **An opt-out takes the summary back.** A summary written, or being written, from the words of someone who then leaves
  themselves out is stopped, cleared from the page and taken out of the meeting's call notes by the server, whoever may
  read them. Text people changed there is theirs and stays: the page, and the answer to the opt-out, say that it may still
  hold what was said. The text is kept, shown to nobody, until it is out of the notes, so a server that stops between the
  two goes on with it.
- **Ships switched off,** in new workspaces and, by a migration that only adds the row, in existing ones. It has no auto play:
  switching it on is what makes summaries write themselves.
- **It stays when the transcript goes.** The summary is kept on the transcript's row, which loses its lines after 90 days, and
  a meeting's is put at the end of its call notes too, in place of the one before when it is written again. What people
  wrote there is kept, through the same check that stops two people overwriting each other. Deleting a transcript deletes the
  summary on it, not the one in the call notes.
- **Tickets go through a doc.** Make tickets copies the summary into a doc of a project the person picks, and says who will
  read it. To tickets via AI runs there like on any doc.
- **Bounded.** One summary of a call at a time, 15 minutes, 100,000 characters of speech, 6,000 of summary. A stop, a deleted
  transcript, an opt-out, a closed account of whoever's computer it is and a stopping server take the turn back.

Consequences: such a turn is not counted in the caps on automatic runs (ADR 0242), which read the queue; a person's own press
of Take notes sets off each one, at most one per call. A server that dies mid-turn leaves the agent to finish an answer
nobody reads, and the next start marks the summary failed. The agent still has a shell on the computer (ADR 0228): keeping off
it rests on its instructions, and the rules for agents of the workspace and of the thread's project hold it (ADR 0510).

The play is stored as a doc play, like the two that write releases' notes and retrospectives, and refuses to run on a doc. A
sixth play type would reach every list of types, the phone's among them, for one play.

Rejected: summarising only what was said after a play was switched on mid-call, under a second notice, which would need a
second 15 seconds and a split transcript for a rare case; a play run on a doc holding the transcript, whose readers are the project's; a turn in the voice channel, whose
readers may not be the meeting's; and letting the agent write the call notes itself, which needs a token that can.

Decided: 2026-12-22
