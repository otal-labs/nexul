------------------------------- MODULE Claims ------------------------------
(* The play queue on one ticket (ADRs 0132, 0260, 0281, 0298): two outside agents that claim it with a lease, a run an
   auto play queued, a run a token assigned (play_run with queue, or a mention naming a play), a person pressing a
   play, the dispatcher, a cancel, a server restart, and a stranger's ticket merged into this one. Fixes names the
   decisions switched on (see README.md). *)
EXTENDS Naturals, FiniteSets

CONSTANTS Fixes, MaxEnds

Claimers == {"c1", "c2"}
Items    == {"auto", "assigned"}     \* the two queued runs; neither was queued by a person at their own browser
Fixed(f) == f \in Fixes

VARIABLES
  holder, live,      \* the claim: who holds it ("none" when free) and whether its lease still runs
  item,              \* each queued run: none, queued, dispatching, started, ended, skipped, cancelled
  active,            \* the runs going on the ticket: items and "press"
  stranger,          \* a stranger's text is on the ticket
  overClaim, pastRefusal,   \* ghosts: a queued run started under a live claim; one started on a stranger's text
  ends

vars == <<holder, live, item, active, stranger, overClaim, pastRefusal, ends>>

Init ==
  /\ holder = "none" /\ live = FALSE
  /\ item = [i \in Items |-> "none"] /\ active = {}
  /\ stranger = FALSE /\ overClaim = FALSE /\ pastRefusal = FALSE /\ ends = 0

Waiting(i) == item[i] \in {"queued", "dispatching"}

----------------------------------------------------------------------------
\* An outside agent takes the ticket: refused under a live claim, an assigned run waiting, or any run being dispatched.
Claim(c) ==
  /\ ~live /\ item["assigned"] # "queued" /\ \A i \in Items : item[i] # "dispatching"
  /\ holder' = c /\ live' = TRUE
  /\ UNCHANGED <<item, active, stranger, overClaim, pastRefusal, ends>>

\* The lease runs out unrenewed. The holder stays on the ticket as the stall mark.
Lapse == live /\ live' = FALSE /\ UNCHANGED <<holder, item, active, stranger, overClaim, pastRefusal, ends>>

Release ==
  /\ holder # "none" /\ holder' = "none" /\ live' = FALSE
  /\ UNCHANGED <<item, active, stranger, overClaim, pastRefusal, ends>>

\* A token assigns a play: refused on a stranger's ticket, and while anything else is on the ticket. A lapsed claim
\* refused it too until "lapseFrees", which lets only a live one refuse and takes the lapsed one off in the same write.
ClaimBlocksAssign == IF Fixed("lapseFrees") THEN live ELSE holder # "none"
Assign ==
  /\ item["assigned"] = "none" /\ ~stranger
  /\ active = {} /\ ~Waiting("auto") /\ ~ClaimBlocksAssign
  /\ item' = [item EXCEPT !["assigned"] = "queued"]
  /\ holder' = "none" /\ live' = FALSE
  /\ UNCHANGED <<active, stranger, overClaim, pastRefusal, ends>>

\* An auto play's moment matches: it starts nothing on a stranger's ticket, and holds nothing while it waits.
Match ==
  /\ item["auto"] = "none" /\ ~stranger
  /\ item' = [item EXCEPT !["auto"] = "queued"]
  /\ UNCHANGED <<holder, live, active, stranger, overClaim, pastRefusal, ends>>

Cancel(i) ==
  /\ item[i] = "queued" /\ item' = [item EXCEPT ![i] = "cancelled"]
  /\ UNCHANGED <<holder, live, active, stranger, overClaim, pastRefusal, ends>>

