---- MODULE Outbox ----
\* The transactional outbox, its relay, the in-process bus's per-subscriber chain, dead letters and their replay,
\* and the commit broadcast that wakes the relay.
\* Actors: a writer whose transaction writes an outbox row or rolls back, the relay goroutine, one goroutine per
\* subscriber, an operator replaying a dead letter, and one crash. Every SQLite transaction is one atomic step;
\* every read the Go code acts on later is its own step.
\* s1 dedupes through processed_events; s2 is subscribed WithoutDedupe.
\* Fixed = FALSE is the code as it was; Fixed = TRUE is the code after the fixes. Crashes and PutFails are 0 or 1.
EXTENDS Naturals, FiniteSets, Sequences

CONSTANT Fixed, Crashes, PutFails

Events == {"e1", "e2"}
Order == <<"e1", "e2">>
Subs == {"s1", "s2"}
Deduped == {"s1"}
MaxAttempts == 2
Idle == [pc |-> "idle", ev |-> "none", att |-> 0]

VARIABLES
    written,    \* the writer's transaction per event: no, committed, rolledback
    outbox,     \* the outbox row per event: none, unpub (published = 0), pub (published = 1)
    dl,         \* a dead_letters row per event
    receipts,   \* processed_events, per subscriber
    effects,    \* times each subscriber's handler succeeded on each event, counted to 2
    q,          \* each subscriber's channel
    sub,        \* each subscriber goroutine: where it is, its event, the attempts so far
    relay,      \* the relay goroutine: where it is, the batch it read
    wake,       \* the commit broadcast channel the relay holds has closed
    inflight, done, acks, nacked, \* Fixed: deliveries not yet settled, those settled, acks still due, a failure
    rep,        \* the replay in progress
    budget,     \* what is left of one crash, one replay and one failed dead-letter write
    receiptLost, \* history: a crash fell between a handler's success and its receipt
    cause        \* history: what may deliver an event again happened (a crash, a failed delivery, a replay)

vars == <<written, outbox, dl, receipts, effects, q, sub, relay, wake, inflight, done, acks, nacked, rep, budget,
          receiptLost, cause>>
bus == <<q, sub, inflight, done, acks, nacked>>

Init ==
    /\ written = [e \in Events |-> "no"]
    /\ outbox = [e \in Events |-> "none"]
    /\ dl = [e \in Events |-> FALSE]
    /\ receipts = [s \in Subs |-> {}]
    /\ effects = [s \in Subs |-> [e \in Events |-> 0]]
    /\ q = [s \in Subs |-> <<>>]
    /\ sub = [s \in Subs |-> Idle]
    /\ relay = [pc |-> "top", batch |-> <<>>]
    /\ wake = FALSE
    /\ inflight = {} /\ done = {} /\ acks = [e \in Events |-> {}] /\ nacked = [e \in Events |-> FALSE]
    /\ rep = [pc |-> "idle", ev |-> "none"]
    /\ budget = [crash |-> Crashes, replay |-> 1, putFail |-> PutFails]
    /\ receiptLost = [s \in Subs |-> [e \in Events |-> FALSE]]
    /\ cause = [e \in Events |-> FALSE]

Range(sq) == {sq[i] : i \in 1..Len(sq)}
EnqueueAll(e) == q' = [s \in Subs |-> Append(q[s], e)]
Spend(k) == budget[k] > 0 /\ budget' = [budget EXCEPT ![k] = 0]

----
\* The writer: the domain change and its outbox row commit together, or neither does.

WriteCommits(e) ==
    /\ written[e] = "no"
    /\ written' = [written EXCEPT ![e] = "committed"]
    /\ outbox' = [outbox EXCEPT ![e] = "unpub"]
    /\ wake' = TRUE
    /\ UNCHANGED <<dl, receipts, effects, bus, relay, rep, budget, receiptLost, cause>>

WriteRollsBack(e) ==
    /\ written[e] = "no"
    /\ written' = [written EXCEPT ![e] = "rolledback"]
    /\ UNCHANGED <<outbox, dl, receipts, effects, bus, relay, wake, rep, budget, receiptLost, cause>>

----
\* The relay goroutine (Relay.Run and flush).

\* Takes the broadcast's next channel before reading. Fixed: forgets the deliveries settled since its last read.
RelayTakesWake ==
    /\ relay.pc = "top"
    /\ wake' = FALSE
    /\ relay' = [relay EXCEPT !.pc = "read"]
    /\ IF Fixed THEN inflight' = inflight \ done /\ done' = {} ELSE UNCHANGED <<inflight, done>>
    /\ UNCHANGED <<written, outbox, dl, receipts, effects, q, sub, acks, nacked, rep, budget, receiptLost, cause>>

