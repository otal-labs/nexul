# A restart follows running play runs again

A play run's turn is watched only by the server process that started it. An instance upgrade restarts that process,
the turn carries on in the harness, and nothing in Nexul hears how it ends: the trail stays `running` and the ticket
card counts forever.

Decision: at boot, before the HTTP server accepts runs, every `running` trail is followed again. `harness.Client`
gains `Watch`, which subscribes to the trail's harness thread and streams the turn already in flight without sending
anything; a thread with nothing in flight ends at once with its last outcome and reply. The pipeline drains it like a
started turn, so the trail records the real steps, reply and outcome, and Stop and answers work as before.

- A `starting` trail is one whose agent may already be at work: T3 Code takes the prompt before it answers, and a new
  worktree can take it seconds. So a run's prompt goes out under the run's own id, and the thread it goes to is saved on
  the trail right before it does. At boot the turn is looked for on that thread by that id. Found, or on a thread that
  has run nothing yet, whose worktree may still be in the making, it is followed like any other and announces its start.
  With no thread saved, the thread missing, or only other turns on it, the prompt never arrived, and the trail ends
  `interrupted` ("Nexul restarted before the run started"). Protocol 1 names no turns, so there the thread's newest turn
  is followed.
- A `waiting` trail is left alone: its answer already resumes the run as a fresh turn on the same thread.
- A thread the harness refuses to follow (computer offline, thread deleted) ends the trail `failed` with the reason,
  and the thread says the reconnect failed.
- Steps the harness ran while Nexul was down are not replayed onto the trail; the reply and outcome are.
- Chat `@Agent` turns are not followed again: they keep no record of a turn in flight to resume from.
- A `running` trail keeps no id for its latest message, so Watch follows the thread's newest turn (on protocol 2, the run T3 ran
  last, by T3's own order, or the run whose hand-off or restart led to it). A message typed into the T3 thread during
  the restart would be the turn followed.
- On protocol 1 a question already pending at the restart is history to the watch: the run follows on silently and
  the silence window ends it if nobody answers in T3.

Until 2026-12-22 every `starting` trail ended `interrupted`, since its thread id was saved only once T3 Code had
answered. An agent that had its prompt by then worked on unseen, and a second press put a second agent on the ticket.