\* The front of the queue: a busy ticket holds the run ("claimHold": so does a live claim); "recheck" asks the gate's
\* stranger question again (stillMatches). The row is marked before anything starts, so a restart finds it.
Dispatch(i) ==
  /\ item[i] = "queued" /\ active = {}
  /\ Fixed("claimHold") => ~live
  /\ item' = [item EXCEPT ![i] = IF Fixed("recheck") /\ stranger THEN "skipped" ELSE "dispatching"]
  /\ UNCHANGED <<holder, live, active, stranger, overClaim, pastRefusal, ends>>

\* The start, a separate step: placement may wait on a computer between Dispatch and here. Under the ticket's start lock
\* the busy check and the run's row are one write; "inInsert" asks the stranger question in that write too.
Launch(i) ==
  /\ item[i] = "dispatching"
  /\ IF active # {}
       THEN item' = [item EXCEPT ![i] = "queued"] /\ UNCHANGED <<active, overClaim, pastRefusal>>
       ELSE IF Fixed("inInsert") /\ stranger
         THEN item' = [item EXCEPT ![i] = "skipped"] /\ UNCHANGED <<active, overClaim, pastRefusal>>
         ELSE /\ item' = [item EXCEPT ![i] = "started"] /\ active' = {i}
              /\ overClaim' = (overClaim \/ live) /\ pastRefusal' = (pastRefusal \/ stranger)
  /\ UNCHANGED <<holder, live, stranger, ends>>

\* A person presses a play in the app: their own choice, stranger's ticket or claimed or not, but never over a run.
Press ==
  /\ active = {} /\ "press" \notin active /\ ends < MaxEnds
  /\ active' = {"press"}
  /\ UNCHANGED <<holder, live, item, stranger, overClaim, pastRefusal, ends>>

End(r) ==
  /\ r \in active /\ ends < MaxEnds /\ ends' = ends + 1
  /\ active' = active \ {r}
  /\ item' = IF r \in Items THEN [item EXCEPT ![r] = "ended"] ELSE item
  /\ UNCHANGED <<holder, live, stranger, overClaim, pastRefusal>>

\* The server restarts: a row left dispatching goes back to queued (it never got its run).
Restart ==
  /\ item' = [i \in Items |-> IF item[i] = "dispatching" THEN "queued" ELSE item[i]]
  /\ UNCHANGED <<holder, live, active, stranger, overClaim, pastRefusal, ends>>

\* A person merges a mailed ticket into this one: from here on its text is a stranger's.
Merge == ~stranger /\ stranger' = TRUE /\ UNCHANGED <<holder, live, item, active, overClaim, pastRefusal, ends>>

Next ==
  \/ \E c \in Claimers : Claim(c)
  \/ \E i \in Items : Cancel(i) \/ Dispatch(i) \/ Launch(i)
  \/ \E r \in Items \cup {"press"} : End(r)
  \/ Lapse \/ Release \/ Assign \/ Match \/ Press \/ Restart \/ Merge

Spec == Init /\ [][Next]_vars

----------------------------------------------------------------------------
\* At most one run goes on the ticket.
OneRun == Cardinality(active) <= 1
\* A cancelled run never starts (the row moves only from the status it was read in).
CancelledStays == [][\A i \in Items : item[i] = "cancelled" => item'[i] = "cancelled"]_vars
\* A lease that is not renewed frees the ticket for another agent's claim.
LapseFreesClaim == (holder # "none" /\ ~live /\ item["assigned"] # "queued" /\ \A i \in Items : item[i] # "dispatching")
                     => \A c \in Claimers : ENABLED Claim(c)
\* Nothing a token queued starts on a stranger's text: the refusal at the gate holds at the front of the queue too.
NoRefusalBypass == ~pastRefusal
\* A lapsed claim frees the ticket for an assignment too.
LapseFreesAssign == (holder # "none" /\ ~live /\ item["assigned"] = "none" /\ ~stranger /\ active = {} /\ ~Waiting("auto"))
                      => ENABLED Assign
\* Not held as built, a decision recorded in the README: a queued run never starts under another agent's live claim.
NoRunOverClaim == ~overClaim
=============================================================================
