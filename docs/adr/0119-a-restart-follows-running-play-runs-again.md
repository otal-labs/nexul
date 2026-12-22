# A restart follows running play runs again

A play run's turn is watched only by the server process that started it. An instance upgrade restarts that process,
the turn carries on in the harness, and nothing in Nexul hears how it ends: the trail stays `running` and the ticket
card counts forever.

Decision: at boot, before the HTTP server accepts runs, every `running` trail is followed again. `harness.Client`
gains `Watch`, which subscribes to the trail's harness thread and streams the turn already in flight without sending
anything; a thread with nothing in flight ends at once with its last outcome and reply. The pipeline drains it like a
started turn, so the trail records the real steps, reply and outcome, and Stop and answers work as before.

- A `starting` trail is one whose agent may already be at work: T3 Code takes a prompt before it answers, and a new
  worktree can take it seconds. So a trail is `starting` whenever a prompt of its own is on the way (its first turn, a
  Continue, an answer resuming it), and the thread the prompt goes to is saved on the trail and its conversation right
  before it does. The prompt goes out under an id read off the trail itself: the run's for its first turn, else its
  answered question's or its continue message's. At boot the turn is looked for on that thread by that id, and followed
  like any other once it is there, a first turn announcing its start. Until then the trail stays `starting`, so another
  restart looks the same way. A thread that has run nothing is given ten seconds, or ten minutes when a worktree is
  being made. With no thread saved, the thread missing, that time over, or only other turns on it, the prompt never
  arrived, and the trail ends `interrupted` ("Nexul restarted before the run started"). An answer is the exception: T3
  Code may take it into the run that asked, so without a turn of its own the newest there is followed, unless that run
  is over with its question unanswered.
- A stopping server ends nothing it did not hear end. It closes every runner first, which is the only way to T3 Code, so
  each open turn loses its harness while the server still runs, for up to ten seconds. A turn that fails once the
  shutdown has begun leaves its trail, its conversation and its computer setup row as they are, and says nothing in the
  thread, for the next boot to settle. A deploy does fail then: its runner ends the job with the connection.
- A `waiting` trail is left alone: its answer already resumes the run as a fresh turn on the same thread. One with a Stop on
  it takes no answer, and the boot ends it.
- A thread the harness refuses to follow (computer offline, thread deleted) ends the trail `failed` with the reason,
  and the thread says the reconnect failed.
- Steps the harness ran while Nexul was down are not replayed onto the trail; the reply and outcome are.
- A chat turn has no trail, so its conversation keeps it beside the seen marker (`conversations.agent_seen`, ADR 0127)
  from its start to its end: its id, whose it is, its computer and the thread its prompt went to. The next boot finds
  those a stop cut off and follows each by its id, on that thread, to its reply. One whose prompt never arrived says so
  in the thread. One whose computer is offline says once that its reply comes when the computer is back, and is followed
  when Nexul hears that computer again; news of the conversation's other work shows meanwhile. A turn answering an ask
  is not followed again: its ask ends.
- A `running` trail is followed by the id its latest prompt went out under, so a mention's turn on the same thread is not
  taken for the run's. One whose latest message was a steer, or that news reopened, has no turn under that id: Watch then
  follows the thread's newest turn (on protocol 2, the run T3 ran last, by T3's own order, or the run whose hand-off or
  restart led to it), which may be a message typed there during the restart.
- One failed try to reach T3 ends nothing: on protocol 2 a boot tries for a minute, and a connection lost while T3 answers
  for a prompt is followed by looking for that prompt's turn.
- A Stop is on the trail (`last_error`) before T3 has it, so a boot ends the run and takes its turn back. For a run
  that went on within the hour after a Stop, the stop note and the message it went on with name the stopped
  turn, and the boot looks for that one too.
- On protocol 1 a question already pending at the restart is history to the watch: the run follows on silently and
  the silence window ends it if nobody answers in T3.

Until 2026-12-22 every `starting` trail ended `interrupted`, since its thread id was saved only once T3 Code had
answered, and an ordinary restart saved the runs it cut while opening as failed. An agent that had its prompt by then
worked on unseen, and a second press put a second agent on the ticket.
