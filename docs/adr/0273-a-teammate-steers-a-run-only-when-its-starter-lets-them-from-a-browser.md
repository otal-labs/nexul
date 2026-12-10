# A teammate steers a run only when its starter lets them, from a browser

A play run executes on one person's paired computer, under that person's Nexul access, with that computer's own full
token on disk. Only its starter could redirect it, and only once it ended (Continue, ADR 0128) or through their own
@Agent mention, steered into the turn under way (ADR 0172). A teammate watching it go the wrong way could do nothing.
Letting them type into it means a second person's words become instructions on the first person's machine.

Decision: a running run takes a steering message between its steps from its starter, as before, and from a teammate
only while its starter lets teammates steer it, from the teammate's own browser session.

- **The starter decides, per run.** A trail carries `teammates_steer`, off for every run, so an upgrade changes
  nothing. Only the starter turns it on, from their own signed-in browser session; MCP, a token, an agent's sign-in, an
  automation and viewing as them are refused, since an agent holding their token could otherwise open their computer
  to others. The starter or a plays:write holder turns it off from anywhere, the way back. It goes off when the run
  ends, so a continued run starts with only its starter steering. It is not a role permission: a role grants what a
  person may do with their own access, and this lends the starter's computer and access, which only the starter can.
- **A teammate needs their own browser session.** A teammate steers a run they can read, in a thread they may post to,
  only from a signed-in session: never over MCP, a personal token, an agent's sign-in, an automation or a view-as. A
  token steering someone else's run is an agent instructing an agent on another person's computer, which nobody
  consented to. A token may steer only its own owner's run, through `trail_update`'s `continue` on a running trail,
  as its @Agent mention already could.
- **It rides the mention's path, held to the run.** The steer is a steer-only turn (`agent.TurnRequest.SteerOnly`) as
  the starter, on the run's own harness thread, recorded computer, toolset (ADR 0228) and ask-first list (ADR 0236):
  the harness queues it and Nexul promotes it into the turn under way. It never widens what the run may do. Anything
  else stops it by its own turn id: the harness refusing the promotion, the message starting a run of its own (the run
  had just ended), or no promotion within two minutes. A steer never runs as a turn of its own and posts no reply.
- **The switch is asked again at the last moment.** The steer-only turn asks the run, right before the promotion,
  whether it still takes this sender's steer; one queued before the switch went off, or after the run ended, is
  dropped and noted, never delivered. The promotion follows the harness's queue notice at once, so a steer already
  taken in cannot be recalled: Stop is the way back then.
- **One at a time, in order, five at most.** Each steer waits for the one before it on the same run to be taken in or
  dropped, so the run gets them in the trail's order, and is asked again just before it is sent: one still waiting
  when the switch goes off or the run ends never reaches the harness. A run takes no new steer while five wait.
- **It opens nothing of its own.** A steer joins a turn that already holds the run's token and provider instance, so
  it mints no token, opens no instance, and queues under the running turn's own instance and model, switching nothing
  on the thread. A dropped steer stops its own message or nothing (`harness.Target.OnlyTurn`), never the run.
- **Another person's words reach a run only this way.** A mention is steered only into a turn of the same person
  (`steerableBeside` compares whom each turn acts for), so a teammate's plain @Agent mention, even one opened as a
  guest on the starter's computer, waits for its own turn; one that ends on silence while still queued cancels its
  own message by its turn id, so it never outlives its guest instance and token. The harness takes an answer by thread
  and request id alone, so the chat's answer route decides by whom the question was asked for: the live turn that
  asked it, else the question card, which is posted for that person. Anyone else is refused, whatever turn of their
  own waits on the thread, and no fresh turn is started to hand their answer over. A plays:write holder answers a
  run from its trail; a teammate with the switch on steers instead, their answer refused, the smaller choice.
- **Where it cannot be held, it does not open.** A run on someone else's computer (ADR 0210) is refused a steer: that
  computer's owner lent it to the starter, not to the starter's teammates. So is a run on T3 Code's protocol-1
  orchestrator, which cannot promote a queued message and whose stop names no single turn, so a dropped steer could
  only be stopped by stopping the run.
- **Marked and fenced.** A teammate's text reaches the agent headed as their message, not the starter's, between a
  fresh nonce pair of marker lines, after a line naming them as a teammate who did not start the run, naming the
  starter, and saying it grants no tool, permission, project or approval. No thread history goes with it, so nothing a
  stranger wrote in the thread rides along, and images it links are never read under the starter's access. The
  starter's own steer goes in as their words, as their mention does.