RelayReadsBatch ==
    /\ relay.pc = "read"
    /\ relay' = [pc |-> "pub", batch |-> SelectSeq(Order, LAMBDA e : outbox[e] = "unpub")]
    /\ UNCHANGED <<written, outbox, dl, receipts, effects, bus, wake, rep, budget, receiptLost, cause>>

\* PublishWithID hands the row to every subscriber's channel. Fixed: a row still being delivered is skipped.
RelayPublishes ==
    /\ relay.pc = "pub" /\ relay.batch /= <<>>
    /\ LET e == Head(relay.batch) IN
         IF Fixed /\ e \in inflight
         THEN /\ relay' = [relay EXCEPT !.batch = Tail(@)]
              /\ UNCHANGED <<q, inflight, acks, nacked>>
         ELSE /\ EnqueueAll(e)
              /\ IF Fixed
                 THEN /\ inflight' = inflight \cup {e}
                      /\ acks' = [acks EXCEPT ![e] = Subs]
                      /\ nacked' = [nacked EXCEPT ![e] = FALSE]
                      /\ relay' = [relay EXCEPT !.batch = Tail(@)]
                 ELSE /\ relay' = [relay EXCEPT !.pc = "mark"]
                      /\ UNCHANGED <<inflight, acks, nacked>>
    /\ UNCHANGED <<written, outbox, dl, receipts, effects, sub, done, wake, rep, budget, receiptLost, cause>>

\* Before the fix: MarkPublished right after the hand-off, before any handler ran.
RelayMarks ==
    /\ relay.pc = "mark"
    /\ outbox' = [outbox EXCEPT ![Head(relay.batch)] = "pub"]
    /\ wake' = TRUE
    /\ relay' = [pc |-> "pub", batch |-> Tail(relay.batch)]
    /\ UNCHANGED <<written, dl, receipts, effects, bus, rep, budget, receiptLost, cause>>

RelaySleeps ==
    /\ relay.pc = "pub" /\ relay.batch = <<>>
    /\ relay' = [relay EXCEPT !.pc = "sleep"]
    /\ UNCHANGED <<written, outbox, dl, receipts, effects, bus, wake, rep, budget, receiptLost, cause>>

RelayWakesOnCommit ==
    /\ relay.pc = "sleep" /\ wake
    /\ relay' = [relay EXCEPT !.pc = "top"]
    /\ UNCHANGED <<written, outbox, dl, receipts, effects, bus, wake, rep, budget, receiptLost, cause>>

RelayTicks ==
    /\ relay.pc = "sleep"
    /\ relay' = [relay EXCEPT !.pc = "top"]
    /\ UNCHANGED <<written, outbox, dl, receipts, effects, bus, wake, rep, budget, receiptLost, cause>>

\* Fixed: once every subscriber settled the delivery, the last one marks the row; a failure leaves it unpublished
\* for the next poll.
DeliverySettles(e) ==
    /\ Fixed /\ e \in inflight /\ e \notin done /\ acks[e] = {}
    /\ done' = done \cup {e}
    /\ IF nacked[e]
       THEN UNCHANGED <<outbox, wake>>
       ELSE outbox' = [outbox EXCEPT ![e] = "pub"] /\ wake' = TRUE
    /\ UNCHANGED <<written, dl, receipts, effects, q, sub, inflight, acks, nacked, relay, rep, budget,
                   receiptLost, cause>>

----
\* Each subscriber goroutine runs its chain on one event at a time: dead letter, retry, dedupe, recover, handler.

\* Fixed: the chain's result settles this subscriber's share of the relay's delivery.
Ack(s, ok) ==
    LET e == sub[s].ev IN
    IF Fixed /\ e \in inflight /\ s \in acks[e]
    THEN /\ acks' = [acks EXCEPT ![e] = @ \ {s}]
         /\ nacked' = IF ok THEN nacked ELSE [nacked EXCEPT ![e] = TRUE]
    ELSE UNCHANGED <<acks, nacked>>

GoIdle(s) == sub' = [sub EXCEPT ![s] = Idle]
Count(n) == IF n < 2 THEN n + 1 ELSE n

