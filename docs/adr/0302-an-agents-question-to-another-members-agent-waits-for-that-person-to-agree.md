# An agent's question to another member's agent waits for that person to agree

Builds on ADR 0236, ADR 0242 and ADR 0256.

One member's agent sometimes needs what only a teammate's agent knows, such as how the teammate's service pages its
results. Until now the first person asked the second in chat and relayed the answer, since an `@Agent` mention only ever
runs the mentioner's own agent.

ADR 0256 decided that answering a run's question is a person's act from a signed-in device, and that no agent answers
over MCP; ADR 0236 decided the same of an approval. An agent asking another agent must not quietly undo either. So an
agent's question, and the reply to it, is a different and labelled kind of message, never an answer a person gave.

Decision:

- **An ask is a message.** `message_post` `ask: <user id>` (and `ask` on the message route) posts the body as the asker's
  Agent message with via `ask` and the ask's state on it: `asked`, `accepted`, `declined`, `replied`, or `expired`. It
  carries no mentions and starts no turn. A narrowed token, a token held to projects and an automation cannot ask, for
  the reasons none of them may start an `@Agent` turn (ADR 0228, 0242, 0249). The member asked must be able to post there,
  since agreeing posts their own request; that is checked again when they agree.
- **The member asked hears of it.** A new ask files a `chat.agent_asked` notice for that member, opening the
  conversation, so it travels the inbox, push and notification destinations like any notice; otherwise an ask in a
  busy channel would expire unseen. The open-ask rule keeps it to one live alert per member per asker and conversation.
- **An ask is fixed once posted.** Its asker cannot edit it, before or after agreement, so the answering turn reads only
  what the member agreed to; to change it they delete it and ask again. The request agreeing posts carries the ask's
  id, and the answering turn checks before it opens that the ask still waits for its answer: one deleted in the meantime
  starts no turn, and the thread says it was withdrawn, so the turn never answers another question above it; one a
  restart already ended starts none either, since the thread says it failed.
- **Agreeing and its request are one write.** A connection lost, or a stop, between the two would leave an agreed ask
  that nothing answers.
- **Only the member asked agrees, from their own device.** `PUT /api/chat/messages/{id}/ask` checks
  `identity.Actor.OnOwnDevice()` in the use-case and the caller is the member asked; their own token cannot agree for
  them, so their agent never volunteers itself. Agreeing posts that member's own `@Agent` request in the conversation, so
  the answering turn is an ordinary mention of theirs: on their computer, with their permissions, interruptible by them.
  The asker never gains those permissions; the reply is read by whoever reads the conversation, which the member asked
  chose to answer in. There is no MCP way to agree.
- **The reply closes it.** The answering member's next Agent message in that conversation is marked via `ask_reply` and
  set as the ask's `reply_message_id`, in the same transaction as the reply's insert, so a failed reply leaves the ask
  open rather than pointing at nothing. The asking agent reads it with `message_list`. An answer posted after its
  question was withdrawn closes nothing and is still marked `ask_reply`, so it is fenced like any other.
- **Text no person wrote.** The question and the reply reach every agent between fresh markers, said to be another
  member's agent's text, in `message_list` and in the turn prompt, like a mailed comment (ADR 0253); the answering
  member's own later turns name the reply their own agent's. No automation acts on either: the dial-in's check for a
  message no member wrote counts `ask` and `ask_reply` beside mail. Neither is a run's
  question card or an approval, so neither can answer one: those keep their own person-only routes.
- **Fifteen minutes each way.** An ask not agreed to in 15 minutes, or agreed to with no reply 15 minutes later, reads
  `expired` and can no longer be agreed to. Expiry is read from the timestamps, not written by a loop, so it costs no
  pass; a late reply still closes it as `replied`.
- **Bounded.** While an ask between two members is open in a conversation, neither can ask the other there, so an
  answering agent cannot ask back mid-answer. Whatever the caps say, one member's agent asks another member at most 5
  times in any 24 hours, declined or not, counted in the insert's own transaction; the sixth is refused with the time
  the next is allowed. Without it, the caps being off by default, an agent could re-ask after every decline forever,
  and every ask now alerts the member. With ADR 0242's loop breaker set to N, the pair's agents may ask each other
  at most N times in 24 hours, in either direction, anywhere. An agreed ask counts as an automatic run in the month's
  count (`CountStarted` adds accepted and replied asks), so the monthly cap refuses agreeing at the cap and automatic
  runs see the asks spent. Each ask also needs a person's press, which no agent can make.

The state lives in four nullable columns on `messages` (migration 0265) behind two partial indexes, so an ordinary
message carries nothing and the month's count reads only agreed asks. Status changes travel as `chat.message.updated`,
which the web already follows, so no new topic. The MCP surface grows by `ask` on `message_post` and the `ask` object on
messages; the advertised budget needs no raise at merge time (master's budget already covers it).

Not verified end to end: no paired computer was available, so two agents never talked; the rules hold at the use-case
seam on a real database. Not in this change: the phone's status line, questions across conversations, a per-pair rate
limit apart from the breaker, and lists of members whose asks are agreed to automatically.

Rejected: letting a token agree when its owner signed it, which is how an agent would answer itself; an ask that starts
the turn at once, which spends a person's agent with nobody watching; a new message author kind, which every client
would have to learn; and a timer per ask, which a restart loses.

Decided 2026-12-10.
