------------------------------- MODULE Merge -------------------------------
(* Merging a duplicate ticket into another and un-merging it (ADR 0265): three tickets, two people merging and
   un-merging at once. Each act is two steps as the code has them: the use-case reads the merge records, then the
   store writes in one transaction. A merge moves what hangs off the duplicate (here, its own thread item and the items
   merged into it before) to the survivor and records what it moved; an un-merge moves the recorded items back by id
   and drops the record. Fixes names the decisions switched on (see README.md). *)
EXTENDS Naturals, FiniteSets

CONSTANTS Fixes, MaxActs

Tickets == {"A", "B", "C"}
People  == {"p1", "p2"}
None    == "none"
Fixed(f) == f \in Fixes

VARIABLES
  into,      \* into[t]: the survivor t is merged into, None when it is not merged
  moved,     \* moved[t]: the items t's merge moved to its survivor
  holder,    \* holder[i]: the ticket item i (one per ticket, its own thread) sits on
  act,       \* each person's act between its read and its write
  acts

vars == <<into, moved, holder, act, acts>>

Idle == [kind |-> "none", t |-> None, u |-> None]

Init ==
  /\ into = [t \in Tickets |-> None] /\ moved = [t \in Tickets |-> {}]
  /\ holder = [i \in Tickets |-> i] /\ act = [p \in People |-> Idle] /\ acts = 0

\* The end of t's chain of merges: where its work is now.
RECURSIVE Head(_, _)
Head(t, n) == IF into[t] = None \/ n = 0 THEN t ELSE Head(into[t], n - 1)

----------------------------------------------------------------------------
\* mergePair: neither ticket is merged into another (the survivor may itself hold merged duplicates).
StartMerge(p, t, u) ==
  /\ act[p].kind = "none" /\ acts < MaxActs /\ t # u
  /\ into[t] = None /\ into[u] = None
  /\ act' = [act EXCEPT ![p] = [kind |-> "merge", t |-> t, u |-> u]] /\ acts' = acts + 1
  /\ UNCHANGED <<into, moved, holder>>

\* The store: notMerged checks both again in the write; everything on t moves to u and is recorded.
WriteMerge(p) ==
  LET t == act[p].t u == act[p].u items == {i \in Tickets : holder[i] = t} IN
  /\ act[p].kind = "merge"
  /\ IF into[t] # None \/ into[u] # None
       THEN UNCHANGED <<into, moved, holder>>
       ELSE /\ into' = [into EXCEPT ![t] = u] /\ moved' = [moved EXCEPT ![t] = items]
            /\ holder' = [i \in Tickets |-> IF i \in items THEN u ELSE holder[i]]
  /\ act' = [act EXCEPT ![p] = Idle]
  /\ UNCHANGED acts

\* Unmerge: t is merged, and its survivor has not been merged into another since.
StartUnmerge(p, t) ==
  /\ act[p].kind = "none" /\ acts < MaxActs
  /\ into[t] # None /\ into[into[t]] = None
  /\ act' = [act EXCEPT ![p] = [kind |-> "unmerge", t |-> t, u |-> into[t]]] /\ acts' = acts + 1
  /\ UNCHANGED <<into, moved, holder>>

\* The store moves the recorded items back by id. "survivorFree": it checks again, in the write, that the survivor is
\* not merged since.
WriteUnmerge(p) ==
  LET t == act[p].t IN
  /\ act[p].kind = "unmerge"
  /\ IF into[t] = None \/ (Fixed("survivorFree") /\ into[into[t]] # None)
       THEN UNCHANGED <<into, moved, holder>>
       ELSE /\ holder' = [i \in Tickets |-> IF i \in moved[t] THEN t ELSE holder[i]]
            /\ into' = [into EXCEPT ![t] = None] /\ moved' = [moved EXCEPT ![t] = {}]
  /\ act' = [act EXCEPT ![p] = Idle]
  /\ UNCHANGED acts

Next == \E p \in People : \/ \E t, u \in Tickets : StartMerge(p, t, u)
                          \/ \E t \in Tickets : StartUnmerge(p, t)
                          \/ WriteMerge(p) \/ WriteUnmerge(p)

Spec == Init /\ [][Next]_vars

----------------------------------------------------------------------------
\* No ticket is merged into itself through a chain.
NoCycle == \A t \in Tickets : into[t] # None => Head(t, 3) # t /\ into[into[t]] # t
\* Every ticket's own work sits at the end of its chain of merges: on itself when it is not merged, else on the open
\* ticket it was folded into. Nothing is left on a merged ticket, and nothing is put back on the wrong one.
WorkFollowsTheChain == \A i \in Tickets : holder[i] = Head(i, 3)
\* What a merge recorded is what it can put back: the items it moved are on its survivor's chain.
RecordsMatch == \A t \in Tickets : into[t] # None => \A i \in moved[t] : Head(holder[i], 3) = Head(t, 3)
=============================================================================