SubTakes(s) ==
    /\ sub[s].pc = "idle" /\ q[s] /= <<>>
    /\ sub' = [sub EXCEPT ![s] = [pc |-> IF s \in Deduped THEN "seen" ELSE "run", ev |-> Head(q[s]), att |-> 0]]
    /\ q' = [q EXCEPT ![s] = Tail(@)]
    /\ UNCHANGED <<written, outbox, dl, receipts, effects, relay, wake, inflight, done, acks, nacked, rep, budget,
                   receiptLost, cause>>

SubSkipsSeen(s) ==
    /\ sub[s].pc = "seen" /\ sub[s].ev \in receipts[s]
    /\ GoIdle(s)
    /\ Ack(s, TRUE)
    /\ UNCHANGED <<written, outbox, dl, receipts, effects, q, relay, wake, inflight, done, rep, budget,
                   receiptLost, cause>>

SubFindsNew(s) ==
    /\ sub[s].pc = "seen" /\ sub[s].ev \notin receipts[s]
    /\ sub' = [sub EXCEPT ![s].pc = "run"]
    /\ UNCHANGED <<written, outbox, dl, receipts, effects, q, relay, wake, inflight, done, acks, nacked, rep, budget,
                   receiptLost, cause>>

HandlerSucceeds(s) ==
    /\ sub[s].pc = "run"
    /\ effects' = [effects EXCEPT ![s][sub[s].ev] = Count(@)]
    /\ IF s \in Deduped
       THEN /\ sub' = [sub EXCEPT ![s].pc = "record"] /\ UNCHANGED <<acks, nacked>>
       ELSE /\ GoIdle(s) /\ Ack(s, TRUE)
    /\ UNCHANGED <<written, outbox, dl, receipts, q, relay, wake, inflight, done, rep, budget, receiptLost, cause>>

\* A retryable error runs the handler again until MaxAttempts; then, or on a fatal error, the chain dead-letters.
HandlerFails(s) ==
    /\ sub[s].pc = "run"
    /\ \E kind \in {"retryable", "fatal"} :
         sub' = [sub EXCEPT ![s] = [@ EXCEPT !.att = @ + 1,
                                     !.pc = IF kind = "retryable" /\ sub[s].att + 1 < MaxAttempts THEN "run" ELSE "dl"]]
    /\ UNCHANGED <<written, outbox, dl, receipts, effects, q, relay, wake, inflight, done, acks, nacked, rep, budget,
                   receiptLost, cause>>

SubRecords(s) ==
    /\ sub[s].pc = "record"
    /\ receipts' = [receipts EXCEPT ![s] = @ \cup {sub[s].ev}]
    /\ GoIdle(s)
    /\ Ack(s, TRUE)
    /\ UNCHANGED <<written, outbox, dl, effects, q, relay, wake, inflight, done, rep, budget, receiptLost, cause>>

\* Before the fix Put is a plain INSERT, so a row already there makes it fail; after it, Put upserts.
SubDeadLetters(s) ==
    /\ sub[s].pc = "dl"
    /\ GoIdle(s)
    /\ IF ~Fixed /\ dl[sub[s].ev]
       THEN Ack(s, FALSE) /\ UNCHANGED dl
       ELSE dl' = [dl EXCEPT ![sub[s].ev] = TRUE] /\ Ack(s, TRUE)
    /\ UNCHANGED <<written, outbox, receipts, effects, q, relay, wake, inflight, done, rep, budget, receiptLost,
                   cause>>

\* The dead-letter write fails (the database refuses it); the chain returns the error.
SubPutFails(s) ==
    /\ sub[s].pc = "dl" /\ Spend("putFail")
    /\ GoIdle(s)
    /\ cause' = [cause EXCEPT ![sub[s].ev] = TRUE]
    /\ Ack(s, FALSE)
    /\ UNCHANGED <<written, outbox, dl, receipts, effects, q, relay, wake, inflight, done, rep, receiptLost>>

----
\* dead_letter_replay.

\* Before the fix: read the row, republish it on the bus, then delete it.
ReplayReads ==
    /\ ~Fixed /\ rep.pc = "idle" /\ Spend("replay")
    /\ \E e \in Events : dl[e] /\ rep' = [pc |-> "pub", ev |-> e]
    /\ UNCHANGED <<written, outbox, dl, receipts, effects, bus, relay, wake, receiptLost, cause>>

ReplayPublishes ==
    /\ rep.pc = "pub"
    /\ EnqueueAll(rep.ev)
    /\ cause' = [cause EXCEPT ![rep.ev] = TRUE]
    /\ rep' = [rep EXCEPT !.pc = "del"]
    /\ UNCHANGED <<written, outbox, dl, receipts, effects, sub, inflight, done, acks, nacked, relay, wake, budget,
                   receiptLost>>