- **It approves nothing.** A held call is approved only from the token owner's browser session (ADR 0236). A steer is
  text in the agent's prompt; the steer route calls no approval, and the agent's own token still asks.
- **Every steer shows its author.** The message posts to the thread as its author, under their own right to post
  there and starting no @Agent turn of theirs (`chat.AgentTurn.None`); the trail records it with `@login`; and
  `play.run_steered` names the sender and whether they are a teammate, without the text. Opposite steers are
  delivered in order, each with its author; the agent weighs them and the starter decides, or stops the run.

## The refusals this keeps, and their guards

| Refusal | Guard |
|---|---|
| A held mention is never steered into a turn opened under another held-to list (ADR 0249) | `TestSteer_AHeldMentionStaysQueuedBesideARunHeldToLess`; for a steer, `TestSteer_NeverOpensWhereItCouldNotBeHeld` "a run held to other tools" and `TestSteer_Refusals_DeliverNothing` "the starter's token that asks before tools the run doesn't" |
| A token held to projects starts no agent (ADR 0249) | `TestProjectScope_AScopedTokenStartsNoAgent`; `TestSteer_Refusals_DeliverNothing` "the starter's token held to projects" |
| An automation's @Agent mention starts no turn (ADR 0242) | `TestMessagePost_ANarrowedRunsAgentMentionStartsNoTurn`; `TestSteer_Refusals_DeliverNothing` "an automation" |
| A run held to a toolset starts no turn on its person's full token (ADR 0228) | `TestMessagePost_ANarrowedRunsAgentMentionStartsNoTurn`; `TestSteer_Refusals_DeliverNothing` "the starter's run token held to a toolset" |
| A stranger's text, such as a mailed ticket's (ADR 0253), steers nothing | No mail or relay path reaches `Steer`, which takes only a signed-in person's typed text, and a steer carries no thread history or target text: `TestSteer_ATeammatesSteerReachesTheRunFencedAsTheStartersTurn`, `TestIntegration_PlaySteer_ATeammatesSteerJoinsTheRunUnderWay`; the mailed ticket's own guards stand: `TestRunTurn_MailedTicket_FencesItsTitleAndSaysAStrangerWroteIt`, `TestQueue_AMailedTicket_StartsNoAutoPlayAtAnyMoment` |
| Another person's run is never steered by a token | `TestSteer_Refusals_DeliverNothing` "a teammate's personal token", "a teammate's session over MCP", "a teammate's agent sign-in" |
| Another person's @Agent mention never steers a run under way | `TestSteer_AnotherPersonsMentionNeverSteersARunUnderWay` |
| Only the person a question was asked for answers it from chat | `TestAnswerFromChat_OnlyThePersonTheTurnActsForAnswersIt`, `TestAnswerFromChat_DecidesByWhomTheQuestionWasAskedFor`, `TestChatRepo_QuestionAsker_ReadsWhomTheCardWasPostedFor` |
| A queued mention never outlives its turn | `TestRunTurn_AQueuedMentionThatTimesOutCancelsItsOwnMessage` |
| Waiting steers are capped and re-asked before sending | `TestSteer_WaitingSteersAreCappedAndAskedAgainBeforeSending` |
| A dropped steer stops nothing but itself | `TestInterrupt_StopsTheRunTheTurnIsFor` "a dropped steer …", `TestSteer_ASteerTheRunDoesNotTakeIsStoppedNeverRunOnItsOwn` |
| A steer opens no token or instance of its own | `TestSteer_JoinsTheRunOnItsOwnInstanceOpeningNoTokenOfItsOwn` |
| A steer turned off is never delivered | `TestSteer_TurningTeammatesOffDropsASteerNotYetInTheRun`, `TestSteer_ASteerTheRunDoesNotTakeIsStoppedNeverRunOnItsOwn` |

## Consequences

- A teammate on the phone app, whose sign-in is a device session, may steer once the phone has the composer.
- A plays:write holder's free-text answer from the trail (ADR 0256) reaches the starter's waiting run unfenced:
  NEXUL-341. The harness behaviours above were proven against fakes only: NEXUL-342.
- Continue on an ended run is unchanged: its starter or a plays:write holder may still send the next turn, unfenced
  and from a token, as ADR 0128 decided; whether to align it is the owner's decision (NEXUL-329).
- `trail_update` gains `teammates_steer`, whose text was paid for within the MCP budget.
