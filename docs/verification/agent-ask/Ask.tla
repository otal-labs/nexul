-------------------------------- MODULE Ask --------------------------------
(* One member's agent asking another member's agent (ADR 0302): two members whose agents may ask each other in one
   conversation, the person asked agreeing from their device or declining, the asker deleting the question, the
   answering turn opening and replying, and the clock running past the 15-minute windows. An ask is two steps as the
   code has them: the use-case counts the open asks and the day's asks, then the store inserts. Fixes names the
   decisions switched on (see README.md). *)
EXTENDS Naturals, FiniteSets, Sequences

CONSTANTS Fixes, MaxAsks, Breaker

Members == {"a", "b"}
Other(m) == IF m = "a" THEN "b" ELSE "a"
Fixed(f) == f \in Fixes

VARIABLES
  asks,       \* the stored asks: a sequence of records
  pending,    \* each member's ask between its count and its insert: "none", or "counted"
  turn,       \* each member's answering turn: 0 for none, else the ask it answers
  opened,     \* whether that turn has opened (it checks the question is still there first)
  answered    \* ghost: an answering turn opened on a question that was deleted

vars == <<asks, pending, turn, opened, answered>>

Init == asks = <<>> /\ pending = [m \in Members |-> "none"] /\ turn = [m \in Members |-> 0] /\ opened = [m \in Members |-> FALSE] /\ answered = FALSE

Ids == 1..Len(asks)
Between(i, m) == asks[i].from \in {m, Other(m)}
Open(i) == ~asks[i].deleted /\ ~asks[i].late /\ asks[i].st \in {"asked", "accepted"}
OpenBetween(m) == \E i \in Ids : Open(i) /\ Between(i, m)
CountBetween(m) == Cardinality({i \in Ids : Between(i, m)})
MayAsk(m) == ~OpenBetween(m) /\ CountBetween(m) < Breaker

\* The use-case's reading of the open-ask rule and the loop breaker, before the write.
Count(m) ==
  /\ pending[m] = "none" /\ Len(asks) < MaxAsks /\ MayAsk(m)
  /\ pending' = [pending EXCEPT ![m] = "counted"]
  /\ UNCHANGED <<asks, turn, opened, answered>>

\* The insert. "inTx": the store counts again in the insert's own transaction.
Insert(m) ==
  /\ pending[m] = "counted"
  /\ pending' = [pending EXCEPT ![m] = "none"]
  /\ IF Fixed("inTx") /\ ~MayAsk(m)
       THEN UNCHANGED asks
       ELSE asks' = Append(asks, [from |-> m, st |-> "asked", deleted |-> FALSE, late |-> FALSE])
  /\ UNCHANGED <<turn, opened, answered>>

\* The member asked agrees from their device (the store moves only an asked, undeleted ask), which posts their own
\* @Agent request; or declines.
Agree(i) ==
  LET to == Other(asks[i].from) IN
  /\ asks[i].st = "asked" /\ ~asks[i].deleted /\ ~asks[i].late /\ turn[to] = 0
  /\ asks' = [asks EXCEPT ![i].st = "accepted"]
  /\ turn' = [turn EXCEPT ![to] = i]
  /\ UNCHANGED <<pending, opened, answered>>
Decline(i) ==
  /\ asks[i].st = "asked" /\ ~asks[i].deleted /\ ~asks[i].late
  /\ asks' = [asks EXCEPT ![i].st = "declined"]
  /\ UNCHANGED <<pending, turn, opened, answered>>

\* The asker deletes the question at any time.
Delete(i) ==
  /\ ~asks[i].deleted /\ asks' = [asks EXCEPT ![i].deleted = TRUE]
  /\ UNCHANGED <<pending, turn, opened, answered>>

\* Fifteen minutes pass for an open ask; expiry is read from the timestamps, never written.
Expire(i) ==
  /\ asks[i].st \in {"asked", "accepted"} /\ ~asks[i].late
  /\ asks' = [asks EXCEPT ![i].late = TRUE]
  /\ UNCHANGED <<pending, turn, opened, answered>>

\* The answering turn opens only on a question that is still there; then replies, closing only its own ask.
OpenTurn(m) ==
  /\ turn[m] # 0 /\ ~opened[m]
  /\ IF asks[turn[m]].deleted
       THEN turn' = [turn EXCEPT ![m] = 0] /\ UNCHANGED <<opened, answered>>
       ELSE opened' = [opened EXCEPT ![m] = TRUE] /\ UNCHANGED <<turn, answered>>
  /\ UNCHANGED <<asks, pending>>
Reply(m) ==
  LET i == turn[m] IN
  /\ turn[m] # 0 /\ opened[m]
  /\ asks' = IF asks[i].st = "accepted" /\ ~asks[i].deleted THEN [asks EXCEPT ![i].st = "replied"] ELSE asks
  /\ turn' = [turn EXCEPT ![m] = 0] /\ opened' = [opened EXCEPT ![m] = FALSE]
  /\ UNCHANGED <<pending, answered>>

Next ==
  \/ \E m \in Members : Count(m) \/ Insert(m) \/ OpenTurn(m) \/ Reply(m)
  \/ \E i \in Ids : Agree(i) \/ Decline(i) \/ Delete(i) \/ Expire(i)

Spec == Init /\ [][Next]_vars

----------------------------------------------------------------------------
\* While an ask between two members is open in a conversation, neither can ask the other there.
OneOpenPerPair == \A m \in Members : Cardinality({i \in Ids : Open(i) /\ Between(i, m)}) <= 1
\* The loop breaker: at most Breaker asks between the pair, either way.
WithinBreaker == \A m \in Members : CountBetween(m) <= Breaker
=============================================================================