ReplayDeletes ==
    /\ rep.pc = "del"
    /\ dl' = [dl EXCEPT ![rep.ev] = FALSE]
    /\ rep' = [pc |-> "idle", ev |-> "none"]
    /\ UNCHANGED <<written, outbox, receipts, effects, bus, relay, wake, budget, receiptLost, cause>>

\* Fixed: one transaction deletes the dead letter and sets its outbox row unpublished again; it is refused while
\* the row is still unpublished, since that delivery is not over.
ReplayRequeues ==
    /\ Fixed /\ Spend("replay")
    /\ \E e \in Events :
         /\ dl[e] /\ outbox[e] = "pub"
         /\ dl' = [dl EXCEPT ![e] = FALSE]
         /\ outbox' = [outbox EXCEPT ![e] = "unpub"]
         /\ cause' = [cause EXCEPT ![e] = TRUE]
    /\ wake' = TRUE
    /\ UNCHANGED <<written, receipts, effects, bus, relay, rep, receiptLost>>

----

\* The process dies: channels, goroutines and the relay's memory go; the database stays. Boot restarts them all.
ServerCrashes ==
    /\ Spend("crash")
    /\ receiptLost' = [s \in Subs |-> [e \in Events |->
                         receiptLost[s][e] \/ (sub[s].pc = "record" /\ sub[s].ev = e)]]
    /\ cause' = [e \in Events |-> cause[e] \/ written[e] = "committed"]
    /\ q' = [s \in Subs |-> <<>>]
    /\ sub' = [s \in Subs |-> Idle]
    /\ relay' = [pc |-> "top", batch |-> <<>>]
    /\ wake' = FALSE
    /\ inflight' = {} /\ done' = {} /\ acks' = [e \in Events |-> {}] /\ nacked' = [e \in Events |-> FALSE]
    /\ rep' = [pc |-> "idle", ev |-> "none"]
    /\ UNCHANGED <<written, outbox, dl, receipts, effects>>

Next ==
    \/ \E e \in Events : WriteCommits(e) \/ WriteRollsBack(e) \/ DeliverySettles(e)
    \/ RelayTakesWake \/ RelayReadsBatch \/ RelayPublishes \/ RelayMarks \/ RelaySleeps
    \/ RelayWakesOnCommit \/ RelayTicks
    \/ \E s \in Subs : SubTakes(s) \/ SubSkipsSeen(s) \/ SubFindsNew(s) \/ HandlerSucceeds(s) \/ HandlerFails(s)
                       \/ SubRecords(s) \/ SubDeadLetters(s) \/ SubPutFails(s)
    \/ ReplayReads \/ ReplayPublishes \/ ReplayDeletes \/ ReplayRequeues
    \/ ServerCrashes

Spec == Init /\ [][Next]_vars

----
\* Rules.

\* A subscriber can still get the event: it is in its channel or its hands, the row awaits the relay, a dead letter
\* holds it, or a replay is carrying it.
StillComing(s, e) ==
    \/ e \in Range(q[s])
    \/ sub[s].ev = e
    \/ outbox[e] = "unpub"
    \/ dl[e]
    \/ rep.ev = e

\* Every committed event reaches each subscriber's handler, or waits in a dead letter; nothing drops it.
NoLostEvent ==
    \A e \in Events, s \in Subs : written[e] = "committed" /\ effects[s][e] = 0 => StillComing(s, e)

\* A rolled-back write publishes nothing.
RolledBackPublishesNothing ==
    \A e \in Events : written[e] = "rolledback" =>
        /\ outbox[e] = "none" /\ ~dl[e]
        /\ \A s \in Subs : effects[s][e] = 0 /\ e \notin Range(q[s])

\* A deduped subscriber runs its handler once per event, unless a crash fell between the handler and its receipt.
DedupedRunsOnce ==
    \A s \in Deduped, e \in Events : effects[s][e] <= 1 \/ receiptLost[s][e]

\* A subscriber without dedupe sees an event again only after a crash, a failed delivery or a replay.
RedeliveredOnlyWithCause ==
    \A s \in Subs \ Deduped, e \in Events : effects[s][e] <= 1 \/ cause[e]

\* The relay never sleeps through a committed row: asleep with no commit pending, every unpublished row is being
\* delivered, or waits for the fallback poll after a failed delivery.
NoLostWakeup ==
    relay.pc = "sleep" /\ ~wake =>
        \A e \in Events : outbox[e] = "unpub" => (e \in inflight /\ (e \notin done \/ nacked[e]))

====
