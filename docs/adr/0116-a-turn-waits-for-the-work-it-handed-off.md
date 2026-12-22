# A turn on T3 Code waits for the work it handed off, and its reply carries it

On T3 Code's orchestrator V2 an agent can hand work to another agent: T3's own `delegate_task`, or a provider's
own subagent such as Claude's background Task. T3's tool text tells the agent to end its turn after an async
hand-off and let the result wake it later, in a run of T3's own on the same thread. Under ADR 0114 the Nexul turn is
the run its message started, so an `@Agent` mention or play that delegated would reply "I handed this off" and the
real answer would land in T3 Code only.

Decision: a turn follows the runs its own run's handed-off work caused, and replies once that work is over.

- **What the turn follows.** Nexul's run, plus every run that carries its handed-off work back: a run whose user
  message has `delegatedCompletion.parentRunId` in the set, a run whose `userMessageId` a followed run named in
  `delegatedCompletion.delivery.messageId`, a run whose user message is a subagent notice
  (`notification.source` `{kind: "background_task", work: "subagent"}`) naming the child thread of a followed run's
  subagent, and a run whose `restartContinuationOfRunId` is in the set. A run seen before the message that links it
  waits until that message arrives. Nothing else is followed: pull-request watches, scheduled tasks, another thread's
  sends, command and monitor notices, and runs typed in T3 have no causal link to Nexul's run.
- **When it is over.** A followed run's items stream into the same turn, so a wake's reply becomes the turn's reply.
  The turn stays open while a followed run other than Nexul's is queued or working, while a subagent of a followed
  run (either origin) is pending, running or waiting, and while a T3-owned task's result is still to be delivered
  (`completionDelivery` `pending` or `claimed`, kept when an update leaves it out). A done run waits, and so does a
  run cancelled by a T3 restart, because the restart leaves the work it handed off running and a wake or restart
  continuation still carries the reply; once nothing is pending, that turn is done if Nexul's run replied before
  the restart or a run it woke replied, and interrupted otherwise. Only a Stop, a failure, or a deleted thread ends
  the turn at once. A provider's own subagent stays running in T3's projection until its wake run replays the
  notice, so the turn cannot end in the gap between the two.
- **A turn a restart cut before it replied.** T3 continues a run its restart cancelled mid-turn in a run of its own
  ("Continue where you left off."), which it dispatches as it boots. A run that started and was cancelled with no
  reply, no woken run's reply and no continuation yet waits up to two minutes from when the stream comes back for that
  continuation, follows it like any restart continuation, and says "T3 Code restarted and resumed this turn". A
  continuation a second restart cut waits the same way. With no continuation by then the turn ends interrupted. A run
  cancelled before it started never ran, and T3 never continues it, so it still ends interrupted at once.
- **While it waits.** The step "Waiting for work handed off in T3 Code" repeats every five minutes under one call id
  while anything is pending, whatever Nexul's run is doing, because a wait-mode delegation keeps that run running with
  no events for as long as the child works. It keeps chat's and plays' silence windows open. While T3 holds a woken run
  in its queue, as it does with a wake that queues behind a restart continuation, the step says so instead, since only
  resuming it in T3 Code or stopping it here moves it.
- **A result T3 steered elsewhere.** A linked message that lands in a run outside the set went into a later turn of
  the thread, which will reply with it. The wait ends done with "The handed-off result went to a later reply in T3
  Code".
- **The cap.** Once Nexul's run reached `waiting` or a restart cancelled it, 60 minutes with no news from the
  thread or any handed-off agent's thread, T3's own longest wait, ends the turn done, and the stored reply ends with
  "Part of this work is still running in T3 Code." A play still ends done. The clock restarts with each piece of news,
  because a play's run frees its ticket and lets the next queued run start: a council whose reviewers work past the
  hour must keep its run going, while a child that went silent must not hold it forever.
- **Stop.** Interrupting Nexul's run leaves T3's delegated children running, so Stop first drops each followed
  T3-owned task's undelivered result, so no child's end can wake the thread, then interrupts the newest started run
  of each working child's thread, then cancels a queued wake run or interrupts a live one, and only then stops
  Nexul's own run as ADR 0114 says. A step T3 refuses is noted on the turn and the rest still goes; a second Stop
  replaces those notes instead of adding to them. If every step was refused and Nexul's own run is already over, Stop
  fails with the first refusal rather than saying nothing is running. Once Stop has stopped anything, the turn ends
  interrupted at once: a stopped waiting run can stay waiting, and dropped work reports no end, so nothing is followed
  after Stop.
- **Stop while T3 is still opening the turn.** T3 takes a prompt before it answers, and starts one sent with a new
  worktree only once the worktree is ready, so giving up on the call leaves the agent at work. A Stop then gives the
  opening up and ends the turn at once, and so do the silence window, a timeout and a lost connection. If the prompt had
  gone out and T3 had not refused it, Nexul then goes back to the thread, waits for the run that carries its message and
  interrupts that run and no other. It gives up after ten seconds on an empty thread (ten minutes while a worktree is
  made), and after two on a thread that has run others, where the prompt can't be on its way any more. It keeps trying
  for a minute to reach a computer that dropped, and then says in the thread that the agent may still work. News on the
  thread waits meanwhile and is looked at when the look ends, so what someone does there themselves still shows.
  Protocol 1 names no runs, so there the thread's active turn is interrupted only while the prompt is the last message
  anyone sent. A stopping server cannot reach T3, so the stopped play run keeps the thread its prompt went to, and the
  next boot looks for the runs stopped in its last hour the same way. A run found already over is left alone.
- **What the reply carries.** Each handed-off agent is a hand-off on the reply: its provider, model, title, prompt,
  state (running, done, failed, interrupted, or left running when the turn stopped waiting), final reply and steps,
  read from its subagent row and its own thread with the same step mapping as the turn's. A helper's own hand-offs are
  steps inside it, one level only. The live stream pushes each hand-off as it changes, and the reply stores the final
  set, redacted like its body, in the nullable `messages.handoffs` column, so the record survives the computer going
  offline; deleting the reply clears it. Caps: 20 hand-offs, the newest 200 steps of each with 2 KiB of detail, a
  2 KiB prompt, and 256 KiB per reply, the oldest steps going first and then the longest final replies.
- **More than one turn on a conversation.** The pipeline keeps each in-flight turn on its own, so a second mention
  that ends first leaves the first one reachable. Stop reaches every live turn of the conversation, each by its own
  name. A turn it can't reach, or that T3 has yet to begin, is tried for a minute, that turn alone. On protocol 1,
  which aborts whatever is active, that try reads first whether the turn's own prompt is the newest there. A run whose
  turn is still opening or looked for ends at once and its prompt is taken back; the look takes whatever turn of the
  run still works, one T3 made of an answer to its question included, until the run is set going again, and from then
  only the turn that was stopped. An answer goes first to the turn that asked, then to the others newest first, until
  a harness takes it, and it restarts only the asking turn's silence window: another turn's window stays paused while
  its own question is open.

Rejected: ignoring the hand-off, which makes placeholder replies the normal case because T3 tells agents to end the
turn; telling the agent to use wait mode, which fights T3's own tool text and cannot reach a provider's own
background subagents; and mirroring the whole T3 thread into Nexul, which would post replies nobody asked for and
echo the person's own T3 turns.

Builds on ADR 0114. Decided 2026-10-03.
